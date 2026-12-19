#!/usr/bin/python3 -I
"""Encrypted, incremental Restic snapshots for an explicit Nakpanel site subtree."""

import argparse
import contextlib
import fcntl
import hashlib
import json
import os
from pathlib import Path
import platform
import pwd
import re
import shutil
import stat
import subprocess
import sys
import tempfile

LABEL = r"[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?"
SITE = re.compile(rf"/home/(nps[1-9][0-9]*)/domains/({LABEL}(?:\.{LABEL})+)/public_html(?:/[A-Za-z0-9_][A-Za-z0-9_.-]*)*")
SNAP = re.compile(r"[0-9a-f]{64}")
TAG = "nakpanel-site-files-v1"


def require(condition, message):
    if not condition:
        raise ValueError(message)


def validate_site(value):
    match = SITE.fullmatch(value)
    require(match and len(match[2]) <= 253, "Specify an absolute, canonical Nakpanel website path")
    return match[1]


def secure_path(value, *, private=False, directory=False):
    path = Path(value)
    require(path.is_absolute() and str(path) == value and ".." not in path.parts
            and not value.startswith("//") and len(path.parts) > 1, "Use an absolute canonical path")
    for parent in reversed(path.parents):
        info = parent.lstat()
        require(stat.S_ISDIR(info.st_mode) and info.st_uid == 0 and not info.st_mode & 0o022,
                "Unsafe parent directory")
    st = path.lstat()
    safe_type = stat.S_ISDIR(st.st_mode) if directory else stat.S_ISREG(st.st_mode) and st.st_nlink == 1
    require(safe_type and st.st_uid == 0 and not st.st_mode & (0o077 if private else 0o022),
            "Unsafe file or directory permissions")
    return path


def source_fd(site):
    user = validate_site(site)
    account = pwd.getpwnam(user)
    require(account.pw_dir == "/home/" + user and 10000 <= account.pw_uid <= 59999,
            "Not a managed tenant account")
    fd = os.open("/", os.O_DIRECTORY)
    try:
        for i, part in enumerate(Path(site).parts[1:]):
            child = os.open(part, os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=fd)
            os.close(fd)
            fd = child
            st = os.fstat(fd)
            if i < 4:
                require(st.st_uid == 0 and not st.st_mode & 0o022, "Untrusted hosting directory")
            else:
                require(st.st_uid == account.pw_uid, "Not the requested tenant's directory")
        return os.dup(fd), account.pw_uid
    finally:
        os.close(fd)


def version(info):
    return info.st_dev, info.st_ino, info.st_mtime_ns, info.st_ctime_ns, info.st_size


class CapacityError(ValueError):
    pass


def collect(fd, output, uid, dev, depth=0, budget=None):
    """Read only pinned tenant files. Restic never traverses tenant-controlled paths."""
    require(depth <= 80, "Directory nesting limit exceeded")
    start = os.fstat(fd)
    for name in os.listdir(fd):
        require(not any(ord(c) < 32 or ord(c) == 127 for c in name), "Unsupported file name")
        name.encode("utf-8")
        item = os.stat(name, dir_fd=fd, follow_symlinks=False)
        require(item.st_uid == uid and item.st_dev == dev, "File ownership or device mismatch")
        if budget is not None:
            budget[0] -= item.st_size if stat.S_ISREG(item.st_mode) else 0
            budget[1] -= 1
            if min(budget) < 0:
                raise CapacityError("Source exceeds the operator limit")
        path = output / name
        if stat.S_ISDIR(item.st_mode):
            child = os.open(name, os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=fd)
            try:
                require(version(item) == version(os.fstat(child)), "Directory changed before snapshot")
                path.mkdir(mode=0o700)
                collect(child, path, uid, dev, depth+1, budget)
            finally:
                os.close(child)
        else:
            require(stat.S_ISREG(item.st_mode) and item.st_nlink == 1, "Links or special files are unsupported")
            raw = os.open(name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=fd)
            with os.fdopen(raw, "rb") as source, path.open("xb") as target:
                require(version(item) == version(os.fstat(raw)), "File changed before snapshot")
                remaining = item.st_size
                while remaining:
                    block = source.read(min(remaining, 1 << 20))
                    require(block, "File truncated during snapshot")
                    target.write(block)
                    remaining -= len(block)
                require(version(item) == version(os.fstat(raw)), "File changed during snapshot")
        os.utime(path, ns=(item.st_mtime_ns, item.st_mtime_ns))
    require(version(start) == version(os.fstat(fd)), "Directory changed during snapshot")


