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
    if record["alerted"] and record["ok"]:
        state = "recovered"
    elif not record["alerted"] and record["failures"] >= 2:
        state = "down"
    else:
        return
    event = {key: record[key] for key in ("host", "utc", "ms", "status", "error") if key in record}
    event["event"] = state
    event["text"] = f'HTTPS {state} · {record["host"]}'
    try:
        notify(file, event)
    except (OSError, ValueError, http.client.HTTPException):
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


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("url")
    parser.add_argument("--expect", default="")
    parser.add_argument("--history", type=Path)
    parser.add_argument("--webhook-file", type=Path, help="Private file containing the alert receiver HTTPS URL")
    args = parser.parse_args()
    if args.webhook_file and not args.history:
        parser.error("--webhook-file requires --history")
    if args.webhook_file and args.webhook_file.resolve() == args.history.resolve():
        parser.error("Choose separate webhook and history files")
    started = time.monotonic()
    record = {"utc": datetime.datetime.now(datetime.timezone.utc).isoformat(), "ok": False}
    try:
        record["status"] = probe(args.url, args.expect, 10)
        record["ok"] = True
    except urllib.error.HTTPError as exc:
        record["status"] = exc.code
    except (OSError, ValueError, http.client.HTTPException) as exc:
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
