#!/usr/bin/env bash
# Post-Phase 30 qualification. Run only on an owned signed-release guest.
set -euo pipefail
umask 077
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
source "$here/../../deploy/multipass/common.sh"
: "${NAKPANEL_RELEASE_BUNDLE:?signed release required}"
: "${NAKPANEL_PHP86_COOKIES:?provide a recent admin cookie jar for this guest}"
[[ "$NAKPANEL_QUALIFICATION_PROFILE" == ubuntu-26.04-sury ]]
assert_current_vm_identity
assert_qualification_installed_release
vm="$NAKPANEL_MULTIPASS_VM"
ip="$(vm_ip)"
base="https://$ip:7443"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
cp "$NAKPANEL_PHP86_COOKIES" "$work/cookies"
db(){ multipass_exec_short "$vm" -- sudo -u postgres psql -XAtqd nakpanel -v ON_ERROR_STOP=1 -c "$1"; }
cli(){ multipass_exec_short "$vm" -- sudo -u nakpanel env NAKPANEL_DATABASE_URL='postgres:///nakpanel?host=/var/run/postgresql&sslmode=disable' NAKPANEL_AGENT_SOCKET='/run/nakpanel/agent.sock' NAKPANEL_SECRET_KEY_FILE='/etc/nakpanel/secret-keys.json' panelctl --actor php86 "$@"; }
wait_for(){
    local value
    for _ in {1..90}; do
        value="$(db "$2")"
        if [[ "$value" == "$3" ]]; then echo "Verified $1"; return; fi
        if [[ "$value" == failed ]]; then break; fi
        sleep 2
    done
    echo "$1 failed, expected $3, observed $value" >&2
    exit 1
}
post(){
    local expected="$1" path="$2" code
    shift 2
    code="$(curl --noproxy '*' --max-time 60 -ksS -X POST -b "$work/cookies" -c "$work/cookies" \
        -H "X-Nakpanel-CSRF: $(csrf_token "$work/cookies")" "$@" "$base/$path" -w '%{http_code}' -o "$work/response")"
    [[ "$code" =~ ^($expected)$ ]] || { echo "$path returned HTTP $code" >&2; exit 1; }
}
inventory(){
    curl --noproxy '*' --max-time 40 -kfsS -b "$work/cookies" -c "$work/cookies" "$base/tools-settings/php" -o "$work/php"
    grep -q 'PHP Runtime Inventory' "$work/php"
}
inventory
classic="$(db "SELECT id FROM sites WHERE domain='phase30-classic.test' AND status='active'")"
managed="$(db "SELECT id FROM sites WHERE domain='phase30-managed.test' AND status='active'")"
plan="$(db "SELECT id FROM plans WHERE reseller_id IS NULL AND name='Phase30 Production PHP'")"
[[ "$classic" =~ ^[1-9][0-9]*$ && "$managed" =~ ^[1-9][0-9]*$ && "$plan" =~ ^[1-9][0-9]*$ ]]
sub="$(db "SELECT subscription_id FROM sites WHERE id=$classic")"
user="$(db "SELECT username FROM subscription_system_accounts WHERE subscription_id=$sub")"
other="$(db "SELECT username FROM subscription_system_accounts a JOIN subscriptions s ON s.id=a.subscription_id WHERE s.name='Phase30 Isolated'")"
[[ -n "$user" && -n "$other" && "$user" != "$other" ]]
IFS='|' read -r app repo commit <<<"$(db "SELECT a.id,a.repository_id,d.resolved_revision FROM php_applications a JOIN php_deployments d ON a.active_deployment_id=d.id WHERE a.site_id=$managed AND a.subscription_id=$sub AND a.framework_profile='plain'")"
[[ "$app" =~ ^[1-9][0-9]*$ && "$repo" =~ ^[1-9][0-9]*$ && "$commit" =~ ^[0-9a-f]{40}$ ]]
echo "Verifying PHP 8.6 enrollment on $vm ($NAKPANEL_MULTIPASS_ARCH)"
multipass exec "$vm" -- sudo timeout 1200 bash "$NAKPANEL_GUEST_RELEASE_DIR/deploy/install/php86-enable.sh" --yes
for _ in {1..36}; do
    inventory
    if grep -q 'Disable APCu for PHP 8.6' "$work/php"; then break; fi
    sleep 3
