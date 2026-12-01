package workspace

import (
	"context"
	"testing"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/store"
	"github.com/nakroteck/nakpanel/internal/testutil/removaldb"
)

func TestWebsiteCheckVisibilityPostgres(t *testing.T) {
	db := removaldb.New(t, "")
	own := removaldb.Site(t, db, 2, "own.test", nil)
	foreign := removaldb.Site(t, db, 1, "foreign.test", nil)
	stamp := time.Date(2026, 11, 22, 18, 30, 0, 0, time.UTC)
	if _, err := db.Exec(`INSERT INTO site_website_checks(site_id,domain,last_attempted_at,last_successful_at)
		VALUES ($1,'own.test',$3,$3), ($2,'previous-hostname.test',$3,$3)`, own, foreign, stamp); err != nil {
		t.Fatal(err)
	}

	sites, err := store.New(db).ListSites(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var sawOwn, sawForeign bool
	for _, item := range sites {
		switch item.ID {
		case own:
			sawOwn = item.LastSuccessfulWebsiteCheck.Valid && item.LastSuccessfulWebsiteCheck.Time.Equal(stamp)
		case foreign:
			sawForeign = !item.LastSuccessfulWebsiteCheck.Valid
		}
	}
	if !sawOwn || !sawForeign {
		t.Fatalf("admin timestamp mapping: own=%v foreign host with stale check=%v", sawOwn, sawForeign)
	}
	customerSites, err := NewStore(db).ListSitesForUser(context.Background(), 2)
	if err != nil {
		t.Fatal(err)
	}
	sawOwn = false
	for _, item := range customerSites {
		if item.ID == foreign {
			t.Fatal("foreign site visible in customer inventory")
		}
		if item.ID == own {
			sawOwn = item.LastSuccessfulWebsiteCheck.Valid && item.LastSuccessfulWebsiteCheck.Time.Equal(stamp)
		}
	}
	if !sawOwn {
		t.Fatal("missing customer website timestamp")
	}
}
