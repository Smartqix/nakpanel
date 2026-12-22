package maintenance

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/serveradmin"
	"github.com/nakroteck/nakpanel/internal/testutil/removaldb"
	"github.com/nakroteck/nakpanel/internal/types"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverdatabasesql"
)

type rotationAgent struct {
	deleteAgent
	verifyErr error
}

func (a *rotationAgent) ReadBackupChunk(_ context.Context, r types.ReadBackupChunkReq) (types.ReadBackupChunkResult, error) {
	return types.ReadBackupChunkResult{BackupID: r.BackupID, Size: 100, SHA256: r.SHA256, Data: []byte{1}}, a.verifyErr
}

func rotationExec(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatal(err)
	}
}

func TestScheduledRotation(t *testing.T) {
	db, _, _ := confirmedBackupFixture(t)
	ctx := context.Background()
	site := removaldb.Site(t, db, 1, "rotate.test", nil)
	agent := &rotationAgent{deleteAgent: deleteAgent{response: types.Response{OK: true}}}
	service := NewService(db, nil, agent)
	rotationExec(t, db, "UPDATE subscription_entitlements SET overuse_policy='block',max_backups=24,backup_storage_mb=4096,backup_retention_days=7,allow_backups=true WHERE subscription_id=1")
	rotationExec(t, db, `INSERT INTO backups(owner_user_id,customer_id,subscription_id,site_id,target_kind,target_name,status,archive_path,size_bytes,checksum_sha256,completed_at,created_at,scheduled_for)
 SELECT owner_user_id,customer_id,subscription_id,id,'site',domain,'active','/var/lib/nakpanel/backups/rotate.test-'||days||'.tar.gz',100,repeat('a',64),now()-days*interval '1 day',now()-days*interval '1 day',CASE WHEN days<>12 THEN current_date-days END FROM sites CROSS JOIN unnest(ARRAY[12,10,4,1]) AS d(days) WHERE id=$1`, site)
	run := func(want int) {
		t.Helper()
		if err := service.rotateBackups(ctx, 0, 0); err != nil {
			t.Fatal(err)
		}
		if len(agent.calls) != want {
			t.Fatalf("deletions %v, want %d", agent.calls, want)
		}
	}
	run(0)
	manager := serveradmin.NewManager(serveradmin.NewStore(db, nil), nil, nil)
	if err := manager.SetWebsiteRotation(ctx, 1, true, 0); err != nil {
		t.Fatal(err)
	}
	if err := manager.SetWebsiteRotation(ctx, 1, false, 0); err == nil {
		t.Fatal("accepted stale setting")
	}
	agent.verifyErr = errors.New("corrupt")
	if err := service.rotateBackups(ctx, 0, 0); err == nil || len(agent.calls) != 0 {
		t.Fatal("unverified replacement allowed")
	}
	agent.verifyErr = nil
	run(1)
	run(1)
	if agent.calls[0].ArchivePath != "/var/lib/nakpanel/backups/rotate.test-10.tar.gz" {
		t.Fatal(agent.calls)
	}
	rotationExec(t, db, "UPDATE subscription_entitlements SET max_backups=4 WHERE subscription_id=1")
	if err := service.rotateBackups(ctx, 1, site); err != nil {
		t.Fatal(err)
	}
	if len(agent.calls) != 2 || agent.calls[1].ArchivePath != "/var/lib/nakpanel/backups/rotate.test-4.tar.gz" {
		t.Fatal(agent.calls)
	}
	var n int
	if err := db.QueryRow("SELECT count(*) FROM audit_events WHERE action='backup.rotated'").Scan(&n); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	rotationExec(t, db, "UPDATE subscription_entitlements SET max_backups=2 WHERE subscription_id=1")
	if err := service.rotateBackups(ctx, 1, site); err != nil || len(agent.calls) != 2 {
		t.Fatal("lost manual or last scheduled backup", err)
	}
}

