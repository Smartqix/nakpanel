package maintenance

import (
	"context"
	"testing"

	"github.com/nakroteck/nakpanel/internal/testutil/removaldb"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverdatabasesql"
)

func TestRenewalSweepRecoversOnlyRecentRequestedInitialSSL(t *testing.T) {
	db, _, _ := confirmedBackupFixture(t)
	client, err := river.NewClient(riverdatabasesql.New(db), &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	id := removaldb.Site(t, db, 1, "initial-ssl.test", nil)
	rotationExec(t, db, `UPDATE subscription_entitlements SET allow_tls=true WHERE subscription_id=1`)
	rotationExec(t, db, `UPDATE sites SET tls_issuer='acme', tls_status='failed', ssl_setup_requested=true, tls_auto_renew=true WHERE id=$1`, id)
	check := func(want bool) {
		t.Helper()
		var eligible bool
		if err := db.QueryRow("SELECT EXISTS(SELECT 1 "+renewalCandidates+" AND site.id=$1)", id).Scan(&eligible); err != nil || eligible != want {
			t.Fatalf("eligible=%t want=%t err=%v", eligible, want, err)
		}
	}
	check(true)
	for _, change := range []string{"tls_auto_renew=false", "ssl_setup_requested=false", "tls_issuer='custom'", "created_at=now()-interval '8 days'", "desired_status='suspended'"} {
		rotationExec(t, db, "UPDATE sites SET "+change+" WHERE id=$1", id)
		check(false)
		rotationExec(t, db, `UPDATE sites SET tls_auto_renew=true,ssl_setup_requested=true,tls_issuer='acme',created_at=now(),desired_status='active' WHERE id=$1`, id)
	}
	service := NewService(db, client, nil)
	for range 2 {
		if err := service.queueRenewal(context.Background(), id, 1); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err = db.QueryRow(`SELECT count(*) FROM river_job WHERE kind='issue_cert' AND args->>'after_provisioning'='true' AND args->>'automated'='true'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("queued=%d err=%v", n, err)
	}
}
