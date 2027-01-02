#!/usr/bin/env python3
"""Fail closed unless the local release matches a passing push to main."""
import argparse
import json
from pathlib import Path
import re
import subprocess

REPO = "Smartqix/nakpanel"
REQUIRED = {
    "unit + generated-code + go test",
    "static release build policy (both architectures)",
    "adversarial security + reliability gate (Multipass)",
}


def eligible(commit, manifest, run, jobs):
    passed = {job["name"] for job in jobs if job.get("conclusion") == "success"}
    return bool(re.fullmatch("[0-9a-f]{40}", commit)
                and manifest.get("commit") == commit
                and manifest.get("development") is False
                and run.get("head_sha") == commit
                and run.get("head_branch") == "main"
                and run.get("event") == "push"
                and run.get("path") == ".github/workflows/ci.yml"
                and run.get("conclusion") == "success"
                and run.get("status") == "completed"
                and REQUIRED <= passed)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("bundle", type=Path)
    parser.add_argument("run", type=int)
    parser.add_argument("--public-key", required=True)
    parser.add_argument("--architecture", choices=["amd64", "arm64"], required=True)
    args = parser.parse_args()
    subprocess.run(["python3", str(Path(__file__).with_name("verify.py")), "--bundle", str(args.bundle),
                    "--architecture", args.architecture, "--version", Path("VERSION").read_text().strip(),
                    "--public-key", args.public_key], check=True)
    manifest = json.loads((args.bundle / "manifest.json").read_text())
    def remote(path):
        return json.loads(subprocess.check_output(["gh", "api", f"repos/{REPO}/{path}"], timeout=30))
    path = f"actions/runs/{args.run}"
    run = remote(path)
    jobs = remote(path + "/jobs?per_page=100")["jobs"]
    commit = remote("git/ref/heads/main")["object"]["sha"]
    if not eligible(commit, manifest, run, jobs):
        raise SystemExit("Release denied. Check signature class, main commit and required CI jobs.")
    print("Verified promotion", commit)


if __name__ == "__main__":
    main()
