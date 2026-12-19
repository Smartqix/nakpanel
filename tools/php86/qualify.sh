#!/usr/bin/env bash
# A new, owned Multipass guest only. Does not enable a new hosting profile.
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
root="$(cd "$here/../.." && pwd -P)"
export NAKPANEL_RUN_TOKEN="php86-$(date -u +%Y%m%d%H%M%S)-$(openssl rand -hex 4)"
export NAKPANEL_MULTIPASS_IMAGE=26.04 NAKPANEL_QUALIFICATION_PHP_PROVIDER=sury
unset NAKPANEL_MULTIPASS_DR_VM NAKPANEL_MULTIPASS_ARCH
export NAKPANEL_MULTIPASS_VM="nakpanel-php86-${NAKPANEL_RUN_TOKEN##*-}"
source "$root/deploy/multipass/common.sh"
init_qualification_run
vm="$NAKPANEL_MULTIPASS_VM"
token="$NAKPANEL_RUN_TOKEN"
work="$(mktemp -d)"
cleanup() {
    local status=$?
    trap - EXIT
    rm -rf "$work"
    if [[ -f "$NAKPANEL_OWNERSHIP_DIR/$token/$vm" ]]; then
        destroy_owned_vm "$vm" "$token" || status=1
    fi
    exit "$status"
}
trap cleanup EXIT
ensure_vm 2 4G 16G
assert_current_vm_identity
COPYFILE_DISABLE=1 tar -C "$root" -cf "$work/source.tar" deploy/install/{platform.sh,package_policy.py,sury.sh,sury_verify.py,sury-php-archive-keyring.gpg}
read -r sha size <<<"$(qualification_archive_identity "$work/source.tar")"
archive="/tmp/$token.tar"
multipass transfer "$work/source.tar" "$vm:$archive"
multipass_exec_short "$vm" -- sudo python3 - source --token "$token" --archive "$archive" --archive-sha "$sha" --archive-size "$size" <"$root/deploy/multipass/qualification_artifacts.py"
multipass exec "$vm" -- sudo timeout 1200 bash -se -- "$token" <<'GUEST'
set -euo pipefail
test "$(cat /etc/nakpanel-qualification-owner)" = "$1"
test ! -e /etc/nakpanel
src="/var/lib/nakpanel-qualification/$1/source/deploy/install"
source "$src/platform.sh"
nakpanel_load_platform
export DEBIAN_FRONTEND=noninteractive LC_ALL=C
apt-get update -qq
apt-get install -y --no-install-recommends ca-certificates curl gnupg python3 libfcgi-bin
bash "$src/sury.sh" prepare ubuntu-26.04-sury
apt-get update -qq
mapfile -t baseline < <(nakpanel_php_packages)
MODE=fresh have_binaries=0 nakpanel_resolve_packages "${baseline[@]}"
apt-get --no-remove --no-install-recommends install -y "${baseline[@]}"
# Use an ephemeral preference only for named packages in this disposable guest.
prefs="$(mktemp)"
trap 'rm -f "$prefs" "$prefs.plan"' EXIT
mapfile -t candidates < <(printf '%s\n' "${baseline[@]}" | sed -n 's/^php8\.5-\(.*\)/php8.6-\1/p' | grep -v -- '-sqlite3$')
candidates+=(php8.6-igbinary)
printf 'Package: %s\nPin: release o=deb.sury.org,n=resolute\nPin-Priority: 501\n' "${candidates[*]}" > "$prefs"
args=(-o "Dir::Etc::preferences=$prefs" --no-remove --no-install-recommends install "${candidates[@]}")
apt-get -s "${args[@]}" > "$prefs.plan"
python3 - "$prefs" "${candidates[@]}" <<'PY'
import re, subprocess, sys
prefs = sys.argv[1]
wanted = set(sys.argv[2:])
for row in open(prefs + ".plan"):
    if row.startswith(('Remv ', 'Purg ')):
        raise SystemExit('Unexpected removal: '+row)
    if not row.startswith('Inst '):
        continue
    change = re.fullmatch(r'Inst (php8\.6-[a-z0-9]+) \((\S+) resolute \[(arm64|amd64)\]\)', row.strip())
    if not change or change[1] not in wanted:
        raise SystemExit('Unexpected package change: '+row)
    name, version, arch = change.groups()
    policy = subprocess.check_output(['apt-cache', '-o', 'Dir::Etc::preferences='+prefs, 'policy', name], text=True)
    if (f'  Candidate: {version}\n' not in policy
        or not re.search(r'^ +'+re.escape(version)+r' 501\n +-?\d+ https://packages\.sury\.org/php/? resolute/main '+arch+r' Packages\s*\Z', policy, re.M)):
        raise SystemExit('Unexpected repository: '+policy)
    wanted.remove(name)
if wanted:
    raise SystemExit('Unresolved packages: '+str(sorted(wanted)))
PY
apt-get -y "${args[@]}"
for minor in 8.3 8.4 8.5 8.6; do
    php-fpm"$minor" -t
    php"$minor" -r 'echo PHP_VERSION, PHP_EOL; if (PHP_MAJOR_VERSION.".".PHP_MINOR_VERSION !== $argv[1]) exit(1);' "$minor"
    systemctl is-active "php$minor-fpm"
done
GUEST
multipass exec "$vm" -- sudo timeout 120 bash -se -- "$token" <"$here/probe.sh"
before="$(multipass exec "$vm" -- cat /proc/sys/kernel/random/boot_id)"
multipass stop "$vm"
multipass start --timeout 240 "$vm"
assert_current_vm_identity
after="$(multipass exec "$vm" -- cat /proc/sys/kernel/random/boot_id)"
[[ -n "$before" && -n "$after" && "$before" != "$after" ]]
multipass exec "$vm" -- sudo timeout 120 bash -se -- "$token" <"$here/probe.sh"
echo 'Candidate passed CLI and FPM checks on this architecture only.'