done
grep -q 'Disable APCu for PHP 8.6' "$work/php"
for minor in 8.3 8.4 8.5 8.6; do grep -q "PHP $minor" "$work/php"; done
revision="$(db "SELECT revision FROM plans WHERE id=$plan AND default_php_version='8.4'")"
[[ "$revision" =~ ^[1-9][0-9]*$ ]]
form=(-d "expected_revision=$revision" -d php_versions=8.3 -d php_versions=8.4 -d php_versions=8.5 -d php_versions=8.6 -d default_php_version=8.4 -d 'change_reason=Qualify optional PHP 8.6 hosting')
post 200 "plans/$plan/php-versions/preview" "${form[@]}"
post 200 "plans/$plan/php-versions" "${form[@]}"
wait_for 'explicit plan offer' "SELECT '8.6'=ANY(string_to_array(php_allowlist,',')) AND default_php_version='8.4' FROM subscription_entitlements WHERE subscription_id=$sub" t
post '303|202' "sites/$classic/hosting" -d desired_status=active -d desired_php_version=8.6 -d desired_https_redirect=true
wait_for 'WordPress runtime switch' "SELECT php_version||':'||settings_status FROM sites WHERE id=$classic" 8.6:in_sync
post '303|202|200' "sites/$managed/php-application" -d hosting_mode=managed -d php_version=8.6 -d "repository_id=$repo" -d repository_ref=main -d framework_profile=plain -d public_path=public -d health_path=/healthz -d release_retention=3 -d composer_install=true -d composer_allow_scripts=false -d composer_allow_plugins=false
wait_for 'managed PHP settings' "SELECT php_version||':'||convergence_status FROM php_applications WHERE id=$app" 8.6:in_sync
last="$(db "SELECT max(id) FROM php_deployments WHERE application_id=$app")"
# Phase 30 deliberately leaves an unhealthy commit on main. Redeploy only the
# known-good immutable revision and verify its actual systemd interpreter.
post '303|202|200' "sites/$managed/php-application/deployments" -d "revision=$commit"
wait_for 'managed deployment' "SELECT status FROM php_deployments WHERE application_id=$app AND id>$last ORDER BY id DESC LIMIT 1" healthy
probe(){
    multipass_exec_short "$vm" -- sudo bash -se -- "$classic" "$managed" "$user" "$other" "$1" <<'GUEST'
set -euo pipefail
root="/home/$3/domains/phase30-classic.test/public_html"
curl --max-time 15 --cacert /usr/local/share/ca-certificates/nakpanel-phase30-root.crt -fsS --resolve phase30-classic.test:443:127.0.0.1 https://phase30-classic.test/ | grep -F Phase30WordPress >/dev/null
curl --max-time 15 -fsS --resolve phase30-managed.test:80:127.0.0.1 http://phase30-managed.test/ | grep -Fx public=visible
test -f "$root/wp-config.php"
if runuser -u "$4" -- test -r "$root/wp-config.php"; then exit 1; fi
for id in "$1" "$2"; do
    unit="nakpanel-php-fpm@$id.service"
    pid="$(systemctl show -p MainPID --value "$unit")"
    test "$(readlink "/proc/$pid/exe")" = /usr/sbin/php-fpm8.6
    ps --ppid "$pid" -o user:64= | awk -v owner="$3" '$1==owner {ok=1} END {exit !ok}'
    test -S "/run/nakpanel-php/site-$id.sock"
    if runuser -u "$4" -- test -w "/run/nakpanel-php/site-$id.sock"; then exit 1; fi
done
runuser -u "$3" -- /usr/bin/php8.6 -r 'exit((int)extension_loaded("apcu") !== (int)$argv[1]);' "$5"
for version in 8.3 8.4 8.5; do
    /usr/bin/php"$version" -r 'exit(!extension_loaded("apcu"));'
done
GUEST
}
probe 1
post 400 tools-settings/services/action -d service_id=php-8.6 -d action=disable_redis
for action in disable_apcu enable_apcu; do
    post 202 tools-settings/services/action -d service_id=php-8.6 -d "action=$action"
    operation="$(python3 -c 'import json,sys;print(json.load(open(sys.argv[1]))["result"]["operation_id"])' "$work/response")"
    [[ "$operation" =~ ^op_[a-zA-Z0-9_-]+$ ]]
    wait_for "$action" "SELECT status FROM server_operations WHERE operation_id='$operation'" succeeded
    expected=0
    if [[ "$action" == enable_apcu ]]; then expected=1; fi
    probe "$expected"
done
backup="$(cli backup create phase30-classic.test | sed -nE 's/^Backup queued \(backup ([0-9]+)\)\.$/\1/p')"
[[ "$backup" =~ ^[1-9][0-9]*$ ]]
wait_for 'site backup' "SELECT status FROM backups WHERE id=$backup" active
multipass_exec_short "$vm" -- sudo -u "$user" bash -se <<'GUEST'
set -euo pipefail
cd "/home/$(id -un)/domains/phase30-classic.test/public_html"
grep -Fx before phase30-restore.txt
test "$(wp option get phase30_restore_canary)" = before
printf 'after\n' >phase30-restore.txt
wp option update phase30_restore_canary after >/dev/null
GUEST
cli restore "$backup" --yes >/dev/null
wait_for 'site restore' "SELECT status FROM restore_runs WHERE backup_id=$backup ORDER BY id DESC LIMIT 1" active
multipass_exec_short "$vm" -- sudo -u "$user" bash -se <<'GUEST'
set -euo pipefail
cd "/home/$(id -un)/domains/phase30-classic.test/public_html"
grep -Fx before phase30-restore.txt
test "$(wp option get phase30_restore_canary)" = before
GUEST
probe 1
assert_qualification_installed_release
echo "PHP 8.6 site, managed deployment, isolation, APCu and WordPress restore passed."
