#!/usr/bin/env python3
"""Check a signed release channel, optionally staging an eligible build."""
import argparse
import datetime
import hashlib
import json
from pathlib import Path
import re
import subprocess
import sys
import tarfile
import tempfile
import urllib.parse
import urllib.request

sys.path.insert(0, str(Path(__file__).resolve().parent))
from stage import NoRedirect, stage


def read(source, limit):
    parts = urllib.parse.urlsplit(source)
    if parts.scheme == "https" and parts.hostname and parts.username is None and not parts.query and not parts.fragment:
        stream = urllib.request.build_opener(NoRedirect).open(source, timeout=20)
    elif not parts.scheme and not parts.netloc and Path(source).is_file():
        stream = open(source, "rb")
    else:
        raise ValueError("Use a trusted HTTPS or local channel")
    with stream:
        data = stream.read(limit + 1)
    if not data or len(data) > limit:
        raise ValueError("Invalid channel file size")
    return data


def unique(pairs):
    obj = dict(pairs)
    if len(obj) != len(pairs):
        raise ValueError("Duplicate channel property")
    return obj


def version(value):
    if not isinstance(value, str) or not re.fullmatch(r"(0|[1-9][0-9]{0,6})(\.(0|[1-9][0-9]{0,6})){2}", value):
        raise ValueError("Use a three-part release version")
    return tuple(map(int, value.split(".")))


def check(source, key, name, host_id, architecture, installed, min_sequence, now):
    signed = read(source, 16384)
    signature = read(source + ".sig", 4096)
    with tempfile.TemporaryDirectory() as temp:
        sig = Path(temp) / "signature"
        sig.write_bytes(signature)
        subprocess.run(["openssl", "dgst", "-sha256", "-verify", str(key), "-signature", str(sig)],
                       input=signed, check=True, stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)
    feed = json.loads(signed, object_pairs_hook=unique)
    required = {"schema", "channel", "sequence", "expires", "rollout", "version", "commit", "archives"}
    if (not isinstance(feed, dict) or set(feed) != required or feed["schema"] != "nakpanel.channel.v1"
            or name not in ("stable", "candidate") or feed["channel"] != name
            or type(feed["sequence"]) is not int or min_sequence < 1 or feed["sequence"] < min_sequence
            or type(feed["rollout"]) is not int or not 0 <= feed["rollout"] <= 100
            or not re.fullmatch("[a-f0-9]{40}", feed["commit"])
            or not re.fullmatch("[A-Za-z0-9_.-]{1,128}", host_id)):
        raise ValueError("Invalid or stale channel")
    expires = datetime.datetime.strptime(feed["expires"], "%Y-%m-%dT%H:%M:%SZ").replace(tzinfo=datetime.timezone.utc)
    if not now < expires <= now + datetime.timedelta(days=30):
        raise ValueError("Channel expired or valid for too long")
    archives = feed["archives"]
    if (not isinstance(archives, dict) or not set(archives) <= {"arm64", "amd64"} or architecture not in archives
            or any(not re.fullmatch("[a-f0-9]{64}", value) for value in archives.values())):
        raise ValueError("Invalid or unavailable release architecture")
    # Stable across percentage changes. The host ID never leaves this process.
    bucket = int.from_bytes(hashlib.sha256((name + "/" + host_id).encode()).digest()[:8], "big") % 100
    if version(feed["version"]) < version(installed):
        raise ValueError("Channel would downgrade the installed version")
    if version(feed["version"]) == version(installed):
        return feed, "current"
    return feed, "eligible" if bucket < feed["rollout"] else "held"


def run(args):
    feed, state = check(args.channel_file, args.channel_key, args.name, args.host_id, args.architecture,
                        args.installed, args.min_sequence, datetime.datetime.now(datetime.timezone.utc))
    report = {k: feed[k] for k in ("channel", "sequence", "version", "commit", "rollout")}
    report.update(state=state, installed=False)
    if args.stage and state == "eligible":
        filename = f'nakpanel-{feed["version"]}-linux-{args.architecture}.tar.gz'
        # Never let the index direct network traffic to another origin or path.
        archive = urllib.parse.urljoin(args.channel_file, filename)
        dest = stage(archive, args.stage, args.release_key, feed["version"], args.architecture,
                     feed["commit"], feed["archives"][args.architecture])
        report.update(state="staged", bundle=str(dest))
    return report


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("channel_file")
    p.add_argument("--name", choices=["candidate", "stable"], required=True)
    p.add_argument("--channel-key", type=Path, required=True)
    p.add_argument("--min-sequence", type=int, required=True, help="Latest independently accepted channel sequence")
    p.add_argument("--host-id", required=True, help="Stable local deployment ID")
    p.add_argument("--installed", required=True, help="Current three-part version")
    p.add_argument("--architecture", choices=["amd64", "arm64"], required=True)
    p.add_argument("--stage", type=Path, help="Private staging directory")
    p.add_argument("--release-key", type=Path, help="Independent production release public key")
    args = p.parse_args()
    if args.stage and not args.release_key:
        p.error("--stage requires --release-key")
    try:
        print(json.dumps(run(args)))
    except (ValueError, KeyError, TypeError, OSError, tarfile.TarError, subprocess.CalledProcessError) as exc:
        p.exit(1, f"Channel check failed ({type(exc).__name__}). Verify trust, sequence, expiry and release files.\n")


if __name__ == "__main__":
    main()
