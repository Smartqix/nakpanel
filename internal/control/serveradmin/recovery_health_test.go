package serveradmin

import (
	"context"
	"testing"
	"time"

	"github.com/nakroteck/nakpanel/internal/testutil/operationsdb"
	"github.com/nakroteck/nakpanel/internal/types"
	"github.com/riverqueue/river"
)

func TestRecoveryHealth(t *testing.T) {
	now := time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC)
	latest := now.Add(-time.Hour)
	d := BackupDestination{Name: "remote", Enabled: true, Kind: "s3", IncludeMailData: true, ScheduleCron: "0 2 * * *", LastSucceededAt: &latest}
	check := func(want string) {
		t.Helper()
		if got, _ := RecoveryStatus([]BackupDestination{d}, true, now); got != want {
			t.Fatalf("got %s want %s", got, want)
		}
	}
	check("Remote copy verified")
	latest = now.Add(-48 * time.Hour)
	check("Verification needed")
	d.IncludeMailData = false
	check("Mail excluded")
	d.Kind = "local"
	check("Remote copy needed")
	if !lowCapacity(10, 100) || lowCapacity(11, 100) || lowCapacity(0, 0) {
		t.Fatal("capacity threshold")
	}
	c := types.CreateServerBackupResult{SizeBytes: 15, Entries: 3, MailIncluded: true}
	v := types.VerifyServerBackupResult{Bytes: 15, Entries: 3, PgRestoreListOK: true}
	if err := validateReadback(c, v, true); err != nil {
		t.Fatal(err)
	}
	v.Bytes--
	if validateReadback(c, v, true) == nil {
		t.Fatal("short read accepted")
	}
}

func TestRecoveryAlertLifecycle(t *testing.T) {
	db := operationsdb.New(t)
	ctx := context.Background()
	for _, msg := range []string{"Blocked", "Blocked", "Changed", ""} {
		if err := syncRecoveryAlert(ctx, db, msg); err != nil {
			t.Fatal(err)
		}
		var all, open int
		if err := db.QueryRow("SELECT count(*),count(*) FILTER(WHERE resolved_at IS NULL) FROM notifications WHERE dedupe_key='maintenance:recovery-monitor'").Scan(&all, &open); err != nil {
			t.Fatal(err)
		}
		if all != 1 || (open == 1) != (msg != "") {
			t.Fatalf("duplicate or missed resolution: %d/%d", all, open)
		}
	}
}

