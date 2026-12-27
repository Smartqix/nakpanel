package provisioningapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/nakroteck/nakpanel/internal/control/provision"
	controlquota "github.com/nakroteck/nakpanel/internal/control/quota"
	"github.com/nakroteck/nakpanel/internal/testutil/removaldb"
	"github.com/nakroteck/nakpanel/internal/types"
)

type mailProbe struct{ domains []string }

func (a *mailProbe) ConfigureMail(_ context.Context, req types.ConfigureMailReq) (types.Response, error) {
	result := types.ConfigureMailResult{ConfigPath: "/etc/stalwart/config.toml"}
	a.domains = nil
	for _, domain := range req.Domains {
		a.domains = append(a.domains, domain.Domain)
		result.DKIM = append(result.DKIM, types.MailDomainDKIM{Domain: domain.Domain, Selector: "nak1", Record: "v=DKIM1; p=key"})
	}
	raw, _ := json.Marshal(result)
	return types.Response{OK: true, Data: raw}, nil
}

func mustExec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

// confirmedDeletion presses "Delete subscription" for a subscription.
func confirmedDeletion(t *testing.T, db *sql.DB, store *controlquota.SQLStore, id int64) {
	t.Helper()
	contents, err := store.SubscriptionContents(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	var name string
	if err := db.QueryRow(`SELECT name FROM subscriptions WHERE id=$1`, id).Scan(&name); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteSubscription(context.Background(), types.DeleteSubscriptionReq{SubscriptionID: id, Fingerprint: contents.Fingerprint(), Confirmation: name}); err != nil {
		t.Fatal(err)
	}
}

// siblingSubscription gives the same customer a second subscription with its
// own website and mail.
func siblingSubscription(t *testing.T, db *sql.DB, store *controlquota.SQLStore) int64 {
	t.Helper()
	var customerID, planID int64
	if err := db.QueryRow(`SELECT customer_id,plan_id FROM subscriptions WHERE id=1`).Scan(&customerID, &planID); err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, `UPDATE plans SET is_active=true WHERE id=$1`, planID)
	created, err := store.CreateSubscription(context.Background(), types.CreateSubscriptionReq{CustomerID: customerID, PlanID: planID, SubscriptionName: "Second hosting", Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	siteID := removaldb.Site(t, db, created.ID, "second.example", nil)
	mustExec(t, db, `INSERT INTO mail_domains(subscription_id,site_id,domain,enabled) VALUES($1,$2,'second.example',true)`, created.ID, siteID)
	return created.ID
}

func addServices(t *testing.T, db *sql.DB, siteID int64) {
	t.Helper()
	mustExec(t, db, `INSERT INTO mail_domains(subscription_id,site_id,domain,enabled,effective_enabled) VALUES(1,$1,'studio.example',true,true)`, siteID)
	mustExec(t, db, `INSERT INTO mailboxes(mail_domain_id,local_part,autoresponder) SELECT id,'Hello','{"enabled":true,"text":"Away"}'::jsonb FROM mail_domains WHERE domain='studio.example'`)
	mustExec(t, db, `INSERT INTO dns_zones(owner_user_id,site_id,domain,address,serial,template_revision,mode) SELECT owner_user_id,id,domain,'192.0.2.10',1,(SELECT active_revision_id FROM dns_template_state),'primary' FROM sites WHERE id=$1`, siteID)
	mustExec(t, db, `INSERT INTO webmail_hosts(owner_user_id,site_id,hostname) SELECT owner_user_id,id,'webmail.studio.example' FROM sites WHERE id=$1`, siteID)
	mustExec(t, db, `INSERT INTO databases(owner_user_id,engine,db_name,db_user,subscription_id,customer_id,site_id) SELECT owner_user_id,'mariadb','np_1_app','np_1_user',subscription_id,customer_id,id FROM sites WHERE id=$1`, siteID)
}

func TestADeletionDoesNotHoldUpOtherSubscriptions(t *testing.T) {
	db, queue, store, id, siteID := deletionFixture(t)
	ctx := context.Background()
	sibling := siblingSubscription(t, db, store)
	addServices(t, db, siteID)
	mustExec(t, db, `INSERT INTO ftp_accounts(subscription_id,site_id,name,password_hash) VALUES(1,$1,'studio','$6$hash')`, siteID)
	mustExec(t, db, `UPDATE subscription_system_accounts SET convergence_status='pending',migration_status='complete' WHERE subscription_id=$1`, id)
	mustExec(t, db, `UPDATE backups SET status='deleting' WHERE subscription_id=$1`, id)
	confirmedDeletion(t, db, store, id)

	var closed bool
	if err := db.QueryRow(`SELECT NOT effective_enabled FROM mail_domains WHERE subscription_id=$1`, id).Scan(&closed); err != nil || !closed {
		t.Fatalf("mailboxes of a deleted subscription still accept sign-ins: %v %v", closed, err)
	}
	mail := &mailProbe{}
	worker := provision.NewConfigureMailWorker(db, mail)
	worker.SetRiverClient(queue)
	if err := worker.Work(ctx, &river.Job[controlquota.ConfigureMailArgs]{JobRow: &rivertype.JobRow{ID: 1}, Args: controlquota.NewConfigureMailArgs()}); err != nil {
		t.Fatalf("one deletion stopped mail for everyone: %v", err)
	}
	if !slices.Equal(mail.domains, []string{"second.example"}) {
		t.Fatalf("mail was set up for %v", mail.domains)
	}
	var customerID, planID int64
	if err := db.QueryRow(`SELECT customer_id,plan_id FROM subscriptions WHERE id=$1`, sibling).Scan(&customerID, &planID); err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"suspended", "active"} {
		if err := store.SetSubscriptionStatus(ctx, sibling, status); err != nil {
			t.Fatalf("the other subscription could not become %s: %v", status, err)
		}
		if err := store.SetCustomerStatus(ctx, customerID, status); err != nil {
			t.Fatalf("the customer could not become %s: %v", status, err)
		}
	}
	if err := store.SyncPlan(ctx, planID); err != nil {
		t.Fatalf("a plan change was reported as failed: %v", err)
	}
	var falseAlarm bool
	if err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM audit_events WHERE action='plan.sync_failed') OR EXISTS(SELECT 1 FROM river_job WHERE kind='converge_subscription' AND (args->>'subscription_id')::bigint=$1 AND state='available' AND created_at>(SELECT deletion_requested_at FROM subscriptions WHERE id=$1))`, id).Scan(&falseAlarm); err != nil || falseAlarm {
		t.Fatalf("work was queued or reported for the subscription that is going away: %v %v", falseAlarm, err)
	}
}

func TestDeletingASubscriptionTellsTheServerAboutEveryService(t *testing.T) {
	db, queue, store, id, siteID := deletionFixture(t)
	ctx := context.Background()
	addServices(t, db, siteID)
	confirmedDeletion(t, db, store, id)
	agent := &teardownProbe{}
	worker := NewDeleteSubscriptionWorker(db, agent)
	worker.SetRiverClient(queue)
	if err := worker.Work(ctx, &river.Job[controlquota.DeleteSubscriptionArgs]{JobRow: &rivertype.JobRow{ID: 1}, Args: controlquota.DeleteSubscriptionArgs{SubscriptionID: id}}); err != nil {
		t.Fatal(err)
	}
	got := agent.snapshot
	if !slices.Equal(got.MailDomains, []string{"studio.example"}) || !slices.Equal(got.Mailboxes, []string{"hello@studio.example"}) ||
		!slices.Equal(got.WebmailHosts, []string{"webmail.studio.example"}) || !slices.Equal(got.DNSZones, []string{"studio.example"}) ||
		len(got.Databases) != 1 || got.Databases[0].Name != "np_1_app" || got.Databases[0].Principal != "np_1_user" || got.Databases[0].ID <= 0 {
		t.Fatalf("the server would keep something: %+v", got)
	}
	var remaining int
	if err := db.QueryRow(`SELECT (SELECT count(*) FROM subscriptions WHERE id=$1)+(SELECT count(*) FROM mailboxes)+(SELECT count(*) FROM dns_zones)+(SELECT count(*) FROM webmail_hosts)`, id).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("%d records remain: %v", remaining, err)
	}
}

func TestAStoppedDeletionCanContinue(t *testing.T) {
	db, _, store, id, _ := deletionFixture(t)
	ctx := context.Background()
	wantInputError(t, store.RetrySubscriptionDeletion(ctx, id), "", "Nobody has deleted")
	confirmedDeletion(t, db, store, id)
	if contents, err := store.SubscriptionContents(ctx, id); err != nil || !contents.Deleting || contents.Stopped {
		t.Fatalf("a running deletion looks stopped: %+v %v", contents, err)
	}
	mustExec(t, db, `UPDATE river_job SET state='discarded',finalized_at=now(),attempt=max_attempts,attempted_at=now() WHERE kind='delete_subscription'`)
	if contents, err := store.SubscriptionContents(ctx, id); err != nil || !contents.Stopped {
		t.Fatalf("nobody can see that the deletion stopped: %+v %v", contents, err)
	}
	for range 2 {
		if err := store.RetrySubscriptionDeletion(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	var queued int
	if err := db.QueryRow(`SELECT count(*) FROM river_job WHERE kind='delete_subscription' AND state='available'`).Scan(&queued); err != nil || queued != 1 {
		t.Fatalf("%d deletions are waiting, want 1: %v", queued, err)
	}
}

func TestADeletionWaitsForWhatWouldBreakADomain(t *testing.T) {
	db, _, store, id, siteID := deletionFixture(t)
	ctx := context.Background()
	addServices(t, db, siteID)
	mustExec(t, db, `UPDATE dns_zones SET dnssec_enabled=true WHERE site_id=$1`, siteID)
	contents, err := store.SubscriptionContents(ctx, id)
	if err != nil || len(contents.Blocked) != 1 || !strings.Contains(contents.Blocked[0], "DNSSEC") {
		t.Fatalf("contents=%+v err=%v", contents, err)
	}
	var name string
	if err := db.QueryRow(`SELECT name FROM subscriptions WHERE id=$1`, id).Scan(&name); err != nil {
		t.Fatal(err)
	}
	wantInputError(t, store.DeleteSubscription(ctx, types.DeleteSubscriptionReq{SubscriptionID: id, Fingerprint: contents.Fingerprint(), Confirmation: name}), "", "DNSSEC")
	var requested sql.NullTime
	if err := db.QueryRow(`SELECT deletion_requested_at FROM subscriptions WHERE id=$1`, id).Scan(&requested); err != nil || requested.Valid {
		t.Fatalf("the refused deletion started: %v %v", requested, err)
	}
}

func TestSubscriptionDeletionPreservesSharedBackupArchive(t *testing.T) {
	db, queue, store, id, _ := deletionFixture(t)
	sibling := siblingSubscription(t, db, store)
	mustExec(t, db, `INSERT INTO backups(owner_user_id,customer_id,subscription_id,site_id,target_kind,target_name,status,archive_path,checksum_sha256,size_bytes)
 SELECT owner_user_id,customer_id,subscription_id,id,'site',domain,'active','/var/lib/nakpanel/backups/studio.example-1.tar.gz',repeat('a',64),4096 FROM sites WHERE subscription_id=$1`, sibling)
	confirmedDeletion(t, db, store, id)
	agent := &teardownProbe{}
	worker := NewDeleteSubscriptionWorker(db, agent)
	worker.SetRiverClient(queue)
	if err := worker.Work(context.Background(), &river.Job[controlquota.DeleteSubscriptionArgs]{Args: controlquota.DeleteSubscriptionArgs{SubscriptionID: id}}); err != nil {
		t.Fatal(err)
	}
	if len(agent.archives) != 0 {
		t.Fatalf("removed archive still needed by another subscription: %v", agent.archives)
	}
	var remaining int
	if err := db.QueryRow("SELECT count(*) FROM backups WHERE subscription_id=$1", sibling).Scan(&remaining); err != nil || remaining != 1 {
		t.Fatalf("sibling backups=%d err=%v", remaining, err)
	}
}
