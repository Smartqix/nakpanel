package workspace

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/policy"
	"github.com/nakroteck/nakpanel/internal/testutil/removaldb"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestSiteStatusScopePostgres(t *testing.T) {
	db := removaldb.New(t, "")
	store := NewStore(db)
	site := removaldb.Site(t, db, 2, "owned.test", nil)
	foreign := removaldb.Site(t, db, 1, "foreign.test", nil)
	admin := auth.SessionUser{ID: 1, Role: auth.RoleAdmin}
	client := auth.SessionUser{ID: 2, Role: auth.RoleClient}
	check := func(actor auth.SessionUser, id int64, allowed bool) {
		t.Helper()
		got, err := store.ReadSiteStatus(t.Context(), actor, id)
		if allowed && (err != nil || got.SiteID != id) || !allowed && (!errors.Is(err, ErrNotFound) || got.SiteID != 0) {
			t.Fatalf("role=%s id=%d got=%d err=%v", actor.Role, id, got.SiteID, err)
		}
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	check(admin, site, true)
	check(client, site, true)
	check(client, foreign, false)
	check(auth.SessionUser{ID: 2, Role: auth.RoleAdmin}, foreign, false)
	var user, reseller int64
	if err := db.QueryRow("INSERT INTO users(email,password_hash,role) VALUES('reseller@test.invalid','fixture','reseller') RETURNING id").Scan(&user); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("INSERT INTO reseller_accounts(login_user_id,email) VALUES($1,'reseller@test.invalid') RETURNING id", user).Scan(&reseller); err != nil {
		t.Fatal(err)
	}
	exec("INSERT INTO reseller_subscriptions(reseller_id,reseller_plan_id,status) SELECT $1,id,'active' FROM reseller_plans ORDER BY id LIMIT 1", reseller)
	actor := auth.SessionUser{ID: user, Role: auth.RoleReseller}
	check(actor, site, false)
	exec("UPDATE customers SET reseller_id=$1 WHERE id=(SELECT customer_id FROM subscriptions WHERE id=2)", reseller)
	check(actor, site, true)
	check(actor, foreign, false)
	check(client, site, true)
	exec("UPDATE reseller_subscriptions SET status='suspended' WHERE reseller_id=$1", reseller)
	check(actor, site, false)
	check(client, site, false)
	check(admin, site, true)
}

func TestSiteStatusProjectionPostgres(t *testing.T) {
	db := removaldb.New(t, "")
	store := NewStore(db)
	id := removaldb.Site(t, db, 2, "owned.test", nil)
	client := auth.SessionUser{ID: 2, Role: auth.RoleClient}
	read := func(actor auth.SessionUser) SiteStatus {
		t.Helper()
		got, err := store.ReadSiteStatus(t.Context(), actor, id)
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(got)
		if err != nil || strings.Contains(string(data), "sensitive") {
			t.Fatal("unsafe snapshot")
		}
		return got
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	base := policy.DefaultFromEntitlements(types.SubscriptionEntitlements{DefaultPHPVersion: "8.4", PHPAllowlist: "8.3,8.4,8.5", HostingEnabled: true, AllowBackups: true, AllowTLS: true, AllowPHPSettings: true, MaxMailboxes: 10, MaxBackups: 5})
	base.Permissions.Git = true
	base.Permissions.ScheduledTasks = true
	base.Permissions.ManagedPHPDeployments = true
	base.Resources.MaxScheduledTasks = 5
	base.Resources.MaxTasks = 10
	base.Mail.Enabled = true
	base.Backups.Enabled = true
	raw, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	exec("UPDATE subscription_entitlements SET hosting_policy=$1::jsonb,allow_php_settings=true,allow_tls=true,allow_backups=true WHERE subscription_id=2", string(raw))
	exec("UPDATE php_applications SET hosting_mode='managed' WHERE site_id=$1", id)
	exec("INSERT INTO php_deployments(subscription_id,application_id,requested_revision,release_number,status) SELECT subscription_id,id,'sensitive',1,'healthy' FROM php_applications WHERE site_id=$1", id)
	exec("UPDATE php_applications SET active_deployment_id=(SELECT id FROM php_deployments WHERE application_id=php_applications.id) WHERE site_id=$1", id)
	exec("INSERT INTO php_deployments(subscription_id,application_id,requested_revision,release_number,status) SELECT subscription_id,id,'sensitive',2,'failed' FROM php_applications WHERE site_id=$1", id)
	exec("INSERT INTO backups(owner_user_id,site_id,subscription_id,customer_id,target_kind,target_name,status,archive_path,size_bytes) SELECT 2,id,subscription_id,customer_id,'site',domain,'active','/sensitive',123 FROM sites WHERE id=$1", id)
	exec("INSERT INTO mail_domains(subscription_id,site_id,domain) SELECT subscription_id,id,domain FROM sites WHERE id=$1", id)
	exec("INSERT INTO mailboxes(mail_domain_id,local_part,password_hash) SELECT id,'sensitive','sensitive' FROM mail_domains WHERE site_id=$1", id)
	exec("INSERT INTO scheduled_tasks(subscription_id,site_id,name,schedule,command) VALUES(2,$1,'sensitive','* * * * *','sensitive'),(2,NULL,'other','* * * * *','sensitive')", id)
	exec("INSERT INTO scheduled_task_runs(task_id,status,output) SELECT id,'failed','sensitive' FROM scheduled_tasks WHERE subscription_id=2")
	got := read(client)
	if got.PHPVersion != "8.4" || got.TLS == nil || got.Backup == nil || got.Backup.Size != 123 || got.Mail == nil || got.Mail.EnabledMailboxes != 1 || got.Tasks == nil || got.Tasks.Total != 1 || got.Tasks.LastRunFailed != 1 || got.Deployment == nil || got.Deployment.ActiveID == 0 || got.Deployment.LatestID == got.Deployment.ActiveID || got.Deployment.State != "failed" {
		data, _ := json.Marshal(got)
		t.Fatalf("incorrect projection: %s", data)
	}
	resource := func(name string) SiteResource {
		t.Helper()
		r, err := store.ReadSiteResource(t.Context(), client, id, name)
		if err != nil {
			t.Fatal(name, err)
		}
		data, err := json.Marshal(r)
		if err != nil || strings.Contains(string(data), "sensitive") || r.SiteID != id {
			t.Fatal("unsafe resource", name)
		}
		return r
	}
	if mail := resource("mail"); mail.Mail.Mailboxes != 1 || len(*mail.Mailboxes) != 1 || !(*mail.Mailboxes)[0].Enabled {
		t.Fatal("mail mismatch")
	}
	if tasks := resource("cron"); tasks.Tasks.Total != 1 || len(*tasks.Cron) != 1 || (*tasks.Cron)[0].LastRun != "failed" {
		t.Fatal("cron mismatch")
	}
	if backups := resource("backups"); len(*backups.Backups) != 1 || (*backups.Backups)[0].Size != 123 {
		t.Fatal("backup mismatch")
	}
	if limits := resource("limits").Limits; *limits.Mailboxes != 10 || *limits.ScheduledTasks != 5 || *limits.Backups != 5 {
		t.Fatal("limits mismatch")
	}
	exec("INSERT INTO mailboxes(mail_domain_id,local_part,password_hash) SELECT id,'sensitive'||x,'sensitive' FROM mail_domains CROSS JOIN generate_series(1,50) x WHERE site_id=$1", id)
	if mail := resource("mail"); mail.Mail.Mailboxes != 51 || len(*mail.Mailboxes) != 50 || !mail.Truncated {
		t.Fatal("mail list not bounded")
	}
	exec("INSERT INTO scheduled_task_runs(task_id,status,output) SELECT id,'succeeded','sensitive' FROM scheduled_tasks WHERE site_id=$1", id)
	if read(client).Tasks.LastRunFailed != 0 {
		t.Fatal("old failures counted")
	}
	exec("INSERT INTO site_policy_overrides(site_id,policy_patch) VALUES($1,'{\"permissions\":{\"php_settings\":false}}')", id)
	got = read(client)
	if got.PHPVersion != "" || got.Deployment != nil || got.Mail == nil {
		t.Fatal("site permission ignored")
	}
	exec("INSERT INTO subscription_policy_overrides(subscription_id,policy_patch) VALUES(2,'{\"permissions\":{\"scheduled_tasks\":false,\"mail\":false,\"backups\":false,\"tls\":false}}')")
	got = read(client)
	if got.Tasks != nil || got.Mail != nil || got.Backup != nil || got.TLS != nil {
		t.Fatal("subscription permissions ignored")
	}
	for _, name := range []string{"mail", "cron", "backups", "other"} {
		if _, err := store.ReadSiteResource(t.Context(), client, id, name); !errors.Is(err, ErrNotFound) {
			t.Fatal("exposed", name, err)
		}
	}
	if limits := resource("limits").Limits; limits.Mailboxes != nil || limits.ScheduledTasks != nil || limits.Backups != nil {
		t.Fatal("hidden limits exposed")
	}
	got = read(auth.SessionUser{ID: 1, Role: auth.RoleAdmin})
	if got.Tasks == nil || got.Mail == nil || got.Backup == nil || got.TLS == nil || got.Deployment == nil {
		t.Fatal("admin projection")
	}
}

// Even with an aggressive JIT threshold the site lookup must not spend its
// request budget compiling a plan for one row, or change the next pooled read.
func TestSiteStatusLocalQuerySettingsPostgres(t *testing.T) {
	db := removaldb.New(t, "")
	id := removaldb.Site(t, db, 2, "jit.test", nil)
	db.SetMaxOpenConns(1)
	ctx := t.Context()
	if _, err := db.ExecContext(ctx, "SET jit=on; SET jit_above_cost=0"); err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = readSiteStatus(ctx, tx, auth.SessionUser{ID: 2, Role: auth.RoleClient}, id); err != nil {
		t.Fatal(err)
	}
	var setting string
	if err = tx.QueryRowContext(ctx, "SHOW jit").Scan(&setting); err != nil || setting != "off" {
		t.Fatalf("status JIT %q: %v", setting, err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRowContext(ctx, "SHOW jit").Scan(&setting); err != nil || setting != "on" {
		t.Fatalf("pooled JIT %q: %v", setting, err)
	}
}
