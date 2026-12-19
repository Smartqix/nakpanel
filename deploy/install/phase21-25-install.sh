#!/usr/bin/env bash
set -euo pipefail

if [[ "${EUID}" -ne 0 ]]; then
  echo "phase21-25-install.sh must be run as root" >&2
  exit 1
fi

export DEBIAN_FRONTEND=noninteractive
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
source "${SCRIPT_DIR}/platform.sh"
nakpanel_require_platform

# Never take over a pre-existing operator cache or allow the package to
# launch a second, TCP-enabled instance during post-installation.
if systemctl is-active --quiet valkey-server.service; then
  echo "Existing valkey-server.service is running. Resolve this service conflict before installation." >&2
  exit 1
fi
systemctl mask valkey-server.service
apt-get update
apt-get install -y \
  acl \
  git \
  mariadb-client \
  netcat-openbsd \
  openssh-server \
  "php${NAKPANEL_INTERNAL_PHP_VERSION}-cli" \
  proftpd-core \
  proftpd-mod-crypto \
  valkey-server \
  valkey-tools \
  jq
[[ "$(systemctl is-enabled valkey-server.service 2>/dev/null || true)" == masked ]]
/usr/bin/valkey-server --version

install -d -o root -g root -m 0755 /etc/nakpanel
install -d -o root -g root -m 0700 /etc/nakpanel/proftpd
install -d -o root -g root -m 0700 /etc/nakpanel/ssh/authorized_keys
install -d -o root -g root -m 0700 /etc/nakpanel/valkey
# Name the shared parent explicitly: uutils install leaves implicit ancestors
# at the caller's umask, which otherwise blocks nginx workers under 077.
install -d -o root -g root -m 0755 /etc/nginx/nakpanel
install -d -o root -g www-data -m 0710 /etc/nginx/nakpanel/protected
# Match the Git provisioner. Tenants need traversal but cannot list this
# directory. Per-site directories stay private to their subscription.
install -d -o root -g root -m 0711 /var/lib/nakpanel/git
install -d -o root -g root -m 0700 /var/lib/nakpanel/staging
install -d -o root -g root -m 0755 /var/log/nakpanel
install -d -o root -g root -m 0755 /var/log/nakpanel/tasks
install -d -o root -g root -m 0755 /var/log/php-fpm
install -d -o root -g root -m 0755 /var/log/proftpd
install -d -o root -g root -m 0755 /var/cache/nginx
install -d -o www-data -g www-data -m 0750 /var/cache/nginx/nakpanel

# Check the actual worker's permissions without creating or reading data.
runuser -u www-data -- test -x /etc/nginx/nakpanel/protected
runuser -u www-data -- test -x /var/cache/nginx/nakpanel
runuser -u www-data -- test -w /var/cache/nginx/nakpanel

if [[ ! -f /etc/nakpanel/mysql-agent.cnf ]]; then
  cat >/etc/nakpanel/mysql-agent.cnf <<'EOF'
[client]
user=root
protocol=socket
EOF
fi
chown root:root /etc/nakpanel/mysql-agent.cnf
chmod 0600 /etc/nakpanel/mysql-agent.cnf

# Nakpanel owns a separate, generated ProFTPD unit. The distro service must
# never race it for port 21 or load an unrelated configuration.
systemctl disable --now proftpd.service 2>/dev/null || true

# Ubuntu confines both proftpd -t and the running FTPS service. Retain
# operator additions and allow only the managed config and FTPS key paths.
if [[ -f /etc/apparmor.d/proftpd ]]; then
  install -d -m 0755 /etc/apparmor.d/local
  local_profile=/etc/apparmor.d/local/proftpd
  if ! grep -Fqx '# Nakpanel managed FTPS v1' "$local_profile" 2>/dev/null; then
    cat >>"$local_profile" <<'PROFILE'

# Nakpanel managed FTPS v1
# ProFTPD enters the 2750 document root before switching to the tenant UID.
capability dac_read_search,
owner /etc/nakpanel/proftpd/{proftpd.conf,AuthUserFile} r,
owner /etc/nakpanel/service-tls/*/{fullchain,privkey}.pem r,
/att/proftpd/run/systemd/journal/dev-log w,
PROFILE
  fi
  if systemctl is-active --quiet apparmor.service; then
    apparmor_parser -r /etc/apparmor.d/proftpd
  fi
fi

agent_env=/etc/nakpanel/agent.env
touch "${agent_env}"
chmod 0600 "${agent_env}"
chown root:root "${agent_env}"
set_agent_env() {
  local key="$1" value="$2"
  sed -i "/^${key}=/d" "${agent_env}"
  printf '%s=%s\n' "${key}" "${value}" >>"${agent_env}"
}
set_agent_env NAKPANEL_FTPS_TLS_CERT "${NAKPANEL_FTPS_TLS_CERT:-/var/lib/nakpanel/tls/panel.crt}"
set_agent_env NAKPANEL_FTPS_TLS_KEY "${NAKPANEL_FTPS_TLS_KEY:-/var/lib/nakpanel/tls/panel.key}"
set_agent_env NAKPANEL_INTERNAL_PHP_VERSION "${NAKPANEL_INTERNAL_PHP_VERSION}"
if [[ -n "${NAKPANEL_FTPS_PUBLIC_ADDRESS:-}" ]]; then
  set_agent_env NAKPANEL_FTPS_PUBLIC_ADDRESS "${NAKPANEL_FTPS_PUBLIC_ADDRESS}"
fi

if command -v ufw >/dev/null 2>&1; then
  ufw allow 21/tcp
  ufw allow 49152:49252/tcp
fi

install -m 0644 deploy/systemd/nakpanel-agent.service /etc/systemd/system/nakpanel-agent.service
systemctl daemon-reload
systemctl enable --now ssh.service
systemctl restart nakpanel-agent.service

echo "Phase 21-25 hosting toolkit packages and agent configuration are installed."
