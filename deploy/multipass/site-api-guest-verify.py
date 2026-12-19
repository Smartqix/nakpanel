"""Run as root only inside an owned disposable Ubuntu 26.04 qualification VM.

After phase34, pass an existing private admin curl cookie jar on stdin.
Uses localhost HTTPS, a temporary systemd drop-in and a private network
namespace for the panel and disposable TLS receiver. Never creates an
archive or contacts a real webhook receiver.
"""
import contextlib
import hashlib
import hmac
import http.client
import http.server
import json
import os
from pathlib import Path
import platform
import pwd
import re
import secrets
import signal
import stat
import socket
import ssl
import subprocess
import sys
import tempfile
import threading
import time


def require(ok, message):
    if not ok:
        raise SystemExit(message)


def query(sql):
    return subprocess.check_output(
        ["runuser", "-u", "postgres", "--", "psql", "-XAtqd", "nakpanel",
         "-v", "ON_ERROR_STOP=1", "-c", sql], text=True,
    ).strip().split("|")


def restart():
    subprocess.run(["systemctl", "daemon-reload"], check=True)
    subprocess.run(["systemctl", "restart", "nakpanel.service"], check=True)


def wait_healthy():
    for _ in range(60):
        try:
            if request("/healthz", anonymous=True, expected=None)[0] == 200:
                return
        except (OSError, http.client.HTTPException):
            pass
        time.sleep(1)
    raise SystemExit("panel failed health check")


def request(path, body=None, expected=200, token=None, anonymous=False):
    # Trust only the guest's local bootstrap certificate. It lacks an IP SAN.
    cert = Path("/var/lib/nakpanel/tls/panel.crt").read_text()
    context = ssl.SSLContext(ssl.PROTOCOL_TLS_CLIENT)
    context.check_hostname = False
    context.load_verify_locations(cadata=cert)
    conn = http.client.HTTPSConnection("127.0.0.1", 7443, timeout=10, context=context)
    headers = {"Accept": "application/json"}
    if not anonymous:
        headers["Cookie"] = "nakpanel_session=" + session
    if token:
        headers["X-Nakpanel-CSRF"] = token
    if body is not None:
        headers["Content-Type"] = "application/json"
    try:
        conn.connect()
        require(conn.sock.getpeercert(binary_form=True) == ssl.PEM_cert_to_DER_cert(cert),
                "unexpected guest certificate")
        conn.request("GET" if body is None else "POST", path,
                     None if body is None else json.dumps(body), headers)
        response = conn.getresponse()
        data = response.read().decode()
        if expected is None:
            return response.status, data
        require(response.status == expected, f"{path} returned {response.status}, expected {expected}")
        if path.startswith("/api/") and expected == 200:
            require("no-store" in response.getheader("Cache-Control", ""), "cacheable response")
            return json.loads(data)
        return data
    finally:
        conn.close()


def workspace(site):
    page = request(f"/sites/{site}/api")
    require("Site API" in page and "Signed webhook" in page, "missing workspace")
    return re.search(r'name="nakpanel-csrf" content="([^"]+)"', page)[1]


HOST = "monitor.site-api.test"
# This /32 only exists on lo in a new, disconnected network namespace. It
# exercises the normal public-destination policy without any external route.
RECEIVER_IP = "93.184.216.34"


def credentials(directory):
    def openssl(*args):
        subprocess.run(["openssl", *args], cwd=directory, check=True,
                       stdout=subprocess.DEVNULL, stderr=subprocess.PIPE, timeout=20)

    openssl("req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1",
            "-subj", "/CN=Nakpanel disposable receiver CA",
            "-addext", "basicConstraints=critical,CA:TRUE",
            "-addext", "keyUsage=critical,keyCertSign,cRLSign",
            "-addext", "subjectKeyIdentifier=hash",
            "-keyout", "ca.key", "-out", "ca.crt")
    openssl("req", "-new", "-newkey", "rsa:2048", "-nodes", "-subj", f"/CN={HOST}",
            "-keyout", "receiver.key", "-out", "receiver.csr")
    (directory / "extensions").write_text(
        "subjectKeyIdentifier=hash\nauthorityKeyIdentifier=keyid:always\n"
        "basicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature,keyEncipherment\n"
        f"extendedKeyUsage=serverAuth\nsubjectAltName=DNS:{HOST}\n")
    openssl("x509", "-req", "-in", "receiver.csr", "-CA", "ca.crt", "-CAkey", "ca.key",
            "-CAcreateserial", "-days", "1", "-extfile", "extensions", "-out", "receiver.crt")
    (directory / "ca.key").unlink()
    (directory / "ca.crt").chmod(0o644)
    context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    context.load_cert_chain(directory / "receiver.crt", directory / "receiver.key")
    (directory / "receiver.key").unlink()
    return context


