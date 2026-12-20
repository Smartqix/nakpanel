#!/usr/bin/env python3
"""Preserve one confirmed ClamAV detection outside a suspended website."""
import argparse
import hashlib
import json
import os
import pwd
import re
import secrets
import stat
import subprocess
import sys

DIR = os.O_DIRECTORY | os.O_NOFOLLOW | os.O_RDONLY


def check_file(fd, uid, wanted):
    meta = os.fstat(fd)
    if not stat.S_ISREG(meta.st_mode) or meta.st_uid != uid or meta.st_nlink != 1 or not 0 < meta.st_size <= 64 * 1024 * 1024:
        raise ValueError('Select a single regular tenant file up to 64 MiB.')
    os.lseek(fd, 0, 0)
    with os.fdopen(os.dup(fd), 'rb') as stream:
        digest = hashlib.file_digest(stream, 'sha256')
    if digest.hexdigest() != wanted:
        raise ValueError('The file differs from the reviewed digest.')
    os.lseek(fd, 0, 0)
    return meta


def validate_path(path):
    parts = path.split('/')
    if any(p in ('', '.', '..') or not p.isprintable() for p in parts) or len(parts) > 32:
        raise ValueError('Use a relative file path below public_html.')
    return parts


def suspend_check(domain, account):
    # The domain and account are checked against the panel's own records.
    if not re.fullmatch(r'nps[1-9][0-9]{0,17}', account) or not re.fullmatch(r'[a-z0-9][a-z0-9.-]{1,251}[a-z0-9]', domain) or '..' in domain:
        raise ValueError('Invalid website or account.')
    sql = """SELECT count(*) FROM sites s JOIN subscription_system_accounts a USING(subscription_id)
        WHERE s.status='suspended' AND s.desired_status='suspended'
        AND s.web_mode IN ('','static','spa')
        AND NOT EXISTS (SELECT 1 FROM php_applications p WHERE p.site_id=s.id AND (p.hosting_mode='managed' OR p.native_reserved))
        AND s.domain='%s' AND a.username='%s'""" % (domain, account)
    result = subprocess.run(['/usr/sbin/runuser', '-u', 'nakpanel', '--', '/usr/bin/psql', '-XAtqw',
                             '-h', '/var/run/postgresql', '-d', 'nakpanel', '-c', sql],
                            capture_output=True, timeout=8, check=True)
    if result.stdout.strip() != b'1':
        raise ValueError('Check the account and suspend the classic website first.')


def quarantine(args):
    if os.geteuid() != 0 or os.uname().sysname != 'Linux':
        raise ValueError('Run on the Ubuntu 26.04 server as root.')
    import platform
    release = platform.freedesktop_os_release()
    if (release['ID'], release['VERSION_ID']) != ('ubuntu', '26.04'):
        raise ValueError('Requires Ubuntu 26.04.')
    os.environ.clear()
    os.environ['PATH'] = '/usr/sbin:/usr/bin:/sbin:/bin'
    os.chdir('/')
    os.umask(0o077)
    parts = validate_path(args.file)
    suspend_check(args.domain, args.account)
    user = pwd.getpwnam(args.account)
    if not user.pw_uid or not user.pw_gid:
        raise ValueError('Invalid website principal.')
    # Refuse tenant-writable parents above public_html. Pin every path
    # component and the file itself. Never chase a symlink as root.
    base = os.open('/home', DIR)
    for part in (args.account, 'domains', args.domain):
        base = os.open(part, DIR, dir_fd=base)
        meta = os.fstat(base)
        if meta.st_uid or meta.st_mode & 0o022:
            raise ValueError('Untrusted domain directory.')
    parent = os.open('public_html', DIR, dir_fd=base)
    for part in parts[:-1]:
        parent = os.open(part, DIR, dir_fd=parent)
    name = parts[-1]
    fd = os.open(name, os.O_NOFOLLOW | os.O_RDONLY | os.O_NONBLOCK, dir_fd=parent)
    before = check_file(fd, user.pw_uid, args.sha256)
    run = subprocess.run(['/usr/bin/clamscan', '--no-summary', '--fail-if-cvd-older-than=7', '-'],
                         stdin=fd, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, timeout=180,
                         user=user.pw_uid, group=user.pw_gid, extra_groups=[])
    if run.returncode != 1 or not run.stdout.strip().endswith(b' FOUND'):
        raise ValueError('No confirmed detection. Check signatures and review the file manually.')
    suspend_check(args.domain, args.account)
    check_file(fd, user.pw_uid, args.sha256)
    if not os.path.samestat(before, os.stat(name, dir_fd=parent, follow_symlinks=False)):
        raise ValueError('File changed during the scan.')
    case = '.quarantine-' + secrets.token_hex(12)
    os.mkdir(case, 0o700, dir_fd=base)
    dest = os.open(case, DIR, dir_fd=base)
    with os.fdopen(os.open('record.json', os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600, dir_fd=dest), 'w') as log:
        json.dump(vars(args), log)
    print('Evidence directory:', case, flush=True)
    os.rename(name, 'evidence', src_dir_fd=parent, dst_dir_fd=dest)
    if not os.path.samestat(before, os.stat('evidence', dir_fd=dest, follow_symlinks=False)):
        raise ValueError('Source changed. Inspect the preserved evidence and keep the site suspended.')
    check_file(fd, user.pw_uid, args.sha256)
    print('Preserved the detected file. Keep the website suspended until reviewed and repaired.')


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    for field in ('domain', 'account', 'file', 'sha256'):
        parser.add_argument('--' + field, required=True)
    try:
        quarantine(parser.parse_args())
    except (ValueError, OSError, KeyError, subprocess.SubprocessError) as error:
        sys.exit(str(error) if isinstance(error, ValueError) else 'Operation incomplete. Check site state, evidence and scanner availability.')
