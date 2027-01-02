#!/usr/bin/env python3
"""External HTTPS probe. Run off-host from cron. Exit 2 signals a critical failure."""
import argparse
import datetime
import json
import http.client
import stat
import os
from pathlib import Path
import ssl
import socket
import smtplib
import imaplib
import subprocess
import ipaddress
import re
import tempfile
import time
import urllib.parse
import urllib.request
import urllib.error


class SameHost(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        a, b = map(urllib.parse.urlsplit, (req.full_url, newurl))
        if b.scheme != "https" or a.netloc != b.netloc:
            raise ValueError("Redirect left the expected HTTPS origin")
        return super().redirect_request(req, fp, code, msg, headers, newurl)


def probe(url, expected, timeout):
    parts = urllib.parse.urlsplit(url)
    if parts.scheme != "https" or not parts.hostname or parts.username is not None or parts.query or parts.fragment:
        raise ValueError("Use an HTTPS URL without credentials, query or fragment")
    opener = urllib.request.build_opener(SameHost, urllib.request.HTTPSHandler(context=ssl.create_default_context()))
    with opener.open(url, timeout=timeout) as response:
        if not 200 <= response.status < 300:
            raise ValueError("Unexpected status")
        if expected and expected.encode() not in response.read(65536):
            raise ValueError("Expected text missing from first 64 KiB")
        return response.status


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args):
        raise ValueError("Webhook redirects are disabled")


def notify(file, event):
    # Webhook paths and query strings can contain tokens. Never log them.
    fd = os.open(file, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    with os.fdopen(fd, "r") as stream:
        info = os.fstat(fd)
        if (not stat.S_ISREG(info.st_mode) or info.st_uid != os.geteuid()
                or info.st_mode & 0o077 or info.st_size > 4096):
            raise ValueError("Use a private, owner-only webhook file")
        url = stream.read().strip()
    target = urllib.parse.urlsplit(url)
    if target.scheme != "https" or not target.hostname or target.username is not None or target.fragment:
        raise ValueError("Use a trusted HTTPS webhook URL")
    request = urllib.request.Request(url, data=json.dumps(event).encode(),
                                     headers={"Content-Type": "application/json"})
    opener = urllib.request.build_opener(NoRedirect, urllib.request.HTTPSHandler(context=ssl.create_default_context()))
    with opener.open(request, timeout=8) as response:
        if not 200 <= response.status < 300:
            raise ValueError("Webhook declined")


def alert(record, last, file):
    record["failures"] = 0 if record["ok"] else last.get("failures", 0) + 1
    record["alerted"] = last.get("alerted", False)
    if record["alerted"]:
        record["service"] = last.get("service", "HTTPS")
    if record["alerted"] and record["ok"]:
        state = "recovered"
    elif not record["alerted"] and record["failures"] >= 2:
        state = "down"
    else:
        return
    event = {key: record[key] for key in ("host", "utc", "ms", "status", "error") if key in record}
    event["event"] = state
    event["text"] = f'{record.get("service", "HTTPS")} {state} · {record["host"]}'
    try:
        notify(file, event)
    except (OSError, ValueError, http.client.HTTPException, imaplib.IMAP4.error, subprocess.TimeoutExpired):
        record["delivery"] = "failed"
    else:
        record["delivery"] = state
        record["alerted"] = state == "down"


def retain(path, record, webhook=None):
    previous = []
    if path.exists():
        if path.stat().st_size > 2000000:
            raise ValueError("History exceeds size limit")
        previous = path.read_text().splitlines()[-1439:]
    if webhook:
        last = json.loads(previous[-1]) if previous else {}
        if last.get("host", record["host"]) != record["host"]:
            raise ValueError("Use a separate history file for each target")
        alert(record, last, webhook)
    with tempfile.NamedTemporaryFile(dir=path.parent, mode="w", delete=False) as target:
        target.write("\n".join(previous+[json.dumps(record)])+"\n")
    os.replace(target.name, path)


def authority_serial(zone, address):
    # An explicit address and an authoritative UDP/TCP response are
    # required. Recursive cache answers cannot establish replication.
    ip = ipaddress.ip_address(address)
    if not re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9.-]{0,251}", zone):
        raise ValueError("Invalid zone")
    answer = subprocess.run(["dig", "@" + str(ip), zone, "SOA", "+norecurse", "+time=3",
                             "+tries=1", "+noall", "+comments", "+answer"], capture_output=True,
                            text=True, timeout=6)
    if answer.returncode or "status: NOERROR" not in answer.stdout or not re.search(
            r"flags: [^;]*\baa\b", answer.stdout):
        raise ValueError("Not authoritative")
    for line in answer.stdout.splitlines():
        fields = line.split()
        if (len(fields) >= 11 and fields[0].lower() == zone.lower().rstrip(".") + "."
                and fields[2:4] == ["IN", "SOA"]):
            return int(fields[6])
    raise ValueError("SOA missing")


