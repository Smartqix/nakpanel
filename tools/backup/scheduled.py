#!/usr/bin/python3 -I
"""Root-owned profile runner for scheduled, verified Restic snapshots."""
import argparse
import json
import os
from pathlib import Path
import re
import subprocess
import sys
from types import SimpleNamespace

if __name__ == "__main__":
    sys.path.insert(0, str(Path(__file__).resolve().parent))
import site_snapshots as snapshots

CONFIG = Path("/etc/nakpanel-incremental")
ACTIONS = ("register", "rotate", "poll", "list", "check", "restore")


def binding(profile):
    required = {"site_id", "site", "state", "password_file", "repository_id",
                "max_snapshots", "max_source_mb"}
    snapshots.require(required <= set(profile) <= required | {"sftp"}, "Invalid profile fields")
    snapshots.validate_site(profile["site"])
    for name, maximum in (("max_snapshots", 1000), ("max_source_mb", 102400), ("site_id", 2**63 - 1)):
        value = profile[name]
        snapshots.require(type(value) is int and 1 <= value <= maximum, "Invalid " + name)
    snapshots.require(re.fullmatch("[0-9a-f]{32}", profile["repository_id"]), "Invalid repository identifier")
    snapshots.require("sftp" not in profile or profile["sftp"], "Do not supply an empty SFTP target")
    return {
        "repository_id": profile["repository_id"],
        "document_root": "/".join(profile["site"].split("/")[:6]),
        "storage": "sftp" if "sftp" in profile else "local",
        "site_id": profile["site_id"],
        "max_snapshots": profile["max_snapshots"],
        "max_source_mb": profile["max_source_mb"],
    }


def panel(action, payload):
    result = subprocess.run([
        "/usr/sbin/runuser", "-u", "nakpanel", "--", "/usr/local/bin/panelctl",
        "--actor", "incremental-runner", "backup-server", "incremental", action,
    ], env={"PATH": "/usr/local/bin:/usr/bin:/bin", "LC_ALL": "C.UTF-8",
            "NAKPANEL_DATABASE_URL": "postgres:///nakpanel?host=/var/run/postgresql&sslmode=disable"},
       cwd="/", input=json.dumps(payload).encode(), stdout=subprocess.PIPE,
       timeout=60, check=True)
    return json.loads(result.stdout)["revision"]


def execute(action, profile, snapshot=None, previous_id=None):
    payload = binding(profile)
    args = SimpleNamespace(action=action, snapshot=snapshot, site=profile["site"], state=profile["state"],
                           password_file=profile["password_file"], restic="/usr/bin/restic")

    def run(verb):
        args.action = verb
        return snapshots.run(args, remote=profile.get("sftp"), limits=payload,
                             repository_id=payload["repository_id"])

    if action in ("register", "rotate"):
        if action == "rotate":
            snapshots.require(re.fullmatch("[0-9a-f]{32}", previous_id or "")
                              and previous_id != payload["repository_id"], "Provide the previous repository ID")
            payload["previous_id"] = previous_id
        if (Path(args.state) / "operator-id").is_file():
            run("check")  # Retry registration after an interrupted database write.
        else:
            run("init")
        panel(action, payload)
        return {"registered": True, "enabled": False}
    if action != "poll":
        return run(action)
    revision = panel("claim", payload)
    if not revision:
        return None
    completion = dict(payload, revision=revision, result="failed")
    try:
        result = run("backup")
        completion.update(result="verified", snapshot=result["snapshot_id"],
                          logical_bytes=result["total_bytes_processed"], used_snapshots=result["used_snapshots"])
    except snapshots.CapacityError:
        completion["result"] = "capacity"
        raise
    finally:
        panel("finish", completion)
    return {"verified": True, "snapshot": completion["snapshot"]}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=ACTIONS)
    parser.add_argument("profile")
    parser.add_argument("--snapshot")
    parser.add_argument("--previous-id")
    args = parser.parse_args()
    try:
        snapshots.validate_platform()
        snapshots.require(re.fullmatch("[a-z][a-z0-9-]{0,47}", args.profile), "Invalid profile name")
        snapshots.require((args.action == "restore") == bool(args.snapshot), "Only restore requires --snapshot")
        snapshots.require((args.action == "rotate") == bool(args.previous_id), "Only rotate requires --previous-id")
        config = snapshots.secure_path(str(CONFIG / (args.profile + ".json")), private=True)
        result = execute(args.action, json.loads(config.read_text()), args.snapshot, args.previous_id)
        if result is not None:
            print(json.dumps(result))
    except (OSError, ValueError, TypeError, KeyError, IndexError, subprocess.SubprocessError) as exc:
        print(f"Incremental backup failed: {exc}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