func TestBackupDestinationLifecyclePostgres(t *testing.T) {
	db := operationsdb.New(t)
	ctx := context.Background()
	keys, err := NewKeyring(1, map[int][]byte{1: testKey(0x37)})
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(NewStore(db, keys), nil, nil)
	for _, p := range []SaveBackupDestinationParams{
		{Name: "nightly-s3", Kind: "s3", Settings: []byte(`{"endpoint":"https://storage.example.test","bucket":"archives","region":"us-east-1","prefix":"daily"}`), Credential: []byte(`{"access_key":"user","secret_key":"test-secret"}`)},
		{Name: "nightly-sftp", Kind: "sftp", Settings: []byte(`{"host":"storage.example.test","port":22,"username":"owner","path":"/backup","host_key":"SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}`), Credential: []byte(`{"password":"test-secret"}`)},
	} {
		p.Enabled, p.RetentionCount, p.IncludeMailData = true, 7, true
		dest, err := m.SaveBackupDestination(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		if dest.LastSucceededAt != nil || dest.ScheduleCron != "0 2 * * *" {
			t.Fatalf("unexpected destination: %s", p.Name)
		}
		if _, err = db.Exec("UPDATE server_backup_destinations SET last_succeeded_at=now() WHERE id=$1", dest.ID); err != nil {
			t.Fatal(err)
		}
		duplicate := p
		duplicate.CreateOnly = true
		duplicate.IncludeMailData = false
		if _, err := m.SaveBackupDestination(ctx, duplicate); err == nil {
			t.Fatal("adding storage silently overwrote an existing schedule")
		}
		unchanged, err := m.GetBackupDestination(ctx, p.Name)
		if err != nil || !unchanged.IncludeMailData || unchanged.LastSucceededAt == nil {
			t.Fatalf("duplicate name changed coverage: %v", err)
		}
		p.Credential = nil
		p.IncludeMailData = false
		changed, err := m.SaveBackupDestination(ctx, p)
		if err != nil || changed.LastSucceededAt != nil {
			t.Fatalf("coverage change: %v", err)
		}
		other := p
		other.Kind = "local"
		other.Settings = []byte(`{"path":"/var/backups"}`)
		if _, err = m.SaveBackupDestination(ctx, other); err == nil {
			t.Error("changed storage in place")
		}
		if _, err = db.Exec("INSERT INTO server_backups(destination_id,status) VALUES ($1,'verifying')", dest.ID); err != nil {
			t.Fatal(err)
		}
		if _, err = m.SaveBackupDestination(ctx, p); err == nil {
			t.Error("changed a running destination")
		}
		if err := m.DeleteBackupDestination(ctx, p.Name, 0, "test"); err == nil {
			t.Error("deleted busy destination")
		}
		if _, _, err := m.InitBackupKey(ctx, 0, "test", true); err == nil {
			t.Error("changed key during verification")
		}
	}
}

func TestBackupKeyConcurrentInitialization(t *testing.T) {
	db := operationsdb.New(t)
	ctx := context.Background()
	keys, err := NewKeyring(1, map[int][]byte{1: testKey(0x37)})
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(NewStore(db, keys), nil, nil)
	if fp, present, err := m.BackupKeyFingerprint(ctx); fp != "" || present || err != nil {
		t.Fatalf("new installation reported an archive key or read error: %v", err)
	}
	results := make(chan bool, 2)
	for range 2 {
		go func() { _, _, err := m.InitBackupKey(ctx, 0, "fixture", false); results <- err == nil }()
	}
	a, b := <-results, <-results
	if a == b {
		t.Fatalf("expected one initialization, got %v %v", a, b)
	}
	old, ok, err := m.BackupKeyFingerprint(ctx)
	if !ok || err != nil {
		t.Fatalf("missing key: %v", err)
	}
	wrongKeys, err := NewKeyring(1, map[int][]byte{1: testKey(0x48)})
	if err != nil {
		t.Fatal(err)
	}
	unreadable := NewManager(NewStore(db, wrongKeys), nil, nil)
	if fp, present, err := unreadable.BackupKeyFingerprint(ctx); fp != "" || present || err == nil {
		t.Fatal("unreadable key must not be treated as unconfigured")
	}
	if _, err = db.Exec("INSERT INTO server_backup_destinations(name,kind,last_succeeded_at) VALUES('fixture','local',now())"); err != nil {
		t.Fatal(err)
	}
	if _, current, err := m.InitBackupKey(ctx, 0, "fixture", true); err != nil || current == old {
		t.Fatalf("rotation failed: %v", err)
	}
	d, err := m.GetBackupDestination(ctx, "fixture")
	if err != nil || d.LastSucceededAt != nil {
		t.Fatalf("rotation retained stale status: %v", err)
	}
}

type retentionAgent struct {
	Agent
	serverBackupAgent
	deleted []string
}

func (a *retentionAgent) PruneServerBackups(_ context.Context, r types.PruneServerBackupsReq) (types.PruneServerBackupsResult, error) {
	a.deleted = append(a.deleted, r.Delete...)
	if len(a.deleted) == 1 {
		return types.PruneServerBackupsResult{}, context.DeadlineExceeded
	}
	return types.PruneServerBackupsResult{Deleted: r.Delete}, nil
}
func TestRetentionRetriesAndPreservesNewestVerifiedCopy(t *testing.T) {
	db := operationsdb.New(t)
	agent := &retentionAgent{}
	m := NewManager(NewStore(db, nil), nil, agent)
	var id int64
	if err := db.QueryRow(`INSERT INTO server_backup_destinations(name,kind,settings,retention_days,retention_count)
 VALUES('fixture','local','{}',1,1) RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO server_backups(destination_id,status,archive_name,created_at,verified_at)
 VALUES ($1,'active','old',now()-interval '4 days',now()-interval '4 days'),
 ($1,'active','last-good',now()-interval '3 days',now()-interval '3 days'),
 ($1,'verifying','pending',now(),NULL)`, id); err != nil {
		t.Fatal(err)
	}
	job := &river.Job[PruneServerBackupsArgs]{Args: PruneServerBackupsArgs{DestinationID: id}}
	w := NewPruneServerBackupsWorker(m)
	if err := w.Work(context.Background(), job); err == nil {
		t.Fatal("lost deletion error")
	}
	if err := w.Work(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if len(agent.deleted) != 2 || agent.deleted[0] != "old" || agent.deleted[1] != "old" {
		t.Fatalf("incorrect pruning %v", agent.deleted)
	}
	var remaining int
	if err := db.QueryRow("SELECT count(*) FROM server_backups WHERE archive_name IN ('pending','last-good')").Scan(&remaining); err != nil || remaining != 2 {
		t.Fatalf("remaining=%d, err=%v", remaining, err)
	}
}

func TestBackupDestinationNextRun(t *testing.T) {
	anchor := time.Date(2026, time.December, 19, 10, 17, 0, 0, time.UTC)
	dest := BackupDestination{Enabled: true, ScheduleCron: "0 */6 * * *", CreatedAt: anchor}
	if got := dest.nextRun(); got == nil || got.Hour() != 12 {
		t.Fatal(got)
	}
	started := anchor.Add(3 * time.Hour)
	dest.LastStartedAt = &started
	if got := dest.nextRun(); got == nil || got.Hour() != 18 {
		t.Fatal(got)
	}
	dest.Enabled = false
	if dest.nextRun() != nil {
		t.Fatal("paused destination scheduled")
	}
	dest.Enabled = true
	dest.ScheduleCron = "invalid"
	if dest.nextRun() != nil {
		t.Fatal("invalid schedule")
	}
}