class Receiver(http.server.BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_POST(self):
        try:
            code = self.verify()
        except (ValueError, KeyError, TypeError, UnicodeError):
            code = 400
        self.send_response(code)
        self.end_headers()

    def verify(self):
        length = int(self.headers.get("Content-Length", 0))
        if not (0 < length < 16384 and self.path == "/phase87"
                and self.headers.get("Host") == HOST
                and self.headers.get("Content-Type") == "application/json"
                and "Cookie" not in self.headers and "Authorization" not in self.headers):
            return 400
        body = self.rfile.read(length)
        stamp = self.headers["X-Nakpanel-Timestamp"]
        delivery = self.headers["X-Nakpanel-Delivery"]
        signature = self.headers["X-Nakpanel-Signature"]
        if not delivery or not stamp or abs(time.time() - int(stamp)) > 300:
            return 401
        key = bytes.fromhex(self.server.entry["secret_hex"])
        digest = hmac.new(key, f"{stamp}.{delivery}.".encode("ascii") + body, "sha256")
        if not hmac.compare_digest("sha256=" + digest.hexdigest(), signature or ""):
            return 401
        data = json.loads(body)
        core = {"site_id", "domain", "mode", "state", "desired_state", "settings_state"}
        if (not isinstance(data, dict) or not core <= data.keys()
                or data.keys() - core - {"php_version", "tls"}
                or data["site_id"] != self.server.entry["site_id"]
                or data["domain"] != self.server.entry["domain"]):
            return 400
        self.server.receipts.append((delivery, hashlib.sha256(body).digest()))
        return 503 if len(self.server.receipts) == 1 else 204


@contextlib.contextmanager
def receiver(context, entry, address):
    with http.server.HTTPServer(address, Receiver) as server:
        server.entry = entry
        server.receipts = []
        server.socket = context.wrap_socket(server.socket, server_side=True)
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            yield server
        finally:
            server.shutdown()
            thread.join(timeout=5)


def panel_pid():
    return int(subprocess.check_output(
        ["systemctl", "show", "-p", "MainPID", "--value", "nakpanel.service"]))


@contextlib.contextmanager
def isolated_panel(directory, file):
    # Only the test panel sees this hosts file and CA. The normal PostgreSQL
    # and agent transports are filesystem Unix sockets, available across netns.
    hosts = directory / "hosts"
    hosts.write_text(f"127.0.0.1 localhost\n::1 localhost\n{RECEIVER_IP} {HOST}\n")
    hosts.chmod(0o644)
    drop = Path("/run/systemd/system/nakpanel.service.d/90-site-api-guest.conf")
    drop.parent.mkdir(exist_ok=True)
    with open("/proc/self/ns/net", "rb") as original:
        joined = False
        config = drop.open("x")
        try:
            with config:
                config.write("[Service]\nPrivateNetwork=yes\n"
                             f"BindReadOnlyPaths={hosts}:/etc/hosts\n"
                             f"Environment=NAKPANEL_SITE_WEBHOOK_FILE={file}\n"
                             f"Environment=SSL_CERT_FILE={directory}/ca.crt\n"
                             "Environment=GODEBUG=netdns=go\n")
            restart()
            for _ in range(100):
                namespace = Path(f"/proc/{panel_pid()}/ns/net")
                if namespace.exists() and not os.path.samefile(namespace, "/proc/self/ns/net"):
                    break
                time.sleep(0.1)
            else:
                raise SystemExit("panel network namespace was not isolated")
            with namespace.open("rb") as private:
                require(os.fstat(private.fileno()).st_ino != os.fstat(original.fileno()).st_ino,
                        "refusing to alter the guest network")
                os.setns(private.fileno(), os.CLONE_NEWNET)
                joined = True
            require([name for _, name in socket.if_nameindex()] == ["lo"],
                    "expected a disconnected panel namespace")
            subprocess.run(["ip", "addr", "add", RECEIVER_IP + "/32", "dev", "lo"], check=True)
            wait_healthy()
            yield
        finally:
            try:
                if joined:
                    os.setns(original.fileno(), os.CLONE_NEWNET)
            finally:
                drop.unlink()
                restart()
            wait_healthy()


def check_webhook(site, server):
    audit_sql = ("SELECT count(*) FROM audit_events WHERE action='site.webhook_saved' "
                 f"AND target_type='site' AND target_id={int(site)}")
    before, = query(audit_sql)
    token = workspace(site)
    endpoint = f"/api/workspace/sites/{site}/webhook"
    info = request(endpoint)
    require(info["state"] == "paused" and info["receiver_host"] == HOST,
            "unexpected initial webhook state")
    update = dict(enabled=True, topics=["tls"], binding=info["binding"], revision=info["revision"])
    request(endpoint, update, expected=403)
    request(endpoint, update, token=token)
    try:
        request(endpoint, update, token=token, expected=409)
        saw_failure = False
        for _ in range(115):
            info = request(endpoint)
            if info["state"] == "failed" and info["failures"] >= 1 and info["next_attempt_at"]:
                saw_failure = True
            if info["state"] == "sent":
                break
            time.sleep(2)
        require(saw_failure, "missing failed receipt and retry schedule")
        require(info["state"] == "sent" and info["failures"] == 0 and info["last_attempt_at"],
                "no successful delivery after retry")
        require(len(server.receipts) == 2 and server.receipts[0] == server.receipts[1],
                "expected two verified signatures with a stable delivery ID and body")
        print("PASS isolated HTTPS, signature, topic scope, 503, stable retry and 204", flush=True)
    finally:
        update.update(enabled=False, revision=request(endpoint)["revision"])
        request(endpoint, update, token=token)
    require(request(endpoint)["state"] == "paused", "pause did not persist")
    count, = query(audit_sql)
    require(int(count) == int(before) + 2, "expected exactly two new webhook audit events")


if __name__ == "__main__":
    os_release = platform.freedesktop_os_release()
    require(os_release.get("ID") == "ubuntu" and os_release.get("VERSION_ID") == "26.04"
            and os.geteuid() == 0 and sys.argv[1:] == ["--disposable-guest"], "unsupported guest")
    marker = Path("/etc/nakpanel-qualification-owner").lstat()
    require(stat.S_ISREG(marker.st_mode) and stat.S_IMODE(marker.st_mode) == 0o600
            and marker.st_uid == 0, "invalid qualification owner marker")
    require(hasattr(os, "setns") and hasattr(os, "CLONE_NEWNET"), "Python with setns is required")
    pid = panel_pid()
    environment = dict(kv.split(b"=", 1) for kv in Path(f"/proc/{pid}/environ").read_bytes().split(b"\0") if b"=" in kv)
    require(b"NAKPANEL_SITE_WEBHOOK_FILE" not in environment,
            "refusing to override an installed receiver")
    require(b"host=/var/run/postgresql" in environment.get(b"NAKPANEL_DATABASE_URL", b""),
            "the qualification panel needs its PostgreSQL Unix socket")
    raw = sys.stdin.read(16384).strip()
    session = next((line.split()[-1] for line in raw.splitlines()
                    if len(line.split()) >= 2 and line.split()[-2] == "nakpanel_session"), raw)
    require(re.fullmatch(r"[A-Za-z0-9_+/=-]+", session), "supply a private session cookie on stdin")
    classic, = query("SELECT id FROM sites WHERE domain='phase30-classic.test'")
    require(classic.isdecimal(), "missing phase30 fixture")
    base = f"/api/workspace/sites/{classic}/"
    token = workspace(classic)
    request(base + "limits", anonymous=True, expected=401)
    for resource in ("status", "mail", "cron", "limits", "backups"):
        data = request(base + resource)
        require(data["site_id"] == int(classic) and data["domain"] == "phase30-classic.test",
                f"invalid {resource} projection")
    request(base + "backups", {"confirm_domain": "wrong.invalid"}, expected=403)
    request(base + "backups", {"confirm_domain": "wrong.invalid"}, expected=409, token=token)
    print("PASS site workspace, session, inventory, CSRF and backup target checks", flush=True)
    row = query("""SELECT s.id,s.domain,c.login_user_id FROM sites s
                   JOIN customers c ON c.id=s.customer_id JOIN users u ON u.id=c.login_user_id
                   WHERE s.domain LIKE 'phase34-%.test' AND u.role='client' AND NOT u.login_disabled
                   ORDER BY s.id DESC LIMIT 1""")
    require(len(row) == 3, "missing phase34 client site")
    site, domain, user = row

    def interrupt(signum, frame):
        raise SystemExit(f"interrupted by signal {signum}")

    signal.signal(signal.SIGHUP, interrupt)
    signal.signal(signal.SIGTERM, interrupt)
    with tempfile.TemporaryDirectory(dir="/run", prefix="site-api-") as d:
        context = credentials(Path(d))
        entry = dict(url=f"https://{HOST}/phase87", secret_hex=secrets.token_hex(32),
                     client_user_id=int(user), site_id=int(site), domain=domain)
        owner = pwd.getpwnam("nakpanel")
        file = Path(d, "receiver.json")
        file.write_text(json.dumps([entry]))
        file.chmod(0o600)
        os.chown(file, owner.pw_uid, owner.pw_gid)
        os.chown(d, 0, owner.pw_gid)
        os.chmod(d, 0o710)
        with isolated_panel(Path(d), file):
            with receiver(context, entry, (RECEIVER_IP, 443)) as server:
                check_webhook(site, server)
    print("PASS default pause, stale revision, administrator pause, audit and panel restoration")
