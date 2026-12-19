#!/usr/bin/env python3
"""Stage an operator-selected Nakpanel release without executing its contents."""
import argparse
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import re
import shutil
import stat
import subprocess
import sys
import tarfile
import tempfile
import urllib.parse
import urllib.request

# Only the local, trusted verifier may inspect downloaded code.
sys.path.insert(0, str(Path(__file__).resolve().parents[2] / 'deploy' / 'release'))
from verify import verify_bundle

MAX_ARCHIVE = 256 << 20
MAX_CONTENT = 768 << 20
MAX_ENTRIES = 4096


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args):
        raise ValueError('Use the final HTTPS URL. Redirects are disabled.')


def download(source, dest, digest):
    if source.startswith('https://'):
        url = urllib.parse.urlsplit(source)
        if not url.hostname or url.username is not None or url.query or url.fragment:
            raise ValueError('Use a release URL without credentials or parameters')
        handle = urllib.request.build_opener(NoRedirect).open(source, timeout=30)
    elif '://' not in source and Path(source).is_file():
        handle = open(source, 'rb')
    else:
        raise ValueError('Choose a local archive or a trusted HTTPS mirror')
    h = hashlib.sha256()
    with handle, dest.open('xb') as output:
        while chunk := handle.read(1 << 20):
            if output.tell() + len(chunk) > MAX_ARCHIVE:
                raise ValueError('Compressed size limit exceeded')
            h.update(chunk)
            output.write(chunk)
    if h.hexdigest() != digest:
        raise ValueError('Archive does not match approved digest')


def unpack(archive, base, name):
    seen, size = set(), 0
    with tarfile.open(archive, 'r:gz') as tar:
        for item in tar:
            path = PurePosixPath(item.name)
            if (not path.parts or path.parts[0] != name or '..' in path.parts
                    or path in seen or len(seen) >= MAX_ENTRIES
                    or not (item.isdir() or item.isreg()) or item.issparse()):
                raise ValueError('Unexpected release archive entry')
            seen.add(path)
            size += item.size
            if item.size < 0 or size > MAX_CONTENT:
                raise ValueError('Expanded size limit exceeded')
            target = base / path
            if item.isdir():
                target.mkdir(parents=True, exist_ok=True)
                continue
            target.parent.mkdir(parents=True, exist_ok=True)
            with tar.extractfile(item) as source, target.open('xb') as dest:
                shutil.copyfileobj(source, dest, 1 << 20)
            # Never import ownership, ACLs, special permission bits or xattrs.
            target.chmod(0o755 if item.mode & 0o111 else 0o644)
    return base / name


def stage(source, parent, key, version, arch, commit, digest):
    if not re.fullmatch(r'[0-9]+[.][0-9]+[.][0-9]+', version) or arch not in ('amd64', 'arm64'):
        raise ValueError('Specify a stable version and a supported CPU')
    if not re.fullmatch('[a-f0-9]{40}', commit) or not re.fullmatch('[a-f0-9]{64}', digest):
        raise ValueError('Specify the exact source commit and archive digest')
    info = parent.lstat()
    if not stat.S_ISDIR(info.st_mode) or info.st_uid != os.geteuid() or info.st_mode & 0o077:
        raise ValueError('Use an existing private staging directory owned by this user')
    name = f'nakpanel-{version}-linux-{arch}'
    final = parent / (name + '-' + commit)
    if os.path.lexists(final):
        raise ValueError('This release is already staged')
    with tempfile.TemporaryDirectory(dir=parent) as work:
        archive = Path(work) / 'release.tgz'
        download(source, archive, digest)
        root = unpack(archive, Path(work), name)
        manifest = verify_bundle(root, key, version, arch)
        if manifest['commit'] != commit:
            raise ValueError('Signed commit differs from the approved release')
        root.rename(final)
    return final


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('source')
    p.add_argument('--staging', type=Path, required=True)
    p.add_argument('--public-key', type=Path, required=True)
    p.add_argument('--version', required=True)
    p.add_argument('--architecture', required=True)
    p.add_argument('--commit', required=True)
    p.add_argument('--sha256', required=True)
    a = p.parse_args()
    try:
        dest = stage(a.source, a.staging, a.public_key, a.version, a.architecture, a.commit, a.sha256)
    except (OSError, ValueError, tarfile.TarError, KeyError, TypeError, subprocess.CalledProcessError) as error:
        p.exit(1, f'Staging failed. {error}\n')
    print(json.dumps({'bundle': str(dest), 'commit': a.commit, 'installed': False}))


if __name__ == '__main__':
    main()
