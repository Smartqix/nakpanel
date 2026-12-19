"""Read-only PHP 8.6 inventory. Never activate package sources or runtimes."""
import argparse
from datetime import datetime, timedelta, timezone
from email.parser import Parser
from email.utils import parsedate_to_datetime
from hashlib import sha256
from io import BytesIO
import json
import lzma
from pathlib import Path
import re
import subprocess
import sys
from tempfile import TemporaryDirectory

INSTALL = Path(__file__).resolve().parents[2] / "deploy" / "install"
sys.path.insert(0, str(INSTALL))
import sury_verify

BASE = "https://packages.sury.org/php/dists/resolute/"
ARCHES = ("amd64", "arm64")
REQUIRED = "cli fpm bcmath curl gd imagick intl mbstring mysql redis soap xml zip common readline apcu igbinary".split()


def index_metadata(release, arch, now):
    fields = sury_verify.release_fields(release, arch)
    issued = parsedate_to_datetime(fields["Date"])
    if not -timedelta(minutes=10) <= now - issued <= timedelta(days=14):
        raise ValueError("Repository timestamp outside review window")
    if "Valid-Until" in fields and now >= parsedate_to_datetime(fields["Valid-Until"]):
        raise ValueError("Repository has expired")
    path = f"main/binary-{arch}/Packages.xz"
    section = release.split("\nSHA256:\n", 1)[1]
    lines = []
    for line in section.splitlines():
        if not line.startswith(" "):
            break
        digest, size, name = line.split()
        if name == path:
            lines.append((digest, int(size)))
    if len(lines) != 1 or not re.fullmatch("[a-f0-9]{64}", lines[0][0]):
        raise ValueError("Missing or ambiguous package index")
    return path, *lines[0]


def inventory(raw, arch, digest, size):
    if len(raw) != size or sha256(raw).hexdigest() != digest:
        raise ValueError(f"{arch} index identity mismatch")
    with lzma.open(BytesIO(raw)) as compressed:
        data = compressed.read(32 * 1024 * 1024 + 1)
    if len(data) > 32 * 1024 * 1024:
        raise ValueError("Packages index exceeds size limit")
    packages = {}
    for para in data.decode().split("\n\n"):
        if not para.startswith("Package: php8.6-"):
            continue
        info = Parser().parsestr(para)
        name = info["Package"][7:]
        if name not in REQUIRED:
            continue
        if (name in packages or info["Architecture"] != arch or
                not re.fullmatch("[a-f0-9]{64}", info["SHA256"] or "") or
                "debsuryorg26.04" not in (info["Version"] or "")):
            raise ValueError(f"Invalid or ambiguous {arch} {name}")
        packages[name] = info["Version"]
    absent = sorted(set(REQUIRED) - packages.keys())
    if absent:
        raise ValueError(f"Missing {arch} packages {absent}")
    if not re.fullmatch(r"8\.6\.\d+-[0-9]+\+debsuryorg26\.04[.0-9+]+", packages["cli"]):
        raise ValueError("Expected stable PHP 8.6")
    if not packages["cli"] == packages["fpm"] == packages["common"]:
        raise ValueError("CLI, FPM and common package versions differ")
    return packages


def inspect(work, cached):
    def get(path, filename):
        target = work / filename
        if cached:
            src = cached / filename
            if src.stat().st_size > 8 * 1024 * 1024:
                raise ValueError("Cached file exceeds size limit")
            target.write_bytes(src.read_bytes())
        else:
            subprocess.run(["curl", "-q", "--proto", "=https", "--fail", "--silent", "--show-error",
                            "--max-time", "45", "--max-filesize", "8388608", BASE + path, "-o", str(target)], check=True)
        return target

    key = INSTALL / "sury-php-archive-keyring.gpg"
    sury_verify.key_fingerprint(key.read_bytes())
    release = get("InRelease", "InRelease")
    result = subprocess.run(["gpgv", "--keyring", str(key), "--status-fd", "1", str(release)],
                            capture_output=True, check=True, text=True, timeout=15)
    sury_verify.signature_status(result.stdout)
    report = {"source": BASE, "release_sha256": sha256(release.read_bytes()).hexdigest(),
              "eligible_for_hosting": False, "packages": {}}
    for arch in ARCHES:
        path, digest, size = index_metadata(release.read_text(), arch, datetime.now(timezone.utc))
        report["packages"][arch] = inventory(get(path, arch + ".xz").read_bytes(), arch, digest, size)
    return report


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--cache", type=Path, help="Use InRelease, amd64.xz and arm64.xz from a local snapshot")
    try:
        with TemporaryDirectory() as work:
            print(json.dumps(inspect(Path(work), parser.parse_args().cache), indent=2))
    except (OSError, ValueError, TypeError, IndexError, KeyError, subprocess.SubprocessError, lzma.LZMAError) as err:
        sys.exit(f"Blocked: {err}")
