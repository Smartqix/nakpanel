package wordpress

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/types"
)

func testMaintenance() loadedOperation {
	candidate := types.WordPressComponent{Slug: "akismet", Status: "active", AutoUpdate: "off", Update: "available", Version: "5.5.1", UpdateVersion: "5.6"}
	return loadedOperation{
		instance:           Instance{ID: 3, SiteID: 7, SubscriptionID: 5, DatabaseID: 11, DatabaseManaged: true, InstalledVersion: "7.1", UpdatePolicy: PolicyMaintenance, DesiredRevision: 4, DesiredState: "present", ObservedState: "healthy", ChecksumStatus: "valid", ConvergenceStatus: "in_sync", LastScannedAt: time.Now(), Inventory: types.WordPressInventory{CollectedAt: time.Now(), Plugins: []types.WordPressComponent{candidate}}},
		operation:          Operation{Kind: types.WordPressActionUpdate, TargetType: types.WordPressTargetPlugin, TargetSlug: "akismet", RequestedVersion: "5.6", RequestedByUserID: 42, CreatedAt: time.Now(), Status: "waiting_backup", BackupID: 11},
		identity:           SiteIdentity{SiteID: 7, Domain: "site.test", SubscriptionID: 5, HostingMode: types.PHPHostingModeClassic},
		policy:             types.HostingPolicy{Permissions: types.HostingPermissionPolicy{Hosting: true, WordPressToolkit: true, WordPressAutoUpdates: true, Staging: true, Backups: true}, Resources: types.HostingResourcePolicy{MaxWordPressSites: 1, MaxBackups: 5, BackupStorageMB: 4096}, Backups: types.HostingBackupPolicy{Enabled: true}},
		subscriptionStatus: "active", customerStatus: "active", siteStatus: "active", siteProvisionStatus: "active", providerActive: true,
		backupArchive: "/backup.tar.zst", backupChecksum: strings.Repeat("a", 64), backupStatus: "active", backupSiteID: 7, backupSubscriptionID: 5, backupSize: 6400, backupDatabases: []string{"wp_site"}, databaseName: "wp_site", databaseStatus: "active",
	}
}

func TestWordPressAutomaticPolicyAndSafetyGates(t *testing.T) {
	loaded := testMaintenance()
	if err := loaded.validate(); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*loadedOperation){
		"revoked permission": func(l *loadedOperation) { l.policy.Permissions.WordPressAutoUpdates = false },
		"staging disabled":   func(l *loadedOperation) { l.policy.Permissions.Staging = false },
		"no backup storage":  func(l *loadedOperation) { l.policy.Resources.BackupStorageMB = 0 },
		"backup disabled":    func(l *loadedOperation) { l.policy.Backups.Enabled = false },
		"wrong database":     func(l *loadedOperation) { l.databaseName = "other" },
		"wrong backup owner": func(l *loadedOperation) { l.backupSiteID = 17 },
		"paused":             func(l *loadedOperation) { l.instance.UpdatePolicy = PolicyManual },
		"replayed":           func(l *loadedOperation) { l.operation.Status = "running" },
		"expiry":             func(l *loadedOperation) { l.operation.CreatedAt = time.Now().Add(-time.Hour * 2) },
		"unstable":           func(l *loadedOperation) { l.instance.Inventory.Plugins[0].UpdateVersion = "5.7-beta" },
		"manual maintenance": func(l *loadedOperation) { l.instance.MaintenanceMode = true },
		"invalid checksums":  func(l *loadedOperation) { l.instance.ChecksumStatus = "failed" },
		"changed target":     func(l *loadedOperation) { l.operation.TargetSlug = "another" },
		"unmanaged DB":       func(l *loadedOperation) { l.instance.DatabaseManaged = false },
	} {
		t.Run(name, func(t *testing.T) {
			l := testMaintenance()
			change(&l)
			if l.validate() == nil {
				t.Fatal("unsafe automatic update accepted")
			}
		})
	}
	loaded.backupStatus = "pending"
	if err := loaded.validate(); !errors.Is(err, errDependencyPending) {
		t.Fatalf("backup not awaited: %v", err)
	}
}

func TestWordPressScheduleUsesOneEligibleCandidate(t *testing.T) {
	l := testMaintenance()
	candidate := l.instance.Inventory.Plugins[0]
	for _, v := range []string{"4.8", "5.5.1", "5.4.2", "5.5.1-dev", "6.0", "latest", "https://example.test/x.zip"} {
		candidate.UpdateVersion = v
		if candidate.MaintenanceEligible() {
			t.Fatalf("accepted version %q", v)
		}
	}
	candidate = l.instance.Inventory.Plugins[0]
	candidate.AutoUpdate = "on"
	if candidate.MaintenanceEligible() {
		t.Fatal("duplicated WordPress automation")
	}
	candidate.AutoUpdate = "off"
	candidate.Status = "inactive"
	if candidate.MaintenanceEligible() {
		t.Fatal("included inactive component")
	}
	l.instance.Inventory.Themes = l.instance.Inventory.Plugins
	l.instance.Inventory.Plugins = []types.WordPressComponent{candidate}
	input, ok := maintenanceCandidate(l.instance.Inventory, 7)
	if !ok || input.TargetType != types.WordPressTargetTheme || input.RequestedVersion != "5.6" || input.scheduledRevision != 7 {
		t.Fatalf("unexpected target %+v", input)
	}
	if _, err := normalizeOperation(input); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("interactive caller supplied an automatic version")
	}
}

