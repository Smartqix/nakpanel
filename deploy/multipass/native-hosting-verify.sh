#!/usr/bin/env bash
set -euo pipefail
trap 'status=$?; echo "native-hosting verifier failed at line ${LINENO}: ${BASH_COMMAND}" >&2; exit "${status}"' ERR

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
source "${SCRIPT_DIR}/common.sh"
ROOT_DIR="$(cd "${SCRIPT_DIR}/../.." && pwd -P)"
VM_NAME="${NAKPANEL_MULTIPASS_VM}"
IMAGE="${NAKPANEL_MULTIPASS_IMAGE}"

fail(){ echo "native-hosting: $*" >&2; exit 1; }
db(){ multipass_exec_short "${VM_NAME}" -- sudo -u postgres psql -Atqd nakpanel -c "$1" | tr -d '\r'; }
wait_for(){
  local query="$1" expected="$2" value=""
  for _ in $(seq 1 120); do
    value="$(db "${query}")"
    [[ "${value}" == "${expected}" ]] && return 0
    sleep 2
  done
  fail "got ${value}, want ${expected}: ${query}"
}

if [[ "${NAKPANEL_SKIP_PRIOR_PHASES:-0}" != "1" ]]; then
  "${SCRIPT_DIR}/phase27-verify.sh"
fi
assert_qualification_bundle_staged

assert_current_vm_identity
multipass_exec_short "${VM_NAME}" -- sudo bash -ec '
for runtime in podman docker skopeo slirp4netns containerd runc crun buildah; do
  if command -v "$runtime" >/dev/null; then echo "Unexpected runtime $runtime" >&2; exit 1; fi
done
test ! -e /var/lib/nakpanel/containers
test ! -e /etc/nginx/nakpanel/applications
test -x /usr/bin/valkey-server
test -x /usr/bin/valkey-cli
test "$(systemctl is-enabled valkey-server.service || true)" = masked
nginx -t
'
[[ "$(db "SELECT count(*) FROM information_schema.tables WHERE table_schema='public' AND table_name IN ('application_instances','application_volumes','application_presets','application_generations')")" == 0 ]] || fail "retired application schema present"

VM_IP="$(vm_ip)"
BASE_URL="https://${VM_IP}:7443"
tmpdir="$(mktemp -d)"
trap 'status=$?; rm -rf "${tmpdir}"; exit "${status}"' EXIT
for _ in $(seq 1 60); do curl -skf "${BASE_URL}/healthz" >/dev/null && break; sleep 2; done
curl -skf "${BASE_URL}/healthz" >/dev/null
curl -sk --fail -c "${tmpdir}/admin.cookies" -L \
  -d 'email=admin@nakpanel.test' -d 'password=NakpanelAdmin!2026' "${BASE_URL}/login" >/dev/null
csrf="$(csrf_token "${tmpdir}/admin.cookies")"

site_id="$(db "SELECT site.id
FROM sites site
JOIN subscriptions subscription ON subscription.id=site.subscription_id AND subscription.status='active'
JOIN customers customer ON customer.id=subscription.customer_id AND customer.status='active'
WHERE site.desired_status='active'
ORDER BY site.id LIMIT 1")"
subscription_id="$(db "SELECT subscription_id FROM sites WHERE id=${site_id}")"
domain="$(db "SELECT domain FROM sites WHERE id=${site_id}")"
php_version="$(db "SELECT desired_php_version FROM sites WHERE id=${site_id}")"
username="$(db "SELECT username FROM subscription_system_accounts WHERE subscription_id=${subscription_id}")"
[[ "${site_id}" =~ ^[0-9]+$ && "${subscription_id}" =~ ^[0-9]+$ ]] || fail "site fixture is unavailable"

for route in /containers /tools-settings/containers "/sites/${site_id}/containers"; do
  code="$(curl -sk -b "${tmpdir}/admin.cookies" -o /dev/null -w '%{http_code}' "${BASE_URL}${route}")"
  [[ "${code}" == 404 ]] || fail "retired route ${route} returned ${code}"
done

docroot="$(db "SELECT document_root FROM sites WHERE id=${site_id}")"
[[ "$docroot" == "/home/$username/domains/$domain/public_html" ]] || fail "unexpected fixture root"
marker="native-$(openssl rand -hex 12)"
multipass_exec_short "$VM_NAME" -- sudo -u "$username" bash -ec '
set -o noclobber
cd "$1"
printf "%s" "$2" >"$2.html"
echo "<?php echo PHP_MAJOR_VERSION, chr(46), PHP_MINOR_VERSION;" >"$2.php"
' _ "$docroot" "$marker"
native_get() {
  curl --noproxy '*' --resolve "$domain:443:$VM_IP" -ksS --max-time 10 "https://$domain/$marker.$1" "${@:2}"
}
assert_native_site() {
  [[ "$(native_get html -f)" == "$marker" ]] || fail "static HTML unavailable"
  [[ "$(native_get php -f)" == "$php_version" ]] || fail "PHP-FPM version mismatch"
}
assert_native_site
for state in suspended active; do
  curl -skf -b "${tmpdir}/admin.cookies" -H "X-Nakpanel-CSRF: ${csrf}" \
    -d "desired_status=$state" -d "desired_php_version=${php_version}" \
    "${BASE_URL}/sites/${site_id}/hosting" -o /dev/null
  wait_for "SELECT status||':'||settings_status FROM sites WHERE id=${site_id}" "$state:in_sync"
  if [[ "$state" == suspended ]]; then
    [[ "$(native_get html -o /dev/null -w '%{http_code}')" == 503 ]] || fail "suspended site served content"
  else
    assert_native_site
  fi
done
multipass_exec_short "$VM_NAME" -- sudo -u "$username" rm -- "$docroot/$marker.html" "$docroot/$marker.php"
curl -skf -b "${tmpdir}/admin.cookies" "${BASE_URL}/sites/${site_id}/applications" -o "${tmpdir}/applications.html"
for marker in 'PHP Application' 'Classic Hosting' 'Managed Deployment'; do
  grep -Fq "$marker" "${tmpdir}/applications.html" || fail "missing PHP tool $marker"
done
if grep -Eq 'Deploy container|/containers|value="(node|python|oci)"' "${tmpdir}/applications.html"; then
  fail "unsupported runtime offered"
fi
echo "Native hosting verification passed on $VM_NAME"