def replicas(zone, servers):
    if len(set(map(ipaddress.ip_address, servers))) < 2:
        raise ValueError("Distinct authoritative addresses required")
    serials = {authority_serial(zone, address) for address in servers}
    if len(serials) != 1:
        raise ValueError("SOA serials differ")
    return serials.pop()


def require_validity(tls, days):
    if days:
        expires = ssl.cert_time_to_seconds(tls.getpeercert()["notAfter"])
        if expires - time.time() < days * 86400:
            raise ValueError("Certificate expires soon")


def mail_tls(host, days):
    ctx = ssl.create_default_context()
    with smtplib.SMTP(host, 587, timeout=8) as smtp:
        smtp.starttls(context=ctx)
        require_validity(smtp.sock, days)
        if smtp.ehlo()[0] != 250 or smtp.noop()[0] != 250:
            raise ValueError("SMTP check failed")
    with imaplib.IMAP4_SSL(host, 993, ssl_context=ctx, timeout=8) as imap:
        require_validity(imap.sock, days)
        if imap.noop()[0] != "OK":
            raise ValueError("IMAP check failed")


def check_expiry(host, port, days):
    with socket.create_connection((host, port), timeout=8) as conn:
        with ssl.create_default_context().wrap_socket(conn, server_hostname=host) as tls:
            require_validity(tls, days)


def heartbeat(path, max_age):
    if not path.is_file() or path.stat().st_size > 2000000:
        raise ValueError("Probe history unavailable")
    lines = path.read_text().splitlines()
    last = json.loads(lines[-1]) if lines else None
    if not isinstance(last, dict) or not isinstance(last.get("utc"), str):
        raise ValueError("Probe timestamp missing")
    stamp = datetime.datetime.fromisoformat(last["utc"])
    if not stamp.tzinfo or not 0 <= time.time() - stamp.timestamp() < max_age:
        raise ValueError("Probe heartbeat stale")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("url")
    parser.add_argument("--expect", default="")
    parser.add_argument("--history", type=Path)
    parser.add_argument("--webhook-file", type=Path, help="Private file containing the alert receiver HTTPS URL")
    parser.add_argument("--zone")
    parser.add_argument("--authority", action="append", default=[])
    parser.add_argument("--mail-host")
    parser.add_argument("--expiry-days", type=int, default=0)
    parser.add_argument("--watch-history", type=Path, help="Check another probe's heartbeat instead of contacting the target")
    parser.add_argument("--max-age", type=int, default=900)
    args = parser.parse_args()
    if args.watch_history and (not args.history or args.history.resolve() == args.watch_history.resolve()
                               or not 60 <= args.max_age <= 86400 or args.mail_host or args.zone or args.expiry_days or args.expect):
        parser.error("Use a separate heartbeat history and an age in seconds between 60 and 86400")
    if bool(args.zone) != bool(args.authority) or len(args.authority) > 8 or not 0 <= args.expiry_days <= 90:
        parser.error("Specify a zone and two to eight authorities, and a valid certificate horizon")
    if args.webhook_file and not args.history:
        parser.error("--webhook-file requires --history")
    if args.webhook_file and args.webhook_file.resolve() == args.history.resolve():
        parser.error("Choose separate webhook and history files")
    started = time.monotonic()
    record = {"utc": datetime.datetime.now(datetime.timezone.utc).isoformat(), "ok": False}
    try:
        if args.watch_history:
            record["service"] = "Monitor heartbeat"
            heartbeat(args.watch_history, args.max_age)
        else:
            record["status"] = probe(args.url, args.expect, 10)
            if args.expiry_days:
                target = urllib.parse.urlsplit(args.url)
                check_expiry(target.hostname, target.port or 443, args.expiry_days)
            if args.zone:
                record["service"] = "Authoritative DNS"
                record["serial"] = replicas(args.zone, args.authority)
            if args.mail_host:
                record["service"] = "Mail TLS"
                mail_tls(args.mail_host, args.expiry_days)
        record["ok"] = True
    except urllib.error.HTTPError as exc:
        record["status"] = exc.code
    except (OSError, ValueError, http.client.HTTPException, imaplib.IMAP4.error, subprocess.TimeoutExpired) as exc:
        record["error"] = type(exc).__name__
    record["ms"] = round(1000 * (time.monotonic() - started))
    if args.webhook_file:
        target = urllib.parse.urlsplit(args.url)
        if target.scheme != "https" or not target.hostname or target.username is not None:
            parser.error("Use an HTTPS target without credentials")
        record["host"] = target.hostname
    if args.history:
        retain(args.history, record, args.webhook_file)
    print(json.dumps(record))
    if record.get("delivery") == "failed":
        return 3
    return 0 if record["ok"] else 2


if __name__ == "__main__":
    raise SystemExit(main())
