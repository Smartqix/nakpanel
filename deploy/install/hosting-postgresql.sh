#!/usr/bin/env bash
# Create a dedicated cluster only. Existing state is never replaced, stopped or reset.
set -euo pipefail
umask 077
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
source "$dir/platform.sh"
nakpanel_load_platform
[[ $EUID == 0 && $# == 1 && $1 == --yes ]] || { echo 'Run as root with --yes to install the optional isolated hosting cluster.' >&2; exit 2; }
base=/var/lib/nakpanel-hostpg
conf=/etc/nakpanel-hostpg
sock=/run/nakpanel-hostpg
bin=/usr/lib/postgresql/18/bin
unit=/etc/systemd/system/nakpanel-hostpg.service
for cmd in postgres initdb psql pg_dump pg_restore;do [[ -x $bin/$cmd ]];done
for item in "$base" "$conf" "$sock" "$unit";do
 [[ ! -e $item && ! -L $item ]] || { echo "Refusing to replace existing $item" >&2; exit 1; }
done
if getent passwd nphostpg >/dev/null || getent group nphostpg >/dev/null;then echo 'Dedicated service account already exists.' >&2; exit 1;fi
listeners="$(ss -H -ltn 'sport = :5447')"
[[ -z $listeners ]] || { echo 'Hosting port is already in use.' >&2;exit 1; }
useradd --system --user-group --home-dir "$base" --no-create-home --shell /usr/sbin/nologin nphostpg
install -d -m 0750 -g nphostpg "$base" "$conf"
install -d -m 0700 -o nphostpg -g nphostpg "$base/data"
runuser -u nphostpg -- "$bin/initdb" -D "$base/data" --auth-local=peer --auth-host=scram-sha-256 -U nphostpg --encoding=UTF8 --locale=C.UTF-8
cat >"$conf/postgresql.conf" <<'CONFIG'
cluster_name = 'nakpanel-hosting'
data_directory = '/var/lib/nakpanel-hostpg/data'
hba_file = '/etc/nakpanel-hostpg/pg_hba.conf'
ident_file = '/etc/nakpanel-hostpg/pg_ident.conf'
listen_addresses = '127.0.0.1'
port = 5447
unix_socket_directories = '/run/nakpanel-hostpg'
unix_socket_permissions = 0700
password_encryption = 'scram-sha-256'
max_connections = 100
shared_buffers = 128MB
temp_file_limit = 262144
log_statement = 'none'
log_min_error_statement = 'panic'
CONFIG
cat >"$conf/pg_hba.conf" <<'HBA'
local all all peer map=nakpanel
host all nphostpg 127.0.0.1/32 reject
host all all 127.0.0.1/32 scram-sha-256
HBA
echo 'nakpanel root all' >"$conf/pg_ident.conf"
chgrp nphostpg "$conf"/*.conf
chmod 0640 "$conf"/*.conf
install -m0644 "$dir/../systemd/nakpanel-hostpg.service" "$unit"
systemctl daemon-reload
systemctl start nakpanel-hostpg.service
env -i PATH="$PATH" "$bin/psql" -X -w -v ON_ERROR_STOP=1 -h "$sock" -p 5447 -U nphostpg -d postgres -f "$dir/hosting-postgresql.sql"
systemctl enable nakpanel-hostpg.service
echo "Hosted PostgreSQL is ready. Verify it in Tools & Settings before granting plan access."
