"""Fixture for a private, systemd-activated HTTP server. No TCP fallback."""
import http.server
import os
import socket
import socketserver


class Handler(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path != "/healthz":
            self.send_error(404)
            return
        body = f"ok {release}\n".encode()
        self.send_response(200)
        self.send_header("Content-Type", "text/plain")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass


release = int(os.environ["NAKPANEL_RELEASE_ID"])
if os.getuid() == 0 or release <= 0:
    raise SystemExit(1)

with socketserver.UnixStreamServer("", Handler, bind_and_activate=False) as server:
    server.socket.close()
    server.socket = socket.socket(fileno=3)
    server.serve_forever()