def validate_platform():
    release = platform.freedesktop_os_release()
    require((release["ID"], release["VERSION_ID"], release["VERSION_CODENAME"]) ==
            ("ubuntu", "26.04", "resolute"), "Requires Ubuntu 26.04 Resolute")
    require(os.geteuid() == 0, "Requires root")
    os.umask(0o077)


def repository_args(state, remote):
    if not remote:
        return ["--repo", state / "repository"]
    require(isinstance(remote, dict) and set(remote) == {
        "host", "port", "username", "directory", "identity_file", "known_hosts"
    }, "Provide a complete, dedicated SFTP configuration")
    host, user, port = remote["host"], remote["username"], remote["port"]
    directory = remote["directory"]
    require(len(host) <= 253 and re.fullmatch(rf"{LABEL}(?:\.{LABEL})*", host) and
            re.fullmatch("[a-z_][a-z0-9_-]{0,63}", user) and
            type(port) is int and 1 <= port <= 65535 and
            re.fullmatch(r"(?:/[a-zA-Z0-9_][a-zA-Z0-9_./-]*)", directory)
            and ".." not in Path(directory).parts and str(Path(directory)) == directory,
            "Invalid SFTP address")
    identity, pins = (secure_path(remote[key], private=True) for key in ("identity_file", "known_hosts"))
    for path in (identity, pins):
        require(re.fullmatch(r"/[A-Za-z0-9_/.-]+", str(path)) and not path.is_relative_to(state)
                and path.stat().st_size > 0, "Use separate, private SSH files with simple names")
    ssh_args = [
        "-F", "/dev/null", "-i", str(identity), "-oIdentitiesOnly=yes", "-oIdentityAgent=none",
        "-oBatchMode=yes", "-oPreferredAuthentications=publickey", "-oStrictHostKeyChecking=yes", "-oUpdateHostKeys=no",
        "-oGlobalKnownHostsFile=/dev/null", "-oUserKnownHostsFile=" + str(pins),
        "-oConnectTimeout=20", "-oServerAliveInterval=15", "-oServerAliveCountMax=3",
    ]
    return ["--repo", f"sftp://{user}@{host}:{port}/{directory}", "-o", "sftp.args=" + " ".join(ssh_args)]


def drill(restic, snapshot, state, stage):
    """Verify a separate extraction against staged content before approving it."""
    with tempfile.TemporaryDirectory(prefix="verify-", dir=state) as target:
        restic("restore", snapshot, "--target", target, "--verify", "--overwrite", "never",
               "--exclude-xattr", "*")
        def fail(error):
            raise error

        def inventory(root):
            entries = {}
            for current, dirs, files in os.walk(root, onerror=fail):
                for name in dirs + files:
                    path = Path(current) / name
                    entry = path.lstat()
                    relative = path.relative_to(root)
                    if stat.S_ISDIR(entry.st_mode):
                        entries[relative] = None
                    else:
                        require(stat.S_ISREG(entry.st_mode), "Unexpected restored file type")
                        with path.open("rb") as f:
                            entries[relative] = hashlib.file_digest(f, "sha256").digest()
            return entries
        require(inventory(stage) == inventory(Path(target)), "Restored files differ from the staged snapshot")


