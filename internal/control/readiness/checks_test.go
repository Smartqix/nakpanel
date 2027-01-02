package readiness

import (
	"strings"
	"testing"
	"time"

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
