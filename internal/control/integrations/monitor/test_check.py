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

    def test_missing_stale_and_future_heartbeat(self):
        with self.assertRaises(ValueError):
            check.heartbeat(self.history, 900)
        for offset in [-901, 30, -5]:
            stamp = datetime.datetime.now(datetime.timezone.utc) + datetime.timedelta(seconds=offset)
            self.history.write_text(json.dumps({"utc": stamp.isoformat(), "ok": False}))
            if offset == -5:
                check.heartbeat(self.history, 900)
            else:
                with self.assertRaises(ValueError):
                    check.heartbeat(self.history, 900)


class TestMailTLS(unittest.TestCase):
    @patch("check.imaplib.IMAP4_SSL")
    @patch("check.smtplib.SMTP")
    @patch("check.time.time", return_value=0)
    def test_each_certificate_horizon(self, clock, smtp_client, imap_client):
        smtp = smtp_client.return_value.__enter__.return_value
        imap = imap_client.return_value.__enter__.return_value
        smtp.ehlo.return_value = smtp.noop.return_value = (250, b"")
        imap.noop.return_value = ("OK", [])
        for days_smtp, days_imap in ((13, 20), (20, 13), (14, 20)):
            with self.subTest(smtp=days_smtp, imap=days_imap):
                for client, days in ((smtp, days_smtp), (imap, days_imap)):
                    expiry = f"Jan {days + 1} 00:00:00 1970 GMT"
                    client.sock.getpeercert.return_value = {"notAfter": expiry}
                if min(days_smtp, days_imap) < 14:
                    with self.assertRaisesRegex(ValueError, "expires soon"):
                        check.mail_tls("mail.test", 14)
                else:
                    check.mail_tls("mail.test", 14)


class TestReplication(unittest.TestCase):
    def test_requires_authority_freshness(self):
        servers = ["192.0.2.1", "192.0.2.2"]
        with patch.object(check, "authority_serial", return_value=74):
            self.assertEqual(check.replicas("site.test", servers), 74)
            with self.assertRaises(ValueError):
                check.replicas("site.test", servers[:1] * 2)
        with patch.object(check, "authority_serial", side_effect=[73, 74]):
            with self.assertRaises(ValueError):
                check.replicas("site.test", servers)

    def test_reject_cached_serial(self):
        with patch.object(check.subprocess, "run") as dig:
            dig.return_value.returncode = 0
            dig.return_value.stdout = ";; status: NOERROR\n;; flags: qr aa;\nsite.test. 300 IN SOA ns.test. info.test. 92 1 2 3 4"
            self.assertEqual(check.authority_serial("site.test", "192.0.2.1"), 92)
            dig.return_value.stdout = dig.return_value.stdout.replace("qr aa", "qr ra")
            with self.assertRaises(ValueError):
                check.authority_serial("site.test", "192.0.2.1")