def run(args, *, remote=None, limits=None, repository_id=None):
    validate_platform()
    validate_site(args.site)
    state = secure_path(args.state, directory=True, private=True)
    require(state.is_relative_to("/var/backups") or state.is_relative_to("/mnt") or
            state.is_relative_to("/var/lib/nakpanel-qualification"), "Use dedicated private backup storage")
    secret = secure_path(args.password_file, private=True)
    require(not secret.is_relative_to(state) and secret.stat().st_size > 0,
            "Provide a separate nonempty root-only Restic password file")
    binary = secure_path(args.restic)
    require(not binary.is_relative_to(state), "Keep the Restic binary separate from backup storage")
    repo = state / "repository"
    backend = repository_args(state, remote)
    binding = state / "source"
    approved = state / "snapshots"

    def restic(*command, cwd=state):
        result = subprocess.run([binary, "--no-cache", *backend, "--password-file", secret, *command],
                                env={"PATH": "/usr/bin:/bin", "LC_ALL": "C.UTF-8", "TMPDIR": str(state)},
                                cwd=cwd, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, check=False)
        require(result.returncode == 0, f"Restic exited with status {result.returncode}")
        return result.stdout

    with contextlib.closing(os.fdopen(os.open(state/".lock", os.O_RDWR | os.O_CREAT | os.O_NOFOLLOW, 0o600), "r+")) as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        if args.action == "init":
            require(set(state.iterdir()) == {state/".lock"}, "Initialize an empty directory only")
            fd, _ = source_fd(args.site)
            os.close(fd)
            restic("init")
            approved.mkdir()
            binding.write_text(args.site)
            if repository_id:
                (state / "operator-id").write_text(repository_id)
                (state / "restic-id").write_text(json.loads(restic("cat", "config"))["id"])
            return {"initialized": True, "site": args.site}

        if not remote:
            secure_path(str(repo), directory=True, private=True)
        secure_path(str(approved), directory=True, private=True)
        require(secure_path(str(binding), private=True).read_text() == args.site, "Repository scope mismatch")

        if repository_id:
            require(secure_path(str(state / "operator-id"), private=True).read_text() == repository_id,
                    "Operator repository mismatch")
            expected = secure_path(str(state / "restic-id"), private=True).read_text()
            require(expected == json.loads(restic("cat", "config"))["id"], "Restic repository mismatch")
        else:
            require(not (state / "operator-id").exists(), "Use the registered profile for this repository")
        if args.action == "check":
            restic("check", "--read-data")
            return {"verified": True}
        if args.action == "backup":
            budget = None
            if limits:
                count = len(json.loads(restic("--json", "snapshots")))
                if count >= limits["max_snapshots"]:
                    raise CapacityError("Snapshot limit reached")
                budget = [limits["max_source_mb"] << 20, 100000]
            stage = state / "source-files"
            stage.mkdir()
            try:
                fd, uid = source_fd(args.site)
                try:
                    collect(fd, stage, uid, os.fstat(fd).st_dev, budget=budget)
                finally:
                    os.close(fd)
                lines = restic("--json", "backup", "--tag", TAG, "--one-file-system", "--host",
                               "nakpanel-site", ".", cwd=stage)
                summary = json.loads(lines.splitlines()[-1])
                snapshot = summary.get("snapshot_id", "")
                require(summary.get("message_type") == "summary" and SNAP.fullmatch(snapshot),
                        "No complete snapshot")
                if limits:
                    drill(restic, snapshot, state, stage)
                    summary["used_snapshots"] = count + 1
                (approved / snapshot).touch(exist_ok=False)
                return summary
            finally:
                shutil.rmtree(stage)

        snapshots = [item for item in json.loads(restic("--json", "snapshots"))
                     if SNAP.fullmatch(item["id"]) and (approved/item["id"]).is_file()
                     and item.get("tags") == [TAG] and item["hostname"] == "nakpanel-site"]
        if args.action == "list":
            return [{"id": s["id"], "time": s["time"], "parent": s.get("parent")} for s in snapshots]
        require(SNAP.fullmatch(args.snapshot or "") and any(s["id"] == args.snapshot for s in snapshots),
                "Select a complete snapshot from this repository by full ID")
        output = Path(tempfile.mkdtemp(prefix="recovery-", dir=state))
        try:
            restic("restore", args.snapshot, "--target", output, "--verify",
                   "--overwrite", "never", "--exclude-xattr", "*")
        except BaseException:
            shutil.rmtree(output)
            raise
        return {"snapshot": args.snapshot, "recovered_to": str(output), "verified": True}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=["init", "backup", "check", "list", "restore"])
    parser.add_argument("--site", required=True)
    parser.add_argument("--state", required=True)
    parser.add_argument("--password-file", required=True)
    parser.add_argument("--restic", default="/usr/bin/restic")
    parser.add_argument("--snapshot")
    args = parser.parse_args()
    try:
        require((args.action == "restore") == bool(args.snapshot), "Only restore requires --snapshot")
        print(json.dumps(run(args)))
    except (OSError, KeyError, ValueError, IndexError) as exc:
        print(f"Snapshot operation failed: {exc}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
