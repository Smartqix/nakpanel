package maintenance

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/nakroteck/nakpanel/internal/testutil/removaldb"
)

func execWebsiteCheckSQL(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func websiteCheckRecord(t *testing.T, db *sql.DB, siteID int64) (string, time.Time, sql.NullTime) {
	t.Helper()
	var domain string
	var attempt time.Time
	var success sql.NullTime
	if err := db.QueryRow(`SELECT domain,last_attempted_at,last_successful_at FROM site_website_checks WHERE site_id=$1`, siteID).Scan(&domain, &attempt, &success); err != nil {
		t.Fatal(err)
	}
	return domain, attempt, success
}

func TestWebsiteCheckSelectsEligibleSitesAndRetainsLastSuccess(t *testing.T) {
	db := removaldb.New(t, "")
	first := removaldb.Site(t, db, 1, "first.test", nil)
	second := removaldb.Site(t, db, 1, "second.test", nil)
	disabled := removaldb.Site(t, db, 1, "suspended.test", nil)
	removing := removaldb.Site(t, db, 1, "removing.test", nil)
	removaldb.Site(t, db, 1, "no-certificate.test", nil)
	execWebsiteCheckSQL(t, db, `UPDATE sites SET tls_status='active' WHERE id IN ($1,$2,$3,$4)`, first, second, disabled, removing)
	execWebsiteCheckSQL(t, db, `UPDATE sites SET desired_status='suspended' WHERE id=$1`, disabled)
	execWebsiteCheckSQL(t, db, `UPDATE sites SET removal_state='queued' WHERE id=$1`, removing)
	worker := NewWebsiteCheckWorker(db)
	sweep := func(wanted []string, responding string) {
		t.Helper()
		var mu sync.Mutex
		var called []string
		worker.check = func(_ context.Context, domain string) error {
			mu.Lock()
			called = append(called, domain)
			mu.Unlock()
			if domain != responding {
				return errors.New("HTTPS unavailable")
			}
			return nil
		}
		if err := worker.Work(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
		slices.Sort(called)
		if !slices.Equal(called, wanted) {
			t.Fatalf("probed %v, want %v", called, wanted)
		}
	}
	sweep([]string{"first.test", "second.test"}, "first.test")
	_, firstAttempt, firstSuccess := websiteCheckRecord(t, db, first)
	_, secondAttempt, secondSuccess := websiteCheckRecord(t, db, second)
	if !firstSuccess.Valid || firstSuccess.Time.Before(firstAttempt) || secondSuccess.Valid {
		t.Fatalf("initial receipts: first=%v second=%v", firstSuccess, secondSuccess)
	}
	sweep(nil, "")
	execWebsiteCheckSQL(t, db, `UPDATE site_website_checks SET last_attempted_at=now()-interval '6 minutes' WHERE site_id=$1`, first)
	sweep([]string{"first.test"}, "")
	_, _, retained := websiteCheckRecord(t, db, first)
	_, unrelatedAttempt, unrelatedSuccess := websiteCheckRecord(t, db, second)
	if !retained.Valid || !retained.Time.Equal(firstSuccess.Time) || !unrelatedAttempt.Equal(secondAttempt) || unrelatedSuccess.Valid {
		t.Fatal("failed retry changed a successful receipt or another site's record")
	}
	execWebsiteCheckSQL(t, db, `UPDATE sites SET domain='renamed.test' WHERE id=$1`, first)
	sweep([]string{"renamed.test"}, "")
	domain, _, renamedSuccess := websiteCheckRecord(t, db, first)
	if domain != "renamed.test" || renamedSuccess.Valid {
		t.Fatalf("rename retained the previous hostname's success: %s %v", domain, renamedSuccess)
	}
}

func TestWebsiteCheckFencesStaleHTTPSResults(t *testing.T) {
	for _, scenario := range []string{"renamed site", "suspended subscription", "newer failed attempt"} {
		t.Run(scenario, func(t *testing.T) {
			db := removaldb.New(t, "")
			id := removaldb.Site(t, db, 1, "in-flight.test", nil)
			execWebsiteCheckSQL(t, db, `UPDATE sites SET tls_status='active' WHERE id=$1`, id)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			entered, release := make(chan struct{}), make(chan struct{})
			worker := NewWebsiteCheckWorker(db)
			worker.check = func(ctx context.Context, _ string) error {
				close(entered)
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-release:
					return nil
				}
			}
			done := make(chan error, 1)
			go func() { done <- worker.Work(ctx, nil) }()
			select {
			case <-entered:
			case err := <-done:
				t.Fatalf("check ended before HTTPS probe: %v", err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			switch scenario {
			case "renamed site":
				execWebsiteCheckSQL(t, db, `UPDATE sites SET domain='changed.test' WHERE id=$1`, id)
			case "suspended subscription":
				execWebsiteCheckSQL(t, db, `UPDATE subscriptions SET status='suspended' WHERE id=1`)
			case "newer failed attempt":
				execWebsiteCheckSQL(t, db, `UPDATE site_website_checks SET last_attempted_at=now()-interval '6 minutes' WHERE site_id=$1`, id)
				newer := NewWebsiteCheckWorker(db)
				calls := 0
				newer.check = func(context.Context, string) error { calls++; return errors.New("failed") }
				if err := newer.Work(ctx, nil); err != nil || calls != 1 {
					t.Fatalf("replacement attempt: calls=%d err=%v", calls, err)
				}
			}
			close(release)
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			_, _, success := websiteCheckRecord(t, db, id)
			if success.Valid {
				t.Fatalf("stale HTTPS result credited a success: %v", success.Time)
			}
		})
	}
}
