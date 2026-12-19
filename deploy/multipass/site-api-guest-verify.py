"""Run as root only inside an owned disposable Ubuntu 26.04 qualification VM.

After phase34, pass an existing private admin curl cookie jar on stdin.
Uses localhost HTTPS, a temporary systemd drop-in and a reserved .invalid
receiver. Never creates an archive or contacts a real webhook receiver.
"""
import http.client
import json
import os
from pathlib import Path
import platform
import pwd
import re
import secrets
import ssl
import subprocess
import sys
import tempfile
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


def check_webhook(site):
    token = workspace(site)
    endpoint = f"/api/workspace/sites/{site}/webhook"
    info = request(endpoint)
    require(info["state"] == "paused" and info["receiver_host"] == "monitor.invalid",
            "unexpected initial webhook state")
    update = dict(enabled=True, topics=["tls"], binding=info["binding"], revision=info["revision"])
    request(endpoint, update, expected=403)
    request(endpoint, update, token=token)
    try:
        request(endpoint, update, token=token, expected=409)
        for _ in range(55):
            info = request(endpoint)
            if info["state"] == "failed":
                break
            time.sleep(2)
        require(info["state"] == "failed" and info["failures"] >= 1 and info["next_attempt_at"],
                "missing retry receipt")
    finally:
        update.update(enabled=False, revision=request(endpoint)["revision"])
        request(endpoint, update, token=token)
    require(request(endpoint)["state"] == "paused", "pause did not persist")
    count, = query(f"SELECT count(*) FROM audit_events WHERE action='site.webhook_saved' AND target_id={int(site)}")
    require(int(count) >= 2, "missing webhook audit")


if __name__ == "__main__":
    os_release = platform.freedesktop_os_release()
    require(os_release.get("ID") == "ubuntu" and os_release.get("VERSION_ID") == "26.04"
            and os.geteuid() == 0 and sys.argv[1:] == ["--disposable-guest"], "unsupported guest")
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
    drop = Path("/run/systemd/system/nakpanel.service.d/90-site-api-guest.conf")
    pid = int(subprocess.check_output(["systemctl", "show", "-p", "MainPID", "--value", "nakpanel.service"]))
    require(b"NAKPANEL_SITE_WEBHOOK_FILE=" not in Path(f"/proc/{pid}/environ").read_bytes(),
            "refusing to override an installed receiver")
    with tempfile.TemporaryDirectory(dir="/run", prefix="site-api-") as d:
        entry = dict(url="https://monitor.invalid/phase87", secret_hex=secrets.token_hex(32),
                     client_user_id=int(user), site_id=int(site), domain=domain)
        owner = pwd.getpwnam("nakpanel")
        file = Path(d, "receiver.json")
        file.write_text(json.dumps([entry]))
        file.chmod(0o600)
        os.chown(file, owner.pw_uid, owner.pw_gid)
        os.chown(d, 0, owner.pw_gid)
        os.chmod(d, 0o710)
        drop.parent.mkdir(exist_ok=True)
        with drop.open("x") as f:
            f.write(f"[Service]\nEnvironment=NAKPANEL_SITE_WEBHOOK_FILE={file}\n")
        try:
            restart()
            check_webhook(site)
        finally:
            drop.unlink()
            restart()
    print("PASS paused default, signed worker failure, retry receipt, stale revision, pause and audit")
