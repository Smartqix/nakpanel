package quota

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/nakroteck/nakpanel/internal/testutil/removaldb"
	"github.com/nakroteck/nakpanel/internal/types"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverdatabasesql"
	"github.com/riverqueue/river/rivermigrate"
)

func TestSiteConvergenceKeyChangesWithDesiredSettings(t *testing.T) {
	baseLimits := types.SiteResourceLimits{DiskQuotaMB: 64, PHPFPMMaxChildren: 2, PHPMemoryMB: 128}
	base := siteSettingsKey("active", "8.3", false, baseLimits)
	for _, changed := range []string{
		siteSettingsKey("suspended", "8.3", false, baseLimits),
		siteSettingsKey("active", "8.2", false, baseLimits),
		siteSettingsKey("active", "8.3", true, baseLimits),
		siteSettingsKey("active", "8.3", false, types.SiteResourceLimits{DiskQuotaMB: 128, PHPFPMMaxChildren: 2, PHPMemoryMB: 128}),
	} {
		if changed == base {
			t.Fatalf("settings key %q did not reflect a desired-state change", changed)
		}
	}
}

func TestChangeSubscriptionSubscriberRollsBackWholeBatch(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	now := time.Date(2026, 7, 10, 12, 0, 0, 0, time.UTC)
	mock.ExpectBegin()
	mock.ExpectQuery("FROM customers").WithArgs(int64(42)).WillReturnRows(sqlmock.NewRows([]string{
		"id", "login_user_id", "email", "display_name", "company", "status", "notes", "created_at", "updated_at", "reseller_id",
	}).AddRow(int64(42), nil, "new@example.test", "New owner", "", "active", "", now, now, int64(9)))
	mock.ExpectExec(`SELECT pg_advisory_xact_lock`).WithArgs(int64(10)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT provisioning_state`).WithArgs(int64(10)).WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery("FROM subscriptions s JOIN customers c").WithArgs(int64(10)).WillReturnRows(
		sqlmock.NewRows([]string{"reseller_id"}).AddRow(int64(9)),
	)
	mock.ExpectExec("UPDATE subscriptions SET customer_id").WithArgs(int64(10), int64(42), nil).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE sites SET customer_id").WithArgs(int64(10), int64(42)).WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectExec("UPDATE databases SET customer_id").WithArgs(int64(10), int64(42)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE backups SET customer_id").WithArgs(int64(10), int64(42)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`SELECT pg_advisory_xact_lock`).WithArgs(int64(11)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT provisioning_state`).WithArgs(int64(11)).WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery("FROM subscriptions s JOIN customers c").WithArgs(int64(11)).WillReturnError(errors.New("injected second-subscription failure"))
	mock.ExpectRollback()

	err = NewSQLStore(db).ChangeSubscriptionSubscriber(context.Background(), []int64{11, 10}, 42)
	if err == nil {
		t.Fatal("ChangeSubscriptionSubscriber returned nil, want rollback error")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

func TestUniqueSortedIDs(t *testing.T) {
	got := uniqueSortedIDs([]int64{4, 2, 4, 0, -1, 3})
	want := []int64{2, 3, 4}
	if len(got) != len(want) {
		t.Fatalf("uniqueSortedIDs = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("uniqueSortedIDs = %v, want %v", got, want)
		}
	}
}

func TestSitePHPSettingsQueueAndPreserveIntent(t *testing.T) {
	ctx := context.Background()
	db := removaldb.New(t, "")
	if _, err := db.Exec(`INSERT INTO subscription_policy_overrides(subscription_id,policy_patch) VALUES (1,'{"php":{"memory_limit_mb":128,"allowed_versions":["8.3","8.4","8.5"],"default_version":"8.3"}}') ON CONFLICT (subscription_id) DO UPDATE SET policy_patch=EXCLUDED.policy_patch`); err != nil {
		t.Fatal(err)
	}
	target := removaldb.Site(t, db, 1, "php-settings.test", nil)
	sibling := removaldb.Site(t, db, 1, "sibling.php-settings.test", target)
	if _, err := db.Exec(`UPDATE sites SET status='suspended',desired_status='suspended',desired_https_redirect=true WHERE id=$1`, target); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO site_policy_overrides(site_id,policy_patch) VALUES ($1,'{"php":{"max_input_seconds":1},"web":{}}')`, target); err != nil {
		t.Fatal(err)
	}
	store := siteSettingsTestStore(t, db)
	req := types.UpdateSitePHPSettingsReq{SiteID: target, DesiredPHPVersion: "8.3", PolicyPatch: json.RawMessage(`{"php":{"memory_limit_mb":64}}`)}
	if err := NewSQLStore(db).UpdateSitePHPSettings(ctx, req); err == nil {
		t.Fatal("accepted PHP settings without a queue")
	}
	if err := store.UpdateSitePHPSettings(ctx, req); err != nil {
		t.Fatal(err)
	}
	var saved, siblingUnchanged bool
	if err := db.QueryRow(`SELECT desired_status='suspended' AND status='suspended' AND desired_https_redirect AND
desired_php_version='8.3' AND php_version='8.4' AND settings_status='pending' FROM sites WHERE id=$1`, target).Scan(&saved); err != nil || !saved {
		t.Fatalf("PHP save changed lifecycle intent or claimed an unapplied runtime: saved=%v err=%v", saved, err)
	}
	if err := db.QueryRow(`SELECT status='active' AND desired_php_version='8.4' AND settings_status='in_sync' FROM sites WHERE id=$1`, sibling).Scan(&siblingUnchanged); err != nil || !siblingUnchanged {
		t.Fatalf("sibling changed: unchanged=%v err=%v", siblingUnchanged, err)
	}
	var jobs int
	var kind string
	var raw []byte
	if err := db.QueryRow(`SELECT count(*) OVER (),kind,args FROM river_job ORDER BY id LIMIT 1`).Scan(&jobs, &kind, &raw); err != nil || jobs != 1 || kind != "set_hosting_state" {
		t.Fatalf("wanted one site job: jobs=%d kind=%q err=%v", jobs, kind, err)
	}
	var job SetHostingStateArgs
	if err := json.Unmarshal(raw, &job); err != nil {
		t.Fatal(err)
	}
	effective, err := store.EffectiveSitePolicy(ctx, target)
	if err != nil {
		t.Fatal(err)
	}
	wantKey := siteSettingsKey("suspended", "8.3", true, siteResourceLimitsFromPolicy(effective))
	if effective.PHP.MaxInputSeconds != 1 || effective.PHP.MemoryLimitMB != 64 || job.SiteID != target || job.PHPVersion != "8.4" || job.State != "suspended" || job.SettingsKey != wantKey {
		t.Fatalf("incorrect job or settings: job=%+v memory=%d", job, effective.PHP.MemoryLimitMB)
	}
	if _, err := db.Exec(`UPDATE php_applications SET hosting_mode='managed' WHERE site_id=$1`, target); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateSitePHPSettings(ctx, req); err == nil || !strings.Contains(err.Error(), "PHP Application") {
		t.Fatalf("managed version change bypassed application owner: %v", err)
	}
	req.DesiredPHPVersion = "8.4"
	if err := store.UpdateSitePHPSettings(ctx, req); err != nil {
		t.Fatalf("managed site policy edit with existing runtime version failed: %v", err)
	}
	if err := store.SetSitePolicy(ctx, target, 0, json.RawMessage(`{"web":{},"php":{"max_input_seconds":2}}`)); err == nil {
		t.Fatal("mixed generic policy bypassed the managed PHP editor")
	}
	if err := store.SetSitePolicy(ctx, target, 0, json.RawMessage(`{"php":{"max_input_seconds":2}}`)); err == nil {
		t.Fatal("generic PHP patch bypassed managed limits")
	}
	if err := store.SetSitePolicy(ctx, target, 0, json.RawMessage(`{"php":{"memory_limit_mb":63}}`)); err != nil {
		t.Fatalf("valid generic managed tuning failed: %v", err)
	}
	req.PolicyPatch = json.RawMessage(`{"php":{"max_input_seconds":1}}`)
	if err := store.UpdateSitePHPSettings(ctx, req); err == nil {
		t.Fatal("unsupported managed setting accepted")
	}
	// The classic site's last desired version can predate a move to managed PHP.
	if _, err := db.Exec(`UPDATE sites SET desired_php_version='8.2' WHERE id=$1`, target); err != nil {
		t.Fatal(err)
	}
	if err := store.ResetSitePolicy(ctx, target, 0, "php"); err != nil {
		t.Fatal(err)
	}
	var reset bool
	if err := db.QueryRow(`SELECT override.policy_patch='{"web":{}}' AND site.desired_status='suspended' AND site.desired_https_redirect AND site.desired_php_version='8.4'
FROM sites site JOIN site_policy_overrides override ON override.site_id=site.id WHERE site.id=$1`, target).Scan(&reset); err != nil || !reset {
		t.Fatalf("reset changed unrelated PHP/site intent or policy: reset=%v err=%v", reset, err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM river_job WHERE kind<>'set_hosting_state' OR (args->>'site_id')::bigint<>$1`, target).Scan(&jobs); err != nil || jobs != 0 {
		t.Fatalf("reset queued unrelated work: jobs=%d err=%v", jobs, err)
	}
	req.PolicyPatch = json.RawMessage(`{"php":{"memory_limit_mb":32}}`)
	if _, err := db.Exec(`ALTER TABLE river_job ADD CHECK (kind <> 'set_hosting_state') NOT VALID`); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateSitePHPSettings(ctx, req); err == nil {
		t.Fatal("queue refusal did not fail the edit")
	}
	effective, err = store.EffectiveSitePolicy(ctx, target)
	if err != nil || effective.PHP.MemoryLimitMB != 128 {
		t.Fatalf("queue refusal failed to roll back PHP policy: memory=%d err=%v", effective.PHP.MemoryLimitMB, err)
	}
}

func siteSettingsTestStore(t *testing.T, db *sql.DB) *SQLStore {
	t.Helper()
	ctx := context.Background()
	driver := riverdatabasesql.New(db)
	migrator, err := rivermigrate.New(driver, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrator.Migrate(ctx, rivermigrate.DirectionUp, nil); err != nil {
		t.Fatal(err)
	}
	client, err := river.NewClient(driver, &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	return NewSQLStore(db, client)
}

func TestPartialHostingEditsPreserveLockedSiteIntent(t *testing.T) {
	ctx := context.Background()
	db := removaldb.New(t, "")
	id := removaldb.Site(t, db, 1, "partial-hosting.test", nil)
	if _, err := db.Exec(`UPDATE sites SET desired_status='suspended',tls_status='active',desired_php_version='8.5' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	store := siteSettingsTestStore(t, db)
	// A toggle rendered before suspension must not reactivate the site or revert PHP.
	if err := store.UpdateSiteSettings(ctx, types.UpdateSiteSettingsReq{SiteID: id, Section: "hosting", PreserveStatus: true, DesiredStatus: "active", DesiredHTTPSRedirect: true}); err != nil {
		t.Fatal(err)
	}
	var kept bool
	if err := db.QueryRow(`SELECT desired_status='suspended' AND desired_php_version='8.5' AND desired_https_redirect FROM sites WHERE id=$1`, id).Scan(&kept); err != nil || !kept {
		t.Fatalf("HTTPS-only edit overwrote sibling intent: %v %v", kept, err)
	}
	if err := store.UpdateSiteSettings(ctx, types.UpdateSiteSettingsReq{SiteID: id, Section: "hosting", DesiredStatus: "active", PreserveHTTPSRedirect: true}); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT desired_status='active' AND desired_php_version='8.5' AND desired_https_redirect FROM sites WHERE id=$1`, id).Scan(&kept); err != nil || !kept {
		t.Fatalf("status-only edit overwrote PHP or HTTPS: %v %v", kept, err)
	}
	if _, err := db.Exec(`UPDATE php_applications SET hosting_mode='managed' WHERE site_id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateSiteSettings(ctx, types.UpdateSiteSettingsReq{SiteID: id, Section: "hosting", DesiredPHPVersion: "8.3", PreserveStatus: true, PreserveHTTPSRedirect: true}); err == nil || !strings.Contains(err.Error(), "PHP Application") {
		t.Fatalf("managed runtime mismatch through hosting form: %v", err)
	}
}
