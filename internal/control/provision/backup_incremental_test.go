package provision

import (
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/auth"
)

func TestIncrementalSchedulePolicyAndClaim(t *testing.T) {
	db, m, actor, _, _ := backupManagerFixture(t)
	ctx := t.Context()
	r := IncrementalRunner{RepositoryID: strings.Repeat("a", 32), MaxSourceMB: 32, MaxSnapshots: 3, Storage: "sftp"}
	if err := db.QueryRow("SELECT id,document_root FROM sites WHERE domain='primary.test'").Scan(&r.SiteID, &r.DocumentRoot); err != nil {
		t.Fatal(err)
	}
	if _, err := m.IncrementalWorker(ctx, "register", r); err != nil {
		t.Fatal(err)
	}
	change := IncrementalChange{Action: "enable", FrequencyHours: 6, SiteID: r.SiteID, Revision: 1}
	if err := m.ChangeIncremental(ctx, actor, change); err == nil {
		t.Fatal("disabled plan accepted")
	}
	setFlag := func(value bool) {
		_, err := db.Exec(`UPDATE subscription_entitlements SET hosting_policy=jsonb_set(hosting_policy,'{permissions,incremental_backups}',to_jsonb($1::boolean)) WHERE subscription_id=1`, value)
		if err != nil {
			t.Fatal(err)
		}
	}
	setFlag(true)
	client := auth.SessionUser{Role: auth.RoleClient, ID: 2}
	if err := m.ChangeIncremental(ctx, client, change); err == nil {
		t.Fatal("unauthorized")
	}
	if _, err := m.IncrementalSchedules(ctx, client); err == nil {
		t.Fatal("unauthorized read")
	}
	if err := m.ChangeIncremental(ctx, actor, change); err != nil {
		t.Fatal(err)
	}
	if err := m.ChangeIncremental(ctx, actor, change); err == nil {
		t.Fatal("stale mutation")
	}
	bad := r
	bad.DocumentRoot += "/elsewhere"
	if _, err := m.IncrementalWorker(ctx, "claim", bad); err == nil {
		t.Fatal("wrong source accepted")
	}
	rev, err := m.IncrementalWorker(ctx, "claim", r)
	if err != nil || rev != 3 {
		t.Fatal(rev, err)
	}
	if claimed, err := m.IncrementalWorker(ctx, "claim", r); err != nil || claimed != 0 {
		t.Fatal("overlapping run", claimed, err)
	}
	r.Revision = rev
	r.Result = "verified"
	r.Snapshot = strings.Repeat("f", 64)
	r.LogicalBytes = 123
	r.UsedSnapshots = 1
	if _, err = m.IncrementalWorker(ctx, "finish", r); err != nil {
		t.Fatal(err)
	}
	if _, err = m.IncrementalWorker(ctx, "finish", r); err == nil {
		t.Fatal("stale completion accepted")
	}
	rows, err := m.IncrementalSchedules(ctx, actor)
	if err != nil || len(rows) != 1 || rows[0].VerifiedAt == nil || rows[0].LastBytes != 123 || rows[0].Status != "verified" {
		t.Fatal(rows, err)
	}
	change.Action = "run"
	change.Revision = 4
	if err = m.ChangeIncremental(ctx, actor, change); err != nil {
		t.Fatal(err)
	}
	setFlag(false)
	if rev, err = m.IncrementalWorker(ctx, "claim", r); err != nil || rev != 0 {
		t.Fatal("revoked grant", rev, err)
	}
	rows, err = m.IncrementalSchedules(ctx, actor)
	if err != nil || rows[0].Status != "blocked" || rows[0].Enabled {
		t.Fatal(rows, err)
	}
	setFlag(true)
	change.Revision = rows[0].Revision
	change.Action = "enable"
	if err = m.ChangeIncremental(ctx, actor, change); err != nil {
		t.Fatal(err)
	}
	setFlag(false)
	change.Revision++
	change.Action = "pause"
	if err = m.ChangeIncremental(ctx, actor, change); err != nil {
		t.Fatal(err)
	}

	setFlag(true)
	change.Action = "enable"
	change.Revision++
	if err = m.ChangeIncremental(ctx, actor, change); err != nil {
		t.Fatal(err)
	}
	r.Revision, err = m.IncrementalWorker(ctx, "claim", r)
	if err != nil || r.Revision == 0 {
		t.Fatal(r.Revision, err)
	}
	change.Action = "pause"
	change.Revision = r.Revision
	if err = m.ChangeIncremental(ctx, actor, change); err != nil {
		t.Fatal(err)
	}
	r.UsedSnapshots = 3
	if _, err = m.IncrementalWorker(ctx, "finish", r); err != nil {
		t.Fatal(err)
	}
	rows, err = m.IncrementalSchedules(ctx, actor)
	if err != nil || rows[0].Enabled || rows[0].NextAt != nil || rows[0].UsedSnapshots != 3 {
		t.Fatal(rows, err)
	}
	change.Action = "enable"
	change.Revision = rows[0].Revision
	if err = m.ChangeIncremental(ctx, actor, change); err == nil {
		t.Fatal("allowed full repository")
	}

	newProfile := r
	newProfile.RepositoryID = strings.Repeat("c", 32)
	newProfile.PreviousID = strings.Repeat("d", 32)
	if _, err = m.IncrementalWorker(ctx, "rotate", newProfile); err == nil {
		t.Fatal("stale rotation")
	}
	newProfile.PreviousID = r.RepositoryID
	if _, err = m.IncrementalWorker(ctx, "rotate", newProfile); err != nil {
		t.Fatal(err)
	}
	rows, err = m.IncrementalSchedules(ctx, actor)
	if err != nil || rows[0].Enabled || rows[0].UsedSnapshots != 0 || rows[0].VerifiedAt != nil {
		t.Fatal(rows, err)
	}
	if _, err = m.IncrementalWorker(ctx, "claim", r); err == nil {
		t.Fatal("previous profile was still active")
	}
}
