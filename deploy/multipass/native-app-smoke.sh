#!/usr/bin/env bash
# Run inside a disposable guest against a fresh, active HTTP test website.
set -euo pipefail
: "${PANEL_URL:?HTTPS panel URL}" "${COOKIE_JAR:?Admin curl cookie jar}" "${SITE_ID:?Classic test site ID}" "${SITE_DOMAIN:?HTTP test domain}"
[[ "$PANEL_URL" == https://* && "$SITE_ID" =~ ^[1-9][0-9]*$ && "$SITE_DOMAIN" =~ ^[a-z0-9.-]+\.test$ ]]
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd -P)"
fixtures="${NATIVE_FIXTURES:-$root/internal/nativeapp/testdata}"
page="$PANEL_URL/sites/$SITE_ID"
curl_panel=(curl -sS -b "$COOKIE_JAR" -c "$COOKIE_JAR")
if [[ -n "${PANEL_CA:-}" ]]; then curl_panel+=(--cacert "$PANEL_CA"); fi
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
read_state(){
  "${curl_panel[@]}" -f "$page/applications" >"$tmp/page"
  csrf="$(sed -n 's/.*name="nakpanel-csrf" content="\([^"]*\)".*/\1/p' "$tmp/page")"
  revision="$(python3 - "$tmp/page" <<'PY'
import re,sys
s=open(sys.argv[1]).read().partition('id="native-app"')[2].partition('</section>')[0]
revision=re.search(r'name="revision" value="([0-9]+)"',s)
if not revision:
    raise SystemExit("Native deployment unavailable. Check server opt-in, classic hosting, admin access and plan CPU, memory and process limits.")
print(revision[1])
PY
)"
  [[ -n "$csrf" && "$revision" =~ ^[0-9]+$ ]]
}
change(){
  local action="$1" expect="$2" http
  shift 2
  http="$("${curl_panel[@]}" -o "$tmp/out" -w '%{http_code}' "$page/native-app" --data-urlencode "csrf_token=$csrf" -d "revision=$revision&action=$action" "$@")"
  [[ "$http" == "$expect" ]] || { echo "$action returned HTTP $http, expected $expect" >&2; exit 1; }
  read_state
  echo "$action HTTP $http"
}
probe(){
  local want="$1" status
  for _ in {1..20}; do
    status="$(curl -sS --max-time 3 -H "Host: $SITE_DOMAIN" -o "$tmp/body" -w '%{http_code}' http://127.0.0.1/healthz)"
    if [[ "$want" == stopped && "$status" == 503 ]]; then return 0; fi
    if [[ "$status" == 200 ]] && printf 'ok %s\n' "$want" | cmp -s - "$tmp/body"; then return 0; fi
    sleep 0.2
  done
  echo "Unexpected public health response." >&2
  exit 1
}
read_state
[[ "$revision" == 0 ]] || { echo 'Use a fresh website.' >&2; exit 1; }
change deploy 303 -d runtime=node --data-urlencode "source@$fixtures/app.mjs"
first="$revision"
probe "$first"
change deploy 303 -d runtime=python --data-urlencode "source@$fixtures/app.py"
second="$revision"
probe "$second"
change deploy 409 -d runtime=python --data-urlencode 'source=raise SystemExit(1)'
probe "$second"
change rollback 303
probe "$first"
change stop 303
probe stopped
change start 303
probe "$first"
change remove 303
[[ "$revision" == 0 ]]
echo 'Native application smoke passed.'
