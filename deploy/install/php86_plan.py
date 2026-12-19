#!/usr/bin/env python3
"""Reject changes outside the signed, versioned PHP 8.6 package set."""
import re
import subprocess
import sys

PACKAGES = {"php8.6-" + name for name in (
    "apcu bcmath cli common curl fpm gd igbinary imagick intl mbstring mysql readline redis soap xml zip"
).split()}


def validate(plan, architecture, policy):
    wanted = set(PACKAGES)
    core = set()
    versions = []
    for row in plan.splitlines():
        if row.startswith(('Remv ', 'Purg ')):
            raise ValueError('unexpected removal: ' + row)
        if not row.startswith('Inst '):
            continue
        change = re.fullmatch(r'Inst (php8\.6-[a-z0-9]+) \((\S+) resolute \[(arm64|amd64)\]\)', row)
        if not change or change[1] not in wanted or change[3] != architecture:
            raise ValueError('unexpected package change: ' + row)
        name, version, arch = change.groups()
        source = policy(name)
        if (f'  Candidate: {version}\n' not in source
                or not re.search(r'^ +' + re.escape(version) + r' 501\n +-?\d+ https://packages\.sury\.org/php/? resolute/main '
                                 + arch + r' Packages\s*\Z', source, re.M)):
            raise ValueError('unexpected candidate origin for ' + name)
        if name not in ('php8.6-apcu', 'php8.6-igbinary', 'php8.6-imagick', 'php8.6-redis'):
            core.add(version)
        wanted.remove(name)
        versions.append(name + '=' + version)
    if wanted or len(core) != 1 or not re.fullmatch(r'8\.6\.\d+-[0-9]+\+debsuryorg26\.04\.[0-9]+\+[0-9]+', core.pop()):
        raise ValueError('incomplete package transaction or inconsistent PHP 8.6 release')
    return versions


if __name__ == '__main__':
    if sys.argv[1:] == ['packages']:
        print(' '.join(sorted(PACKAGES)))
    else:
        prefs, arch = sys.argv[1:]
        def policy(name):
            return subprocess.check_output(['apt-cache', '-o', 'Dir::Etc::preferences=' + prefs, 'policy', name], text=True)
        try:
            print(*validate(sys.stdin.read(), arch, policy))
        except ValueError as exc:
            sys.exit('php86: ' + str(exc))
