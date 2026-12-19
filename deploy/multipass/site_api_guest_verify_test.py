"""Verify guest receiver behavior over loopback without systemd or a VM."""
import hashlib
import hmac
import http.client
import importlib.util
import json
from pathlib import Path
import secrets
import socket
import ssl
import tempfile
import time
import unittest

spec = importlib.util.spec_from_file_location(
    "site_api_verify", Path(__file__).with_name("site-api-guest-verify.py"))
verify = importlib.util.module_from_spec(spec)
spec.loader.exec_module(verify)


class SignedReceiver(unittest.TestCase):
    def test_authenticated_retry(self):
        with tempfile.TemporaryDirectory() as directory:
            state = Path(directory)
            entry = dict(secret_hex=secrets.token_hex(32), site_id=42, domain="owned.test")
            snapshot = dict(site_id=42, domain="owned.test", mode="php", state="active",
                            desired_state="active", settings_state="in_sync", tls={"state": "active"})
            context = verify.credentials(state)
            client = ssl.create_default_context(cafile=str(state / "ca.crt"))
            with verify.receiver(context, entry, ("127.0.0.1", 0)) as server:
                def deliver(data=snapshot, wrong=False, delay=0):
                    body = json.dumps(data).encode()
                    stamp = str(int(time.time()) - delay)
                    key = bytes.fromhex(entry["secret_hex"])
                    digest = hmac.new(key, stamp.encode() + b".fixture." + body, hashlib.sha256)
                    signature = "sha256=" + digest.hexdigest()
                    headers = (
                        "POST /phase87 HTTP/1.1\r\n"
                        f"Host: {verify.HOST}\r\n"
                        "Content-Type: application/json\r\n"
                        f"Content-Length: {len(body)}\r\n"
                        f"X-Nakpanel-Timestamp: {stamp}\r\n"
                        "X-Nakpanel-Delivery: fixture\r\n"
                        f"X-Nakpanel-Signature: {signature if not wrong else 'invalid'}\r\n\r\n"
                    )
                    with socket.create_connection(server.server_address, timeout=5) as sock:
                        with client.wrap_socket(sock, server_hostname=verify.HOST) as tls:
                            tls.sendall(headers.encode() + body)
                            with http.client.HTTPResponse(tls) as response:
                                response.begin()
                                return response.status

                self.assertEqual(deliver(wrong=True), 401)
                self.assertEqual(deliver(delay=600), 401)
                self.assertEqual(deliver(dict(snapshot, site_id=43)), 400)
                self.assertEqual(deliver(dict(snapshot, mail={})), 400)
                self.assertEqual(deliver(), 503)
                self.assertEqual(deliver(), 204)
                self.assertEqual(len(server.receipts), 2)
                self.assertEqual(server.receipts[0], server.receipts[1])


if __name__ == "__main__":
    unittest.main()
