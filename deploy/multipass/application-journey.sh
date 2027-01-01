#!/usr/bin/env bash
# Runs on the owned source guest after recovery checks. Never targets a live host.
set -Eeuo pipefail
trap 'echo "Application verification failed at line $LINENO" >&2' ERR
umask 077
here=$(cd "$(dirname "$0")" && pwd)
source "$here/common.sh"
assert_current_vm_identity
assert_qualification_installed_release
: "${NAKPANEL_GUEST_RELEASE_DIR:?signed release required}"
: "${NAKPANEL_APPLICATION_COOKIES:?authenticated disposable admin session required}"
vm=$NAKPANEL_MULTIPASS_VM
ip=$(vm_ip)
[[ "$ip" =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ ]]
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cp "$NAKPANEL_APPLICATION_COOKIES" "$tmp/c"
pin=$(multipass exec "$vm" -- sudo openssl x509 -pubkey -noout -in /var/lib/nakpanel/tls/panel.crt |
  openssl pkey -pubin -outform der | openssl dgst -sha256 -binary | openssl base64)
[[ "$pin" =~ ^[A-Za-z0-9+/]{43}=$ ]]
url=https://$ip:7443
db(){ multipass_exec_short "$vm" -- sudo -u postgres psql -XAtq -v ON_ERROR_STOP=1 -d nakpanel -c "$1" </dev/null | tr -d '\r'; }
post(){
  local want=$1 path=$2 code
  shift 2
  code=$(curl -ksS --max-time 120 --pinnedpubkey "sha256//$pin" -b "$tmp/c" -c "$tmp/c" \
    -H "X-Nakpanel-CSRF: $(csrf_token "$tmp/c")" -H 'X-Nakpanel-SPA: true' \
    -o "$tmp/result" -w '%{http_code}' "$url/$path" "$@")
  echo "$path HTTP $code"
  [[ "$code" =~ ^($want)$ ]]
}
wait_for(){
  local query=$1 want=$2 value
  local deadline=$((SECONDS + ${3:-900}))
  while (( SECONDS < deadline )); do
    value=$(db "$query")
    [[ "$value" == "$want" ]] && return 0
    [[ "$value" != *failed* && "$value" != discarded && "$value" != cancelled ]] || break
    sleep 3
  done
  echo "Expected $want, observed $value" >&2
  return 1
}
multipass exec "$vm" -- sudo bash -ec '
  grep -Fxq "$1" /etc/nakpanel-qualification-owner
  grep -Fxq VERSION_ID=\"26.04\" /etc/os-release
  if [[ ! -f /etc/nakpanel/native-apps.enabled ]]; then bash "$2/deploy/install/enable-native-apps.sh"; fi
