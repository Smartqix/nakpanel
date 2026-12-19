#!/usr/bin/env python3
"""External HTTPS probe. Run off-host from cron. Exit 2 signals a critical failure."""
import argparse
import datetime
import json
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


def retain(path, record):
    previous = []
    if path.exists():
        if path.stat().st_size > 2000000:
            raise ValueError("History exceeds size limit")
        previous = path.read_text().splitlines()[-1439:]
    with tempfile.NamedTemporaryFile(dir=path.parent, mode="w", delete=False) as target:
        target.write("\n".join(previous+[json.dumps(record)])+"\n")
    os.replace(target.name, path)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("url")
    parser.add_argument("--expect", default="")
    parser.add_argument("--history", type=Path)
    args = parser.parse_args()
    started = time.monotonic()
    record = {"utc": datetime.datetime.now(datetime.timezone.utc).isoformat(), "ok": False}
    try:
        record["status"] = probe(args.url, args.expect, 10)
        record["ok"] = True
    except urllib.error.HTTPError as exc:
        record["status"] = exc.code
    except (OSError, ValueError) as exc:
        record["error"] = type(exc).__name__
    record["ms"] = round(1000 * (time.monotonic() - started))
    if args.history:
        retain(args.history, record)
    print(json.dumps(record))
    return 0 if record["ok"] else 2


if __name__ == "__main__":
    raise SystemExit(main())