func TestRotationSchedulerSharedStorageAndGuards(t *testing.T) {
	db, _, _ := confirmedBackupFixture(t)
	ctx := context.Background()
	site := removaldb.Site(t, db, 1, "shared.test", nil)
	other := removaldb.Site(t, db, 1, "second.test", nil)
	client, err := river.NewClient(riverdatabasesql.New(db), &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	agent := &rotationAgent{deleteAgent: deleteAgent{response: types.Response{OK: true}}}
	service := NewService(db, client, agent)
	manager := serveradmin.NewManager(serveradmin.NewStore(db, nil), nil, nil)
	if err := manager.SetWebsiteRotation(ctx, 1, true, 0); err != nil {
		t.Fatal(err)
	}
	rotationExec(t, db, "UPDATE subscription_entitlements SET overuse_policy='block',max_backups=24,backup_storage_mb=4096,backup_retention_days=7,allow_backups=true WHERE subscription_id=1")
	rotationExec(t, db, `INSERT INTO backups(owner_user_id,customer_id,subscription_id,site_id,target_kind,target_name,status,archive_path,size_bytes,checksum_sha256,completed_at,created_at,scheduled_for)
 SELECT owner_user_id,customer_id,subscription_id,id,'site',domain,'active','/var/lib/nakpanel/backups/'||domain||'-'||days||'.tar.gz',100,repeat('a',64),now()-days*interval '1 day',now()-days*interval '1 day',current_date-days FROM sites CROSS JOIN unnest(ARRAY[3,1]) d(days) WHERE id=$1 OR (id=$2 AND days=1)`, site, other)
	rotationExec(t, db, "UPDATE backups SET size_bytes=4294967296-350 WHERE site_id IS NULL")
	noRemoval := func() {
		t.Helper()
		if err := service.rotateBackups(ctx, 1, site); err != nil || len(agent.calls) != 0 {
			t.Fatalf("removed protected point %v %v", agent.calls, err)
		}
	}
	for _, days := range []int{0, -1} {
		rotationExec(t, db, "UPDATE subscription_entitlements SET backup_retention_days=$1 WHERE subscription_id=1", days)
		noRemoval()
	}
	rotationExec(t, db, "UPDATE subscription_entitlements SET backup_retention_days=7 WHERE subscription_id=1")
	rotationExec(t, db, "UPDATE sites SET status='suspended' WHERE id=$1", site)
	noRemoval()
	rotationExec(t, db, "UPDATE sites SET status='active' WHERE id=$1", site)
	rotationExec(t, db, `INSERT INTO restore_runs(owner_user_id,backup_id,target_name,status) SELECT owner_user_id,id,target_name,'pending' FROM backups WHERE scheduled_for=current_date-3`)
	noRemoval()
	rotationExec(t, db, "DELETE FROM restore_runs")
	rotationExec(t, db, "UPDATE backups SET database_names=ARRAY['archived_db'] WHERE scheduled_for=current_date-3")
	noRemoval()
	rotationExec(t, db, "UPDATE backups SET database_names='{}' WHERE scheduled_for=current_date-3")
	rotationExec(t, db, "UPDATE backups SET archive_path='/var/lib/nakpanel/backups/shared.test-3.tar.gz' WHERE site_id IS NULL")
	noRemoval()
	rotationExec(t, db, "UPDATE backups SET archive_path='/var/lib/nakpanel/backups/retained.tar.gz' WHERE site_id IS NULL")
	agent.err = errors.New("unavailable")
	if err := service.rotateBackups(ctx, 1, site); err == nil || len(agent.calls) != 1 {
		t.Fatal("agent error not reported", err)
	}
	agent.err = nil
	agent.calls = nil
	now := time.Now()
	window := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	for i := 0; i < 2; i++ {
		if err = service.scheduleBackups(ctx, window); err != nil {
			t.Fatal(err)
		}
	}
	if len(agent.calls) != 1 || agent.calls[0].ArchivePath != "/var/lib/nakpanel/backups/shared.test-3.tar.gz" {
		t.Fatal(agent.calls)
	}
	var n int
	if err = db.QueryRow("SELECT count(*) FROM river_job WHERE kind='create_backup' AND queue='backup'").Scan(&n); err != nil || n != 2 {
		t.Fatal("scheduled jobs", n, err)
	}
	if err = manager.SetWebsiteRotation(ctx, 1, false, 1); err != nil {
		t.Fatal(err)
	}
	if p, err := manager.WebsiteRotation(ctx); err != nil || p.Enabled || p.Revision != 2 {
		t.Fatal(p, err)
	}
}
