package readiness

import (
	"strings"
	"testing"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/operations"
	"github.com/nakroteck/nakpanel/internal/testutil/removaldb"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestGuestChecks(t *testing.T) {
	db := removaldb.New(t, "")
	ctx := t.Context()
	now := time.Now().UTC()
	siteID := removaldb.Site(t, db, 1, "review.test", nil)
	if _, err := db.Exec(`INSERT INTO wordpress_instances(subscription_id,site_id,installed_version,plugins,observed_state,checksum_status,last_scanned_at) VALUES(1,$1,'6.0.1','[{"slug":"sample","version":"1.0"}]','healthy','valid',now())`, siteID); err != nil {
		t.Fatal(err)
	}
	check := func(name, expect string) {
		t.Helper()
		report, err := Inspect(ctx, db, nil, false)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range report.Checks {
			if c.Name == name {
				if c.Label != expect {
					t.Fatalf("%s got %+v", name, c)
				}
				return
			}
		}
		t.Fatal(name)
	}
	check("Remote server backups", "Not scheduled")
	check("Website certificates", "Check needed")
	check("External monitoring", "Untested")
	if err := Record(ctx, db, "monitor", "probe", "run-1", true, now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	check("External monitoring", "Stale")
	if err := Record(ctx, db, "monitor", "probe", "run-2", false, now); err != nil {
		t.Fatal(err)
	}
	check("External monitoring", "Failed")
	if Record(ctx, db, "monitor", "probe", "run-3", true, now.Add(-time.Minute)) == nil || Record(ctx, db, "monitor", "probe", "run-3", true, now.Add(time.Hour)) == nil || Record(ctx, db, "not-a-check", "probe", "run-4", true, now) == nil {
		t.Fatal("untrusted or delayed evidence accepted")
	}
	check("review.test · WordPress", "Missing feed")
	feed := `{"published":"` + now.Format(time.RFC3339) + `","entries":[{"kind":"plugin","slug":"sample","version":"1.0","reference":"test-1","severity":"high"}]}`
	if err := Import(ctx, db, strings.NewReader(feed)); err != nil {
		t.Fatal(err)
	}
	check("review.test · WordPress", "Advisory")
	if Import(ctx, db, strings.NewReader(feed)) == nil {
		t.Fatal("replayed feed")
	}
	if _, err := db.Exec("UPDATE wordpress_instances SET plugins='[]' WHERE site_id=$1", siteID); err != nil {
		t.Fatal(err)
	}
	check("review.test · WordPress", "Reviewed")
	if _, err := db.Exec(`WITH d AS (INSERT INTO server_backup_destinations(name,kind) VALUES('fixture','s3') RETURNING id) INSERT INTO server_backups(destination_id,status,scheduled,verified_at,completed_at) SELECT id,'active',true,now(),now() FROM d`); err != nil {
		t.Fatal(err)
	}
	check("Remote server backups", "Check coverage")
	if _, err := db.Exec(`UPDATE server_backups SET manifest='{"mail_included":true}'`); err != nil {
		t.Fatal(err)
	}
	check("Remote server backups", "Verified")
	for _, update := range []string{
		`UPDATE server_backup_destinations SET include_mail_data=false`,
		`UPDATE server_backup_destinations SET include_mail_data=true; UPDATE server_backups SET verified_at=now()+interval '1 hour'`,
		`UPDATE server_backups SET verified_at=NULL`,
		`UPDATE server_backups SET verified_at=now(); INSERT INTO server_backups(destination_id,status,scheduled,verified_at,completed_at,manifest) SELECT id,'active',true,now(),now(),'{"mail_included":false}' FROM server_backup_destinations`,
	} {
		if _, err := db.Exec(update); err != nil {
			t.Fatal(err)
		}
		check("Remote server backups", "Check coverage")
	}
	if _, err := db.Exec(`UPDATE server_backups SET manifest='{"mail_included":true}'`); err != nil {
		t.Fatal(err)
	}
	check("Remote server backups", "Verified")
	if _, err := db.Exec("UPDATE server_backups SET completed_at=now()-interval '2 days'"); err != nil {
		t.Fatal(err)
	}
	check("Remote server backups", "Check coverage")
}
func TestStoragePressure(t *testing.T) {
	now := time.Now()
	inv := &types.ServerInventory{CheckedAt: now, Filesystems: []types.FilesystemState{{Mountpoint: "/", TotalBytes: 100, AvailableBytes: 40, TotalInodes: 100, AvailableInodes: 10}}}
	r := Report{At: now}
	r.capacity(inv, true)
	r.capacity(inv, false)
	if r.Attention != 1 || r.Reviewed != 0 || r.Checks[0].Label != "Low space" || r.Checks[1].Label != "Unavailable" {
		t.Fatal(r)
	}
}

func TestStagingRecord(t *testing.T) {
	db := removaldb.New(t, "")
	src := removaldb.Site(t, db, 1, "source.test", nil)
	dst := removaldb.Site(t, db, 1, "stage.test", nil)
	var copyID int64
	if err := db.QueryRow(`INSERT INTO staging_operations(source_site_id,target_site_id,direction,include_database,status,finished_at) VALUES($1,$2,'copy_to_staging',true,'succeeded',now()-interval '1 hour') RETURNING id`, src, dst).Scan(&copyID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO wordpress_instances(subscription_id,site_id,plugins,observed_state,convergence_status,checksum_status,last_scanned_at) VALUES(1,$1,'[{"slug":"sample","version":"2.0","status":"active"}]','healthy','in_sync','valid',now())`, dst); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	report := func(version string, pass bool, at time.Time) error {
		return RecordStage(t.Context(), db, copyID, "plugin", "sample", version, "operator", "build-1", pass, at, now.Add(time.Hour))
	}
	if report("3.0", true, now) == nil {
		t.Fatal("unverified target approved")
	}
	if err := report("2.0", true, now); err != nil {
		t.Fatal(err)
	}
	if err := report("2.0", false, now.Add(time.Microsecond)); err != nil {
		t.Fatal(err)
	}
	if report("2.0", true, now) == nil {
		t.Fatal("previous pass overrode failure")
	}
}

func TestCriticalIncidentsFollowCurrentSites(t *testing.T) {
	db := removaldb.New(t, "")
	ctx := t.Context()
	site := removaldb.Site(t, db, 1, "incident.test", nil)
	store := operations.NewStore(db)
	add := func(id int64, key string) {
		_, err := store.ObserveIssue(ctx, operations.Observation{
			EventKey: key, Resource: operations.Resource{Kind: operations.ResourceSite, ID: id},
			Kind: "backup", Condition: "daily", Severity: "critical", Title: "Backup is overdue",
			Summary: "No verified fresh archive", IntentRevision: 3, ObservedAt: time.Now().UTC(),
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	expect := func(want string) {
		t.Helper()
		report, err := Inspect(ctx, db, nil, false)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range report.Checks {
			if c.Name == "Critical incidents" {
				if c.Label != want {
					t.Fatalf("want %s, got %+v", want, c)
				}
				return
			}
		}
		t.Fatal("missing incident count")
	}
	add(site+10000, "removed-site")
	expect("Passed")
	add(site, "live-site")
	expect("Check needed")
	for _, status := range []string{"cancelled", "active"} {
		if _, err := db.Exec("UPDATE subscriptions SET status=$1 WHERE id=1", status); err != nil {
			t.Fatal(err)
		}
		if status == "cancelled" {
			expect("Passed")
		} else {
			expect("Check needed")
		}
	}
}
