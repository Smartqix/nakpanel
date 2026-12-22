#!/usr/bin/env bash
# Operator-only opt-in on an already provisioned server.
set -euo pipefail
. "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)/platform.sh"
nakpanel_require_platform sury
[[ "$EUID" == 0 && -f /etc/nakpanel/platform.json && -x /usr/local/bin/nakpanel-agent ]] || {
  echo "Run as root on an installed Nakpanel host." >&2
  exit 1
}
export DEBIAN_FRONTEND=noninteractive
apt-get update -o APT::Update::Error-Mode=any
# Select only Ubuntu archive builds. Never use npm, pip or external bootstrap scripts.
specs=()
for package in nodejs python3; do
  policy="$(LC_ALL=C apt-cache policy "$package")"
  python3 "$(dirname "$0")/package_policy.py" resolute sury "$package" <<<"$policy"
  version="$(awk '/^[[:space:]]*Candidate:/ {print $2;exit}' <<<"$policy")"
  [[ -n "$version" ]] || { echo "No Resolute candidate for $package." >&2; exit 1; }
  specs+=("$package=$version")
done
apt-get -o DPkg::Lock::Timeout=300 install --no-install-recommends --no-remove -y "${specs[@]}"
/usr/bin/node --version
/usr/bin/python3 -I -B --version
install -o root -g root -m 0600 /dev/null /etc/nakpanel/native-apps.enabled
echo "Administrators can now deploy from Websites > Applications."
