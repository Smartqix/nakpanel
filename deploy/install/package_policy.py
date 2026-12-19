#!/usr/bin/env python3
"""Validate the selected APT candidate's recorded repository and release."""
import re
import sys
from urllib.parse import urlparse


def allowed(policy, codename, provider="native", package=""):
    if codename != "resolute":
        return False
    match = re.search(r"^\s*Candidate:\s*(\S+)", policy, re.M)
    if match is None or match[1] == "(none)":
        return False
    candidate = match[1]
    selected = False
    for line in policy.splitlines():
        # An APT phased rollout annotates the version row, including installed
        # candidates. Unknown annotations must also end the previous version.
        version = re.fullmatch(r"\s*(?:\*\*\*\s+)?(\S+)\s+-?\d+(?:\s+(.*))?", line.rstrip())
        if version:
            annotation = version[2]
            selected = version[1] == candidate and (
                annotation is None or re.fullmatch(r"\(phased (?:100|[1-9]?[0-9])%\)", annotation) is not None
            )
            continue
        repository = re.fullmatch(r"\s*-?\d+\s+(https?://\S+)\s+(\S+)\s+\S+\s+Packages\s*", line)
        if not selected or repository is None:
            continue
        url = urlparse(repository[1])
        suite = repository[2].split("/", 1)[0]
        if suite not in (codename, codename + "-updates", codename + "-security", codename + "-backports"):
            continue
        host = url.hostname or ""
        ubuntu = host in ("archive.ubuntu.com", "security.ubuntu.com", "ports.ubuntu.com", "esm.ubuntu.com") or host.endswith(".archive.ubuntu.com")
        sury = (provider == "sury" and codename == "resolute" and suite == "resolute"
                and url.scheme == "https" and host == "packages.sury.org"
                and url.path.rstrip("/") == "/php"
                and re.fullmatch(r"php(?:-common|8\.[345]-[a-z0-9]+)", package))
        if package.startswith("php8.6-"):
            if (provider == "sury" and repository[1].rstrip("/") == "https://packages.sury.org/php"
                    and repository[2] == "resolute/main" and re.fullmatch(r"php8\.6-[a-z0-9]+", package)):
                return True
            continue
        if ubuntu or sury:
            return True
    return False


def fresh_pcre(policy):
    lines = policy.splitlines()
    candidates = re.findall(r"^  Candidate: (\S+)$", policy, re.M)
    if not lines or lines[0] != "libpcre2-8-0:" or len(candidates) != 1:
        return None
    candidate = candidates[0]
    if not re.fullmatch(r"[0-9][0-9A-Za-z.+:~-]*", candidate):
        return None
    sources = []
    selected = False
    for line in lines:
        row = re.fullmatch(r"\s*(?:\*\*\*\s+)?(\S+)\s+(-?\d+)(?:\s+(.*))?", line)
        if row:
            selected = row[1] == candidate and row[2] == "500" and row[3] is None
        elif selected and line.strip():
            sources.append(line.strip())
    if len(sources) == 1 and re.fullmatch(
        r"-?\d+ https://packages\.sury\.org/php/? resolute/main (?:amd64|arm64) Packages", sources[0]
    ):
        return candidate
    return None


def single_pcre_change(plan, candidate):
    changes = re.findall(r"^(?:Inst|Remv|Purg|Conf) .*$", plan, re.M)
    version = re.escape(candidate)
    install = rf"Inst libpcre2-8-0 (?:\[[^\]]+\] )?\({version} .+\)"
    configure = rf"Conf libpcre2-8-0 \({version} .+\)"
    return (len(changes) in (1, 2) and re.fullmatch(install, changes[0])
            and (len(changes) == 1 or re.fullmatch(configure, changes[1])))


if __name__ == "__main__":
    if sys.argv[1:] == ["--fresh-pcre"]:
        candidate = fresh_pcre(sys.stdin.read())
        if not candidate:
            sys.exit("platform: unapproved PCRE2 candidate")
        print(candidate)
    elif len(sys.argv) == 3 and sys.argv[1] == "--pcre-plan":
        if not single_pcre_change(sys.stdin.read(), sys.argv[2]):
            sys.exit("platform: expected exactly one PCRE2 package change")
    elif len(sys.argv) not in (2, 4) or not allowed(sys.stdin.read(), *sys.argv[1:]):
        sys.exit("platform: selected APT candidate lacks an allowed origin and release")
