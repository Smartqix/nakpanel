#!/usr/bin/env bash
# Run after a completed Surý installation, from the verified release.
set -euo pipefail
export PATH=/usr/sbin:/usr/bin:/sbin:/bin LC_ALL=C DEBIAN_FRONTEND=noninteractive
[[ $EUID == 0 && $# == 1 && "$1" == --yes ]] || { echo 'usage: sudo bash deploy/install/php86-enable.sh --yes' >&2; exit 2; }
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
source "$here/platform.sh"
nakpanel_require_platform sury
[[ -f /etc/nakpanel/platform.json && "$(nakpanel_platform_bootstrap_pending)" == false ]] || {
  echo 'php86: a completed Surý installation is required' >&2; exit 1;
}
exec 9>/run/lock/nakpanel-php86
flock -n 9 || exit 1
validate_runtime() {
  local minor="$1" sapi modules name
  "/usr/bin/php$minor" -r 'exit(PHP_MAJOR_VERSION.".".PHP_MINOR_VERSION !== $argv[1] || !preg_match("/^[0-9]+[.][0-9]+[.][0-9]+$/D", PHP_VERSION));' "$minor"
  "/usr/sbin/php-fpm$minor" -v | grep -E "^PHP ${minor/./[.]}[.][0-9]+ [(]fpm-fcgi[)]"
  "/usr/sbin/php-fpm$minor" -t
  for sapi in "/usr/bin/php$minor" "/usr/sbin/php-fpm$minor"; do
    modules="$("$sapi" -m)"
    for name in bcmath curl dom exif fileinfo gd imagick intl mbstring mysqli openssl redis SimpleXML soap xml zip 'Zend OPcache'; do
      grep -Fxiq "$name" <<<"$modules" || { echo "php86: $sapi missing $name" >&2; return 1; }
    done
  done
  systemctl is-active --quiet "php$minor-fpm"
}
for minor in "${NAKPANEL_HOSTING_PHP_VERSIONS[@]}"; do validate_runtime "$minor"; done
if [[ "${NAKPANEL_HOSTING_PHP_VERSIONS[*]}" == '8.3 8.4 8.5 8.6' ]]; then
  echo 'PHP 8.6 is already enrolled.'
  exit 0
fi
[[ ! -s /etc/apt/preferences ]] || { echo 'php86: custom main APT policy requires review' >&2; exit 1; }
source "$here/sury.sh"
sury_prepare_source ubuntu-26.04-sury
apt-get update --error-on=any
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
names="$(python3 "$here/php86_plan.py" packages)"
read -r -a packages <<<"$names"
printf 'Package: %s\nPin: release o=deb.sury.org,n=resolute\nPin-Priority: 501\n' "$names" >"$work/prefs"
args=(-o "Dir::Etc::preferences=$work/prefs" --no-remove --no-install-recommends install)
pins="$(apt-get -s "${args[@]}" "${packages[@]}" | python3 "$here/php86_plan.py" "$work/prefs" "$NAKPANEL_PLATFORM_ARCH")"
read -r -a pinned <<<"$pins"
apt-get -y "${args[@]}" "${pinned[@]}"
for minor in 8.3 8.4 8.5 8.6; do validate_runtime "$minor"; done
[[ "$(/usr/bin/php8.6 -r 'echo ini_get("extension_dir");')" == /usr/lib/php/20261112 ]]
# Keep security updates narrowly scoped to the exact package set.
install -o root -g root -m0644 "$work/prefs" /etc/apt/preferences.d/nakpanel-php86-resolute
nakpanel_require_platform sury
[[ "${NAKPANEL_HOSTING_PHP_VERSIONS[*]}" == '8.3 8.4 8.5' ]]
NAKPANEL_HOSTING_PHP_VERSIONS+=(8.6)
nakpanel_write_platform_state false
echo 'PHP 8.6 enrolled. Check Runtime Inventory before editing a hosting plan.'
