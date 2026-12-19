import datetime
import http.server
import json
import os
from pathlib import Path
import ssl
import subprocess
import tempfile
import threading
import unittest
from unittest.mock import patch

import check


class TestAlerts(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.history = self.root / "history"
        self.file = self.root / "hook"
        self.file.write_text("https://receiver.test/key")
        self.file.chmod(0o600)

    def record(self, ok):
        row = {"ok": ok, "host": "shop.test", "utc": datetime.datetime.now().isoformat(), "ms": 42}
        check.retain(self.history, row, self.file)
        return row

    def test_loopback_https(self):
        received = []

        class Receiver(http.server.BaseHTTPRequestHandler):
            def do_POST(self):
                received.append(json.loads(self.rfile.read(int(self.headers["Content-Length"]))))
                self.send_response(204)
                self.end_headers()

            def log_message(self, *args):
                pass

        key, cert = self.root / "key.pem", self.root / "cert.pem"
        subprocess.run(["openssl", "req", "-newkey", "rsa:2048", "-nodes", "-x509",
                        "-subj", "/CN=localhost", "-addext", "subjectAltName=IP:127.0.0.1",
                        "-days", "1", "-keyout", key, "-out", cert], check=True, capture_output=True)
        with http.server.HTTPServer(("127.0.0.1", 0), Receiver) as server:
            context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
            context.load_cert_chain(cert, key)
            server.socket = context.wrap_socket(server.socket, server_side=True)
            thread = threading.Thread(target=server.serve_forever, daemon=True)
            thread.start()
            try:
                self.file.write_text(f"https://127.0.0.1:{server.server_port}/private-token")
                with patch.dict(os.environ, {"SSL_CERT_FILE": str(cert), "NO_PROXY": "127.0.0.1"}):
                    for ok in (True, False, False, False, True, True):
                        self.record(ok)
            finally:
                server.shutdown()
                thread.join()
        self.assertEqual([r["event"] for r in received], ["down", "recovered"])
        self.assertNotIn("private-token", self.history.read_text()+str(received))

    def test_delivery_retry_and_private_file(self):
        self.file.chmod(0o644)
        self.record(False)
        self.assertEqual(self.record(False)["delivery"], "failed")
        self.file.chmod(0o600)
        self.file.write_text("http://unsafe.test/")
        self.assertEqual(self.record(False)["delivery"], "failed")
        with patch.object(check, "notify", side_effect=[None, OSError(), None]):
            self.assertEqual(self.record(False)["delivery"], "down")
            self.assertEqual(self.record(True)["delivery"], "failed")
            self.assertEqual(self.record(True)["delivery"], "recovered")