' _ "$NAKPANEL_RUN_TOKEN" "$NAKPANEL_GUEST_RELEASE_DIR"
api(){ post '200|202|303' "$@"; }
git_action(){
  local action=$1 rev
  shift
  rev=$(db "SELECT operation_revision FROM git_repositories WHERE site_id=$sid")
  [[ "$rev" =~ ^[0-9]+$ ]]
  api "sites/$sid/git/$action" -d "expected_revision=$rev" -d "idempotency_key=verify-$action-$run" "$@"
  wait_for "SELECT convergence_status FROM git_repositories WHERE site_id=$sid" in_sync
}
publish_git(){
  api "sites/$sid/git" -d mode=remote -d remote_url=https://github.com/octocat/Hello-World.git \
    -d branch=master -d deploy_target=. -d deployment_mode=manual -d expected_revision=0
  wait_for "SELECT convergence_status FROM git_repositories WHERE site_id=$sid" in_sync
  git_action fetch
  local commit
  commit=$(db "SELECT fetched_revision FROM git_repositories WHERE site_id=$sid")
  [[ "$commit" =~ ^[0-9a-f]{40}$ ]]
  git_action preview -d "revision=$commit"
  git_action deploy -d "revision=$commit" -d confirm=yes
  [[ $(db "SELECT deployed_revision FROM git_repositories WHERE site_id=$sid") == "$commit" ]]
  curl -fsS --max-time 30 --resolve "$host:80:$ip" "http://$host/README" >"$tmp/published"
  grep -Fiq 'Hello World' "$tmp/published"
}
publish_laravel(){
  # As in phase30, seed only an isolated hosted repository record. New hosted
  # repositories are intentionally unavailable through the public API.
  local rev repo commit app aid
  db "INSERT INTO git_repositories(site_id,mode,branch,deploy_target,automatic) SELECT id,'hosted','main','.',false FROM sites WHERE id=$sid AND subscription_id=$sub AND domain='$host'"
  rev=$(db "SELECT operation_revision FROM git_repositories WHERE site_id=$sid")
  [[ "$rev" =~ ^[0-9]+$ ]]
  api "sites/$sid/git" -d "subscription_id=$sub" -d "expected_revision=$rev" -d mode=hosted -d branch=main -d deploy_target=. -d automatic=false
  wait_for "SELECT convergence_status FROM git_repositories WHERE site_id=$sid" in_sync
  repo=$(db "SELECT id FROM git_repositories WHERE site_id=$sid AND mode='hosted'")
  [[ "$repo" =~ ^[1-9][0-9]*$ ]]
  commit=$(multipass exec "$vm" --working-directory / -- sudo -u "$account" bash -se -- "$sid" <<'GIT'
set -euo pipefail
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cd "$work"
git init -q -b main
git fetch -q --depth=1 https://github.com/laravel/laravel.git 238e7861b16b8ee97a20488fc239e4c614e2793e
git archive FETCH_HEAD | tar -x
cat >routes/web.php <<'PHP'
<?php
use Illuminate\Support\Facades\Route;
Route::get('/', fn() => response()->json(['laravel'=>app()->version(),'marker'=>'np-test']));
PHP
COMPOSER_HOME="$work/.composer" composer update --no-install --no-interaction --no-ansi --no-progress --no-scripts --no-plugins >&2
rm -rf .composer
test -s composer.lock
git add -f .
git -c user.name=QA -c user.email=qa@nakpanel.test commit -qm 'Laravel fixture'
git push -q "/var/lib/nakpanel/git/site-$1/repository.git" main
git rev-parse HEAD
GIT
)
  commit=${commit//$'\r'/}
  [[ "$commit" =~ ^[0-9a-f]{40}$ ]]
  app="sites/$sid/php-application"
  api "$app" -d hosting_mode=managed -d "php_version=$NAKPANEL_FIXTURE_PHP" -d "repository_id=$repo" -d repository_ref=main \
    -d framework_profile=laravel -d public_path=public -d health_path=/up -d release_retention=3 -d composer_install=true \
    -d composer_allow_scripts=false -d composer_allow_plugins=false
  aid=$(db "SELECT id FROM php_applications WHERE site_id=$sid AND framework_profile='laravel'")
  [[ "$aid" =~ ^[1-9][0-9]*$ ]]
  for kv in SESSION_DRIVER=array CACHE_STORE=array APP_ENV=production LOG_CHANNEL=stderr QUEUE_CONNECTION=sync;do
    api "$app/environment" -d "name=${kv%=*}" -d "value=${kv#*=}" -d secret=false
  done
  printf 'base64:%s' "$(openssl rand -base64 32)" | api "$app/environment" -d name=APP_KEY -d secret=true --data-urlencode 'secret_value@-'
  # Environment writes queue reconciliation. Wait for the latest revision to
  # finish before probing the runtime and requesting the first deployment.
  wait_for "SELECT state FROM river_job WHERE kind='reconcile_php_application' AND args->>'application_id'='$aid'
    AND args->>'desired_revision'=(SELECT desired_revision::text FROM php_applications WHERE id=$aid)
    ORDER BY id DESC LIMIT 1" completed
  api "$app/deployments" -d "revision=$commit" -d cache_laravel_routes=confirmed
  wait_for "SELECT status FROM php_deployments WHERE application_id=$aid AND requested_revision='$commit' ORDER BY id DESC LIMIT 1" healthy 5500
  curl -fsS --max-time 30 --resolve "$host:80:$ip" "http://$host/up" >/dev/null
  curl -fsS --max-time 30 --resolve "$host:80:$ip" "http://$host/" | jq -e '.marker=="np-test" and (.laravel|startswith("13."))' >/dev/null
}
run=$(openssl rand -hex 6)
plan="Applications $run"
post 303 plans -d plan_id=0 -d "name=$plan" -d 'description=Isolated application tests' \
    -d lifecycle_status=active -d 'change_reason=Disposable guest' -d disk_mb=-1 -d bandwidth_mb=-1 -d max_sites=7 -d max_databases=4 \
    -d max_mailboxes=0 -d max_backups=4 -d backup_storage_mb=6144 -d site_disk_quota_mb=-1 \
    -d "php_allowlist=$NAKPANEL_FIXTURE_PHP" -d "php_versions=$NAKPANEL_FIXTURE_PHP" -d "default_php_version=$NAKPANEL_FIXTURE_PHP" \
    -d php_max_children=4 -d php_memory_mb=256 -d hosting_enabled=true -d allow_tls=true -d allow_backups=true -d allow_php_settings=true \
    -d allow_logs=true -d php_opcache_enabled=true -d php_log_errors=true -d overuse_policy=block -d validity_days=-1 \
    -d allow_git=true -d allow_managed_php_deployments=true -d allow_php_workers=true -d max_php_workers=2 -d max_php_releases=5 -d allow_composer=true -d allow_composer_code_execution=true \
    -d allow_nodejs=true -d allow_python=true -d cpu_percent=150 -d memory_limit_mb=1024 -d max_tasks=128 \
    -d allow_wordpress_toolkit=true -d max_wordpress_sites=2 -d max_database_users=4
plan_id=$(db "SELECT id FROM plans WHERE name='$plan' AND reseller_id IS NULL")
[[ "$plan_id" =~ ^[1-9][0-9]*$ ]]
domain=wp-$run.test
# Hold only this unused domain's lease. Release after the queued job has
# exceeded River's default one-minute timeout, even if the verifier exits.
key=$(printf '%s' "$domain" | openssl dgst -sha256 -r | awk '{print $1}')
[[ "$key" =~ ^[0-9a-f]{64}$ ]]
multipass exec "$vm" -- sudo bash -ec '
  umask 077
  cd /var/lib/nakpanel-agent/sites
  test ! -e "domain-$1.json"
  systemd-run --quiet --unit="np-delay-$2" --property=RuntimeMaxSec=180 \
    flock -x "$PWD/1-domain-$1.lock" sleep 170
  for i in {1..50}; do
    if ! flock -n "1-domain-$1.lock" true; then exit 0; fi
    sleep .1
  done
  exit 1
' _ "$key" "$run"
post 201 subscriptions/onboard -d customer_mode=new -d "customer_name=Owner $run" \
  -d "customer_email=owner-$run@nakpanel.test" -d "plan_id=$plan_id" -d create_site=true \
  -d website_type=wordpress -d "domain=$domain" -d "site_title=Application $run" \
  -d "admin_email=editor-$run@nakpanel.test"
jq -e '.ok and (.partial|not) and (.admin_password|length>10)' "$tmp/result" >/dev/null
sub=$(jq -r .subscription_id "$tmp/result")
wp=$(jq -r .site_id "$tmp/result")
[[ "$sub" =~ ^[1-9][0-9]*$ && "$wp" =~ ^[1-9][0-9]*$ ]]
job="FROM river_job WHERE kind='create_site' AND args->>'site_id'='$wp'"
wait_for "SELECT state $job" running
echo "Waiting past the old site creation deadline"
sleep 65
[[ $(db "SELECT state::text||':'||attempt $job") == running:1 ]]
multipass exec "$vm" -- sudo systemctl stop "np-delay-$run"
wait_for "SELECT status FROM sites WHERE id=$wp" active
echo "Delayed site active"
wait_for "SELECT observed_state||':'||convergence_status FROM wordpress_instances WHERE site_id=$wp" healthy:in_sync
[[ $(db "SELECT state::text||':'||attempt $job") == completed:1 ]]
[[ $(db "SELECT count(*) FROM wordpress_instances w JOIN sites s ON s.id=w.site_id JOIN subscriptions b ON b.id=s.subscription_id JOIN customers c ON c.id=b.customer_id WHERE s.domain='$domain' AND b.id=$sub AND c.email='owner-$run@nakpanel.test' AND w.installed_version<>''") == 1 ]]
curl -fsS --max-time 60 --resolve "$domain:80:$ip" "http://$domain/" >"$tmp/home"
grep -Fq "Application $run" "$tmp/home"
echo 'PASS delayed WordPress first site in one attempt, ownership and public home'
for kind in static php node python git laravel;do
  host="$kind-$run.test"
  post 202 websites -d "subscription_id=$sub" -d "website_type=$kind" -d "domain=$host"
  jq -e --arg kind "$kind" '.ok and (.partial|not) and .website_type==$kind' "$tmp/result" >/dev/null
  sid=$(jq -r .site_id "$tmp/result")
  [[ "$sid" =~ ^[1-9][0-9]*$ ]]
  wait_for "SELECT status FROM sites WHERE id=$sid AND subscription_id=$sub AND domain='$host'" active
  case "$kind" in
    static|php)
      account=$(db "SELECT username FROM subscription_system_accounts WHERE subscription_id=$sub")
      [[ "$account" =~ ^[a-z][a-z0-9_]+$ ]]
      root="/home/$account/domains/$host/public_html"
      multipass exec "$vm" -- sudo -u "$account" bash -ec '
        cd "$1"
        set -C
        if [[ "$2" == php ]];then echo "<?php echo PHP_MAJOR_VERSION, chr(46), PHP_MINOR_VERSION;" >probe.php
        else echo static >probe.html;fi
      ' _ "$root" "$kind"
      ext=html; want=static
      if [[ "$kind" == php ]];then ext=php;want=$NAKPANEL_FIXTURE_PHP;fi
      [[ $(curl -fsS --max-time 30 --resolve "$host:80:$ip" "http://$host/probe.$ext") == "$want" ]]
      ;;
    git|laravel)
      jq -e --arg guide "guide=$kind" '.redirect|contains($guide)' "$tmp/result" >/dev/null
      if [[ "$kind" == git ]];then publish_git; else publish_laravel; fi
      ;;
    node|python)
      jq -e --arg runtime "runtime=$kind" '.redirect|contains($runtime)' "$tmp/result" >/dev/null
      zip=0
      if [[ "$kind" == python ]];then zip=1;fi
      multipass exec "$vm" -- sudo bash -ec '
        set -euo pipefail
        umask 077
        t=$(mktemp -d)
        trap "rm -rf $t" EXIT
        cat >"$t/c"
        export PANEL_URL="$1" SITE_ID="$2" SITE_DOMAIN="$3" PANEL_PIN="$4" NAKPANEL_ZIP_SMOKE="$5" COOKIE_JAR="$t/c"
        bash "$6/deploy/multipass/native-app-smoke.sh"
      ' _ "$url" "$sid" "$host" "$pin" "$zip" "$NAKPANEL_REMOTE_SRC" <"$tmp/c"
      ;;
  esac
  echo "PASS additional $kind site $sid"
done
[[ $(db "SELECT count(*) FROM sites WHERE subscription_id=$sub AND status='active'") == 7 ]]
