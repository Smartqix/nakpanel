package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/control/policy"
	"github.com/nakroteck/nakpanel/internal/types"
)

// Use an isolated schema, as in phpapp's PostgreSQL state tests. Only local
// databases are eligible; this test never contacts a remote database host.
func subscriptionScopePostgres(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("NAKPANEL_OPERATIONS_TEST_DSN")
	if dsn == "" {
		dsn = os.Getenv("NAKPANEL_TEST_DATABASE_URL")
	}
	if dsn == "" {
		dsn = "postgres://postgres@127.0.0.1:5432/postgres?sslmode=disable"
	}
	config, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Skip("PostgreSQL test configuration unavailable")
	}
	if config.Host != "localhost" && config.Host != "127.0.0.1" && config.Host != "::1" && !strings.HasPrefix(config.Host, "/") {
		t.Skip("scope integration test requires local PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	admin := stdlib.OpenDB(*config)
	if err := admin.PingContext(ctx); err != nil {
		admin.Close()
		t.Skip("local PostgreSQL unavailable")
	}
	schema := fmt.Sprintf("navigation_services_%d", time.Now().UnixNano())
	if _, err := admin.ExecContext(ctx, `CREATE SCHEMA `+schema); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	config.RuntimeParams["search_path"] = schema
	config.RuntimeParams["statement_timeout"] = "750ms"
	db := stdlib.OpenDB(*config)
	t.Cleanup(func() { db.Close(); _, _ = admin.Exec(`DROP SCHEMA IF EXISTS ` + schema + ` CASCADE`); admin.Close() })
	return db
}

func TestSubscriptionServicesSubscriptionAndTenantScopePostgres(t *testing.T) {
	db := subscriptionScopePostgres(t)
	// Deliberately omit unrelated inventories: the store must retain SFTP rows
	// while reporting those independent query failures, as in its SQL mock test.
	_, err := db.Exec(`
CREATE TABLE reseller_accounts(id bigint PRIMARY KEY,login_user_id bigint);
CREATE TABLE customers(id bigint PRIMARY KEY,login_user_id bigint,reseller_id bigint);
CREATE TABLE subscriptions(id bigint PRIMARY KEY,customer_id bigint);
CREATE TABLE subscription_entitlements(subscription_id bigint,hosting_policy jsonb);
CREATE TABLE subscription_policy_overrides(subscription_id bigint,policy_patch jsonb);
CREATE TABLE site_policy_overrides(site_id bigint,policy_patch jsonb);
CREATE TABLE sites(id bigint,subscription_id bigint);
CREATE TABLE php_applications(id bigint,site_id bigint,hosting_mode text,php_version text,framework_profile text,active_deployment_id bigint,previous_deployment_id bigint);
CREATE TABLE php_deployments(id bigint,application_id bigint,subscription_id bigint,release_number bigint,status text);
CREATE TABLE subscription_system_accounts(id bigint,subscription_id bigint,username text,home_path text,linux_uid bigint,shell_mode text,desired_state text,applied_state text,convergence_status text,last_error text,migration_status text,migration_error text);
CREATE TABLE sftp_access_identities(id bigint,subscription_id bigint,name text,relative_root text,enabled boolean);
INSERT INTO reseller_accounts VALUES(1,100),(2,200);
INSERT INTO customers VALUES(10,11,1),(20,22,2);
INSERT INTO subscriptions VALUES(42,10),(43,10),(99,20);
INSERT INTO sites VALUES(101,42),(102,43),(201,99);
INSERT INTO php_applications VALUES(1,101,'managed','8.5','laravel',5,2),(2,102,'classic','8.3','plain',NULL,NULL),(3,201,'managed','8.4','plain',9,NULL);
INSERT INTO php_deployments VALUES(5,1,42,1,'healthy'),(6,1,42,2,'failed'),(9,3,99,1,'healthy'),(10,1,99,3,'failed');
INSERT INTO sftp_access_identities VALUES(1,42,'first','.',true),(2,43,'second','.',true),(3,99,'other tenant','.',true);
`)
	if err != nil {
		t.Fatal(err)
	}
	base, err := json.Marshal(policy.DefaultFromEntitlements(types.SubscriptionEntitlements{DefaultPHPVersion: "8.4", PHPAllowlist: "8.3,8.4,8.5"}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO subscription_entitlements SELECT id,$1::jsonb FROM subscriptions`, base); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		role     auth.Role
		user, id int64
		want     int
	}{
		{auth.RoleAdmin, 1, 42, 1}, {auth.RoleAdmin, 1, 99, 1},
		{auth.RoleReseller, 100, 42, 1}, {auth.RoleReseller, 100, 99, 0},
		{auth.RoleClient, 11, 42, 1}, {auth.RoleClient, 11, 43, 1}, {auth.RoleClient, 11, 99, 0},
	} {
		data, err := NewStore(db).ListSubscriptionServicesFor(context.Background(), auth.SessionUser{Role: tc.role, ID: tc.user}, tc.id)
		if err == nil || !strings.Contains(err.Error(), "subscription services:") {
			t.Fatalf("expected unrelated inventory errors, got %v", err)
		}
		if len(data.SFTP) != tc.want {
			t.Fatalf("%s user %d subscription %d: %#v", tc.role, tc.user, tc.id, data.SFTP)
		}
		if len(data.SitePolicies) != tc.want {
			t.Fatalf("%s user %d subscription %d: got policies %+v", tc.role, tc.user, tc.id, data.SitePolicies)
		}
		for _, item := range data.SitePolicies {
			if item.LatestReleaseID != map[int64]int64{42: 6, 43: 0, 99: 9}[tc.id] || tc.id == 42 && (item.ReleaseStatus != "failed" || item.ActiveReleaseID != 5) {
				t.Fatalf("wrong release for subscription %d", tc.id)
			}
			wantPHP := map[int64]string{42: "8.5", 43: "", 99: "8.4"}[tc.id]
			if item.SubscriptionID != tc.id || item.ManagedPHPVersion != wantPHP {
				t.Errorf("%s subscription %d: site %d managed runtime=%q, want %q", tc.role, tc.id, item.SiteID, item.ManagedPHPVersion, wantPHP)
			}
		}

		for _, item := range data.SFTP {
			if item.SubscriptionID != tc.id {
				t.Fatalf("unscoped row: %#v", item)
			}
		}
	}
}

func TestCustomerSearchScopesBeforeRankingPostgres(t *testing.T) {
	db := subscriptionScopePostgres(t)
	_, err := db.Exec(`
CREATE TABLE reseller_accounts(id bigint,login_user_id bigint,email text,display_name text,company text NOT NULL DEFAULT '');
CREATE TABLE customers(id bigint,login_user_id bigint,reseller_id bigint,email text,display_name text,company text NOT NULL DEFAULT '');
CREATE TABLE plans(id bigint,reseller_id bigint,name text,description text NOT NULL DEFAULT '');
CREATE TABLE sites(id bigint,customer_id bigint,subscription_id bigint,domain text,status text,web_mode text NOT NULL DEFAULT '');
CREATE TABLE databases(id bigint,customer_id bigint,site_id bigint,db_name text,engine text,status text);
CREATE TABLE subscriptions(id bigint,customer_id bigint,name text);
CREATE TABLE subscription_entitlements(subscription_id bigint,plan_name text);
CREATE TABLE mail_domains(id bigint,subscription_id bigint,site_id bigint,domain text);
CREATE TABLE mailboxes(id bigint,mail_domain_id bigint,local_part text);
INSERT INTO reseller_accounts VALUES(1,100,'one@reseller.test','Reseller one'),(2,200,'two@reseller.test','Catalog agency');
INSERT INTO plans VALUES(1,1,'Starter catalog'),(2,2,'Other catalog');
INSERT INTO customers VALUES(10,11,1,'catalog@target.test','catalog target'),(20,22,2,'catalog@elsewhere.test','catalog elsewhere');
INSERT INTO sites SELECT i,20,99,'aa-'||i||'-catalog.test','active' FROM generate_series(1,25) i;
INSERT INTO sites VALUES(50,10,42,'zz-catalog.test','active','dns');`)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		role           auth.Role
		user, customer int64
		want           bool
	}{
		{auth.RoleAdmin, 1, 10, true},
		{auth.RoleClient, 11, 10, true},
		{auth.RoleClient, 11, 20, false},
		{auth.RoleReseller, 100, 10, true},
		{auth.RoleReseller, 100, 20, false},
	} {
		results, err := NewStore(db).Search(context.Background(), auth.SessionUser{Role: tc.role, ID: tc.user}, "catalog", 8, tc.customer)
		if err != nil {
			t.Fatal(err)
		}
		if (tc.want && (len(results) != 1 || results[0].ID != 50 || results[0].Kind != "site" || strings.Join(results[0].Tools, ",") != "overview,hosting,dns,api")) || (!tc.want && len(results) != 0) {
			t.Errorf("%s customer %d: got %v", tc.role, tc.customer, results)
		}
	}

	// Twenty-six matching websites must not push out the matching customers,
	// resellers or plans, and nobody sees another reseller's records.
	kinds := func(actor auth.SessionUser, query string) string {
		results, err := NewStore(db).Search(context.Background(), actor, query, 3, 0)
		if err != nil {
			t.Fatal(err)
		}
		var found []string
		for _, item := range results {
			found = append(found, item.Kind+":"+strconv.FormatInt(item.ID, 10))
		}
		return strings.Join(found, " ")
	}
	for _, tc := range []struct {
		actor       auth.SessionUser
		query, want string
	}{
		{auth.SessionUser{Role: auth.RoleAdmin, ID: 1}, "catalog", "customer:20 customer:10 reseller:2 site:1 site:10 site:11 plan:2 plan:1"},
		{auth.SessionUser{Role: auth.RoleReseller, ID: 100}, "catalog", "customer:10 site:50 plan:1"},
		{auth.SessionUser{Role: auth.RoleClient, ID: 11}, "catalog", "site:50"},
		{auth.SessionUser{Role: auth.RoleAdmin, ID: 1}, "elsewhere", "customer:20"},
		{auth.SessionUser{Role: auth.RoleAdmin, ID: 1}, "%", ""},
	} {
		if got := kinds(tc.actor, tc.query); got != tc.want {
			t.Errorf("%s search %q = %s, want %s", tc.actor.Role, tc.query, got, tc.want)
		}
	}
}

func TestSiteBackupsScopedBeforeLimitPostgres(t *testing.T) {
	db := subscriptionScopePostgres(t)
	_, err := db.Exec(`
CREATE TABLE reseller_accounts(id bigint PRIMARY KEY, login_user_id bigint);
CREATE TABLE customers(id bigint PRIMARY KEY, login_user_id bigint, reseller_id bigint);
CREATE TABLE backups(id bigint, scheduled_for date, target_name text DEFAULT 'site.test', status text DEFAULT 'active', archive_path text DEFAULT '', size_bytes bigint DEFAULT 1, last_error text DEFAULT '', created_at timestamptz DEFAULT now(), site_id bigint, subscription_id bigint DEFAULT 1, customer_id bigint, database_names text[] DEFAULT '{}');
CREATE TABLE sites(id bigint, subscription_id bigint, domain text);
CREATE TABLE restore_runs(id bigint, backup_id bigint, target_name text, status text, restored_at timestamptz, last_error text, created_at timestamptz, safety_backup_id bigint);
INSERT INTO reseller_accounts VALUES(4,40);
INSERT INTO customers VALUES(1,10,4),(2,20,NULL);
INSERT INTO backups(id,site_id,customer_id) VALUES (1,7,1),(2,7,1),(3,8,2);
INSERT INTO backups(id,site_id,customer_id) SELECT n,9,1 FROM generate_series(4,65) n;`)
	if err != nil {
		t.Fatal(err)
	}
	// The fixture only models the backup portion of the workspace. DNS reads
	// must fail afterward, leaving the already-scanned backup rows available.
	for _, tc := range []struct {
		user, site int64
		count      int
		first      int64
	}{{10, 7, 2, 2}, {40, 7, 2, 2}, {20, 7, 0, 0}, {40, 8, 0, 0}, {10, 0, 50, 65}} {
		ctx := dashboard.WithServiceScope(context.Background(), 0, tc.site)
		data, readErr := NewStore(db).GetPhase6ForUser(ctx, tc.user)
		if readErr == nil || !strings.Contains(readErr.Error(), "dns_zones") {
			t.Fatalf("unexpected fixture error: %v", readErr)
		}
		if len(data.Backups) != tc.count || tc.count > 0 && data.Backups[0].ID != tc.first {
			t.Fatalf("scope %+v got %d rows", tc, len(data.Backups))
		}
	}
}
