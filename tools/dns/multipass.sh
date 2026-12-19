#!/usr/bin/env bash
# Compare one explicitly named .test primary zone to the owned qualification
# guest's existing BIND service. No creation, refresh, service or zone changes.
set -euo pipefail
umask 077
if [[ $# != 1 || ! $1 =~ ^[a-z0-9][a-z0-9.-]{0,247}\.test$ ]]; then
  echo 'Usage: bash tools/dns/multipass.sh example.test' >&2
  exit 2
fi
zone=$1
cd "$(dirname "$0")/../.."
: "${NAKPANEL_MULTIPASS_VM:?source the qualification cell run.env first}"
: "${NAKPANEL_RUN_TOKEN:?source the qualification cell run.env first}"
source deploy/multipass/common.sh
assert_current_vm_identity
ip=$(vm_ip)
python3 - "$ip" <<'PY'
import ipaddress,sys
a=ipaddress.ip_address(sys.argv[1])
if not any(a in ipaddress.ip_network(n) for n in ("10.0.0.0/8","172.16.0.0/12","192.168.0.0/16")):
    raise SystemExit("Expected a private Multipass IPv4 address")
PY
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
multipass exec "$NAKPANEL_MULTIPASS_VM" --working-directory / -- sudo -u postgres \
  psql -XAtqd nakpanel -v ON_ERROR_STOP=1 -v zone="$zone" >"$tmp/expected.json" <<'SQL'
BEGIN READ ONLY;
WITH wanted AS (
  SELECT id,domain,serial FROM dns_zones
  WHERE domain=:'zone' AND mode='primary' AND status='active'
), sets AS (
  SELECT r.host,r.record_type,
         json_agg(CASE WHEN r.record_type='MX'
           THEN r.priority::text || ' ' || r.value ELSE r.value END ORDER BY r.value) AS vals
  FROM dns_records r JOIN wanted w ON w.id=r.zone_id
  WHERE (r.host='@' AND r.record_type IN ('NS','A','AAAA','MX','TXT'))
     OR (r.host IN ('mail','www') AND r.record_type IN ('A','AAAA','CNAME'))
     OR (r.host='_dmarc' AND r.record_type='TXT')
  GROUP BY r.host,r.record_type
)
SELECT json_build_object('zone',domain,'serial',serial,'records',
 (SELECT json_agg(json_build_object('name',host,'type',record_type,'values',vals)
  ORDER BY host,record_type) FROM sets)) FROM wanted;
COMMIT;
SQL
if [[ ! -s "$tmp/expected.json" ]]; then
  echo 'No active primary zone was found for the supplied .test domain.' >&2
  exit 2
fi
go build -o "$tmp/dns" ./tools/dns
"$tmp/dns" --server "$ip" --expect "$tmp/expected.json" --json
