#!/usr/bin/env bash
# A new, owned Multipass guest only. Exercise enrollment against a local baseline.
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
COPYFILE_DISABLE=1 tar -C "$root" -cf "$work/source.tar" deploy/install/{php86-enable.sh,php86_plan.py,platform_state.py,platform.sh,package_policy.py,sury.sh,sury_verify.py,sury-php-archive-keyring.gpg}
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
# Seed only the trusted platform record. Signed panel tests run separately.
nakpanel_write_platform_state false
bash "$src/php86-enable.sh" --yes
bash "$src/php86-enable.sh" --yes
nakpanel_require_platform sury
[[ "${NAKPANEL_HOSTING_PHP_VERSIONS[*]}" == '8.3 8.4 8.5 8.6' ]]
nakpanel_preflight_packages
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