func TestWordPressPolicyActorAndValidation(t *testing.T) {
	s := &fakeStore{site: testMaintenance().identity}
	actor := auth.SessionUser{ID: 42, Role: auth.RoleClient}
	m := NewManager(s, fakeAccess{allowed: false}, nil)
	if err := m.SetUpdatePolicy(t.Context(), actor, 7, PolicyMaintenance); !errors.Is(err, ErrNotFound) {
		t.Errorf("unauthorized actor %v", err)
	}
	m = NewManager(s, fakeAccess{allowed: true}, nil)
	if err := m.SetUpdatePolicy(t.Context(), actor, 7, "all"); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("invalid mode %v", err)
	}
	for _, mode := range []string{PolicyMaintenance, PolicyManual} {
		if err := m.SetUpdatePolicy(t.Context(), actor, 7, mode); err != nil || s.mode != mode {
			t.Fatalf("mode %s: %v", mode, err)
		}
	}
}

func TestWordPressAutomaticReservationPostgres(t *testing.T) {
	dsn := os.Getenv("NAKPANEL_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set NAKPANEL_TEST_DATABASE_URL for temporary-table PostgreSQL checks")
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	local := func(host string) bool {
		return strings.HasPrefix(host, "/") || host == "127.0.0.1" || host == "::1" || host == "localhost"
	}
	if !local(cfg.Host) {
		t.Skip("requires disposable local PostgreSQL")
	}
	for _, alternate := range cfg.Fallbacks {
		if !local(alternate.Host) {
			t.Skip("requires local PostgreSQL fallback addresses")
		}
	}
	db := stdlib.OpenDB(*cfg)
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx := t.Context()
	_, err = db.ExecContext(ctx, `CREATE TEMP TABLE users(id bigint,role text,login_disabled boolean);
 CREATE TEMP TABLE sites(id bigint,subscription_id bigint,domain text);
 CREATE TEMP TABLE databases(id bigint,site_id bigint,db_name text);
 CREATE TEMP TABLE wordpress_instances(id bigint,site_id bigint,subscription_id bigint,database_id bigint,database_managed boolean,update_actor_id bigint,update_policy text,desired_revision bigint,observed_state text,desired_state text,convergence_status text,last_scanned_at timestamptz,updated_at timestamptz,last_automatic_update_at timestamptz);
 CREATE TEMP TABLE wordpress_operations(id bigserial,instance_id bigint,subscription_id bigint,kind text,desired_revision bigint,status text default 'pending',requested_version text);
 CREATE TEMP TABLE staging_operations(source_site_id bigint,target_site_id bigint,status text,id bigserial,direction text,include_database boolean,finished_at timestamptz);
 ALTER TABLE wordpress_instances ADD checksum_status text, ADD plugins jsonb, ADD themes jsonb;
 CREATE TEMP TABLE production_staging(copy_id bigint,kind text,slug text,version text,result boolean,checked_at timestamptz,starts_at timestamptz);
 CREATE TEMP TABLE production_feed(id boolean PRIMARY KEY,published timestamptz);
 CREATE TEMP TABLE production_advisories(kind text,slug text,version text);
 INSERT INTO staging_operations VALUES(7,8,'succeeded',DEFAULT,'copy_to_staging',true,now()-interval '1 hour');
 INSERT INTO wordpress_instances VALUES(4,8,5,12,true,42,'manual',1,'healthy','present','in_sync',now(),now(),NULL,'valid','[{"slug":"akismet","status":"active","version":"5.6"}]','[]');
 INSERT INTO users VALUES (42,'client',false);
 INSERT INTO sites VALUES (7,5,'site.test');
 INSERT INTO databases VALUES(11,7,'wp_site');
 INSERT INTO wordpress_instances VALUES(3,7,5,11,true,42,'maintenance',4,'healthy','present','in_sync',now(),now(),NULL);`)
	if err != nil {
		t.Fatal(err)
	}
	loaded := testMaintenance()
	input, _ := maintenanceCandidate(loaded.instance.Inventory, 4)
	reserve := func() error {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if err = reserveAutomaticTx(ctx, tx, loaded.instance, input, 42, loaded.policy); err != nil {
			return err
		}
		return tx.Commit()
	}
	if err = reserve(); !errors.Is(err, ErrBusy) {
		t.Fatalf("missing stage: %v", err)
	}
	if _, err = db.Exec("INSERT INTO production_staging VALUES(1,'plugin','akismet','5.6',true,now(),now()+interval '1 hour')"); err != nil {
		t.Fatal(err)
	}
	if err = reserve(); !errors.Is(err, ErrBusy) {
		t.Fatalf("early: %v", err)
	}
	if _, err = db.Exec("UPDATE production_staging SET starts_at=now()"); err != nil {
		t.Fatal(err)
	}
	for _, update := range []string{
		"DELETE FROM production_feed",
		"INSERT INTO production_feed VALUES(true,now()-interval '8 days')",
		"UPDATE production_feed SET published=now()+interval '1 hour'",
		"UPDATE production_feed SET published=now();INSERT INTO production_advisories VALUES('plugin','akismet','5.6')",
		"DELETE FROM production_advisories; UPDATE wordpress_instances SET last_scanned_at=now()+interval '1 hour' WHERE site_id=8",
		"UPDATE staging_operations SET finished_at=now()-interval '26 hours';UPDATE wordpress_instances SET last_scanned_at=now()-interval '25 hours' WHERE site_id=8",
	} {
		if _, err = db.Exec(update); err != nil {
			t.Fatal(err)
		}
		if err = reserve(); !errors.Is(err, ErrBusy) {
			t.Fatalf("unverified update after %s: %v", update, err)
		}
	}
	if _, err = db.Exec("UPDATE wordpress_instances SET last_scanned_at=now() WHERE site_id=8"); err != nil {
		t.Fatal(err)
	}
	if err = reserve(); err != nil {
		t.Fatal(err)
	}
	if err = reserve(); !errors.Is(err, ErrBusy) {
		t.Fatalf("daily limit: %v", err)
	}
	queue := &recordingWordPressRiver{}
	store := NewSQLStore(db, queue, nil)
	fake := &fakeStore{site: loaded.identity}
	provisioner := &fakeProvisioner{}
	store.SetAutomationManager(NewManager(fake, fakeAccess{allowed: true}, provisioner))
	result := types.WordPressOperationResult{Inventory: loaded.instance.Inventory, Security: types.WordPressSecurityState{CoreChecksumsValid: true}}
	store.scheduleMaintenance(ctx, loaded, result)
	if provisioner.backups != 1 || fake.backupAttachedCalls != 1 {
		t.Fatal("automatic update skipped backup path")
	}
	if err = store.checkAutomaticActor(ctx, loaded); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("UPDATE production_staging SET result=false"); err != nil {
		t.Fatal(err)
	}
	if err = store.checkAutomaticActor(ctx, loaded); !errors.Is(err, ErrBusy) {
		t.Fatalf("withdrawn staging: %v", err)
	}
	if _, err = db.Exec(`UPDATE production_staging SET result=true;UPDATE users SET login_disabled=true;UPDATE wordpress_instances SET last_automatic_update_at=NULL`); err != nil {
		t.Fatal(err)
	}
	if err = reserve(); !errors.Is(err, ErrBusy) {
		t.Fatalf("disabled user: %v", err)
	}
	if err = store.checkAutomaticActor(ctx, loaded); !errors.Is(err, ErrDisabled) {
		t.Fatalf("actor not revalidated: %v", err)
	}
	if _, err = db.Exec(`UPDATE users SET login_disabled=false;INSERT INTO staging_operations VALUES(7,9,'running')`); err != nil {
		t.Fatal(err)
	}
	if err = reserve(); !errors.Is(err, ErrBusy) {
		t.Fatalf("concurrent staging: %v", err)
	}
	if _, err = db.Exec(`UPDATE wordpress_instances SET last_scanned_at=NULL;UPDATE staging_operations SET status='succeeded'`); err != nil {
		t.Fatal(err)
	}
	if err = store.RefreshStagedWordPress(ctx, 7, "wrong.test", "wp_site"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("mismatched domain refreshed")
	}
	if err = store.RefreshStagedWordPress(ctx, 7, "site.test", "wp_site"); err != nil {
		t.Fatal(err)
	}
	if len(queue.args) != 1 {
		t.Fatal("expected one refresh")
	}
	job := queue.args[0].(OperationArgs)
	if job.ScheduledRefresh || job.DesiredRevision != 5 || job.InstanceID != 3 {
		t.Fatalf("unexpected staging job %+v", job)
	}
	if err = store.RefreshStagedWordPress(ctx, 7, "site.test", "wp_site"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("duplicate refresh")
	}
	if _, err = db.Exec(`UPDATE wordpress_operations SET status='failed',kind='update',requested_version='5.6'`); err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err = pauseMaintenanceTx(context.Background(), tx, 3, job.OperationID); err != nil {
		t.Fatal(err)
	}
	var mode string
	if err = tx.QueryRow(`SELECT update_policy FROM wordpress_instances WHERE id=3`).Scan(&mode); err != nil || mode != PolicyManual {
		t.Fatalf("expected manual after failure, %q: %v", mode, err)
	}
}
