package provisioningapi

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverdatabasesql"
	"github.com/riverqueue/river/rivermigrate"
	"github.com/riverqueue/river/rivertype"

	"github.com/nakroteck/nakpanel/internal/control/operations"
	controlquota "github.com/nakroteck/nakpanel/internal/control/quota"
	"github.com/nakroteck/nakpanel/internal/testutil/operationsdb"
	"github.com/nakroteck/nakpanel/internal/testutil/removaldb"
	"github.com/nakroteck/nakpanel/internal/types"
)

type teardownProbe struct {
	snapshot types.TeardownSubscriptionReq
	calls    int
	archives []string
	err      error
}

func (a *teardownProbe) TeardownSubscription(_ context.Context, req types.TeardownSubscriptionReq) error {
	a.calls++
	a.snapshot = req
	return a.err
}

func (a *teardownProbe) DeleteBackup(_ context.Context, req types.DeleteBackupReq) (types.Response, error) {
	a.archives = append(a.archives, req.ArchivePath)
	return types.Response{OK: true}, nil
}

func (a *teardownProbe) EnsureFTPS(context.Context, types.EnsureFTPSReq) (types.EnsureFTPSResult, error) {
	return types.EnsureFTPSResult{}, nil
}

func wantInputError(t *testing.T, err error, field, text string) {
	t.Helper()
	var input *types.InputError
	if !errors.As(err, &input) || input.Field != field || !strings.Contains(input.Message, text) {
		t.Fatalf("got %v, want a %q problem that says %q", err, field, text)
	}
}

func deletionFixture(t *testing.T) (*sql.DB, *river.Client[*sql.Tx], *controlquota.SQLStore, int64, int64) {
	t.Helper()
	db := operationsdb.New(t)
	ctx := context.Background()
	driver := riverdatabasesql.New(db)
	migrator, err := rivermigrate.New(driver, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrator.Migrate(ctx, rivermigrate.DirectionUp, nil); err != nil {
		t.Fatal(err)
	}
	if err := operations.InstallRecorder(ctx, db); err != nil {
		t.Fatal(err)
	}
	queue, err := river.NewClient(driver, &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	siteID := removaldb.Site(t, db, 1, "studio.example", nil)
	if _, err := db.Exec(`INSERT INTO backups(owner_user_id,customer_id,subscription_id,site_id,target_kind,target_name,status,archive_path,checksum_sha256,size_bytes)
 SELECT owner_user_id,customer_id,subscription_id,id,'site',domain,'active','/var/lib/nakpanel/backups/studio.example-1.tar.gz',repeat('a',64),4096 FROM sites WHERE id=$1`, siteID); err != nil {
		t.Fatal(err)
	}
	return db, queue, controlquota.NewSQLStore(db, queue), 1, siteID
}

func TestDeletingASubscriptionNeedsTheReviewedListAndName(t *testing.T) {
	db, _, store, id, _ := deletionFixture(t)
	ctx := context.Background()
	contents, err := store.SubscriptionContents(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(contents.Websites) != 1 || contents.Websites[0] != "studio.example" || contents.Backups != 1 || contents.BackupBytes != 4096 || contents.Managed {
		t.Fatalf("unexpected contents: %+v", contents)
	}
	var name string
	if err := db.QueryRow(`SELECT name FROM subscriptions WHERE id=$1`, id).Scan(&name); err != nil {
		t.Fatal(err)
	}
	req := types.DeleteSubscriptionReq{SubscriptionID: id, Fingerprint: contents.Fingerprint(), Confirmation: "something else"}
	wantInputError(t, store.DeleteSubscription(ctx, req), "confirmation", name)
	req.Confirmation = name
	if _, err := db.Exec(`DELETE FROM backups WHERE subscription_id=$1`, id); err != nil {
		t.Fatal(err)
	}
	wantInputError(t, store.DeleteSubscription(ctx, req), "", "changed after you opened")
	if _, err := db.Exec(`INSERT INTO billing_accounts(subscription_id,public_id,external_ref) VALUES($1,'acc_12345678901234567890','billing-test')`, id); err != nil {
		t.Fatal(err)
	}
	wantInputError(t, store.DeleteSubscription(ctx, req), "", "billing system")
	var untouched bool
	if err := db.QueryRow(`SELECT status='active' AND deletion_requested_at IS NULL AND NOT EXISTS(SELECT 1 FROM river_job WHERE kind='delete_subscription') FROM subscriptions WHERE id=$1`, id).Scan(&untouched); err != nil || !untouched {
		t.Fatalf("a refused deletion changed the subscription: %v %v", untouched, err)
	}
}

func TestDeletingASubscriptionRemovesItFromTheServerAndThePanel(t *testing.T) {
	db, queue, store, id, siteID := deletionFixture(t)
	ctx := context.Background()
	contents, err := store.SubscriptionContents(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	var name string
	var customerID, planID int64
	if err := db.QueryRow(`SELECT name,customer_id,plan_id FROM subscriptions WHERE id=$1`, id).Scan(&name, &customerID, &planID); err != nil {
		t.Fatal(err)
	}
	wantInputError(t, store.DeleteCustomer(ctx, customerID, "any"), "", "still has subscriptions")
	if err := store.DeleteSubscription(ctx, types.DeleteSubscriptionReq{SubscriptionID: id, Fingerprint: contents.Fingerprint(), Confirmation: name}); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteSubscription(ctx, types.DeleteSubscriptionReq{SubscriptionID: id, Fingerprint: contents.Fingerprint(), Confirmation: name}); !errors.Is(err, controlquota.ErrSubscriptionTerminating) {
		t.Fatalf("a second deletion was accepted: %v", err)
	}
	if err := store.SetSubscriptionStatus(ctx, id, "active"); err == nil {
		t.Fatal("a subscription that is being deleted was activated again")
	}
	if _, err := db.Exec(`UPDATE sites SET desired_php_version='8.5' WHERE id=$1`, siteID); err == nil || !strings.Contains(err.Error(), "subscription deletion has started") {
		t.Fatalf("the database accepted a website change during deletion: %v", err)
	}
	summaries, err := store.ListSubscriptionSummaries(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, summary := range summaries {
		if summary.ID == id && !summary.Deleting {
			t.Fatal("the list does not show that the subscription is being deleted")
		}
	}

	agent := &teardownProbe{err: errors.New("agent stopped")}
	worker := NewDeleteSubscriptionWorker(db, agent)
	worker.SetRiverClient(queue)
	job := &river.Job[controlquota.DeleteSubscriptionArgs]{JobRow: &rivertype.JobRow{ID: 1}, Args: controlquota.DeleteSubscriptionArgs{SubscriptionID: id}}
	if err := worker.Work(ctx, job); err == nil {
		t.Fatal("a failed server teardown was reported as done")
	}
	if len(agent.archives) != 0 {
		t.Fatalf("removed backups before the server teardown succeeded: %v", agent.archives)
	}
	var remaining int
	if err := db.QueryRow(`SELECT (SELECT count(*) FROM subscriptions WHERE id=$1)+(SELECT count(*) FROM sites WHERE subscription_id=$1)`, id).Scan(&remaining); err != nil || remaining != 2 {
		t.Fatalf("a failed teardown removed panel records: %d %v", remaining, err)
	}
	agent.err = nil
	if err := worker.Work(ctx, job); err != nil {
		t.Fatal(err)
	}
	if len(agent.snapshot.Domains) != 1 || agent.snapshot.Domains[0] != "studio.example" || len(agent.archives) == 0 {
		t.Fatalf("the server was not told what to remove: %+v %v", agent.snapshot, agent.archives)
	}
	if err := db.QueryRow(`SELECT (SELECT count(*) FROM subscriptions WHERE id=$1)+(SELECT count(*) FROM sites WHERE id=$2)+(SELECT count(*) FROM backups WHERE site_id=$2)`, id, siteID).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("records remain after deletion: %d %v", remaining, err)
	}
	var kept bool
	if err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM customers WHERE id=$1) AND EXISTS(SELECT 1 FROM audit_events WHERE action='subscription.deleted' AND target_id=$2 AND metadata->>'name'=$3)`, customerID, id, name).Scan(&kept); err != nil || !kept {
		t.Fatalf("the customer or the history is gone: %v %v", kept, err)
	}
	if err := worker.Work(ctx, job); err != nil {
		t.Fatalf("repeating a finished deletion failed: %v", err)
	}
}

// Without its system account nobody knows which files to erase. Saying "done"
// would leave the subscription marked as being deleted forever.
func TestDeletingASubscriptionWithoutAnAccountIsNotReportedAsDone(t *testing.T) {
	db, queue, store, id, _ := deletionFixture(t)
	ctx := context.Background()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for _, query := range []string{
		`SELECT set_config('nakpanel.account_teardown','on',true)`,
		`UPDATE subscriptions SET primary_site_id=NULL`,
		`DELETE FROM backups`, `DELETE FROM sites`, `DELETE FROM subscription_system_accounts`,
	} {
		if _, err := tx.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	contents, err := store.SubscriptionContents(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	var name string
	if err := db.QueryRow(`SELECT name FROM subscriptions WHERE id=$1`, id).Scan(&name); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteSubscription(ctx, types.DeleteSubscriptionReq{SubscriptionID: id, Fingerprint: contents.Fingerprint(), Confirmation: name}); err != nil {
		t.Fatal(err)
	}
	agent := &teardownProbe{}
	worker := NewDeleteSubscriptionWorker(db, agent)
	worker.SetRiverClient(queue)
	err = worker.Work(ctx, &river.Job[controlquota.DeleteSubscriptionArgs]{JobRow: &rivertype.JobRow{ID: 1}, Args: controlquota.DeleteSubscriptionArgs{SubscriptionID: id}})
	if err == nil || !strings.Contains(err.Error(), "no system account") || agent.calls != 0 {
		t.Fatalf("got %v after %d server calls", err, agent.calls)
	}
}

func TestCustomerCanBeCorrectedAndDeleted(t *testing.T) {
	db := operationsdb.New(t)
	ctx := context.Background()
	store := controlquota.NewSQLStore(db)
	customer, err := store.CreateCustomer(ctx, types.CreateCustomerReq{Email: "old@example.test", DisplayName: "Old", EnableLogin: true, Password: "A-long-test-password-1"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := store.CreateCustomer(ctx, types.CreateCustomerReq{Email: "other@example.test"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.UpdateCustomer(ctx, types.UpdateCustomerReq{CustomerID: customer.ID, Email: "OTHER@example.test"})
	wantInputError(t, err, "email", "already uses")
	_, err = store.UpdateCustomer(ctx, types.UpdateCustomerReq{CustomerID: other.ID, Email: "old@example.test"})
	wantInputError(t, err, "email", "already uses")
	_, err = store.UpdateCustomer(ctx, types.UpdateCustomerReq{CustomerID: customer.ID, Email: "not an address"})
	wantInputError(t, err, "email", "complete email")
	updated, err := store.UpdateCustomer(ctx, types.UpdateCustomerReq{CustomerID: customer.ID, Email: " New@Example.test ", DisplayName: "New name", Company: "New company", Notes: "Prefers email"})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Email != "new@example.test" || updated.DisplayName != "New name" || updated.Company != "New company" || updated.Notes != "Prefers email" {
		t.Fatalf("details were not saved: %+v", updated)
	}
	var login string
	if err := db.QueryRow(`SELECT email FROM users WHERE id=$1`, customer.LoginUserID).Scan(&login); err != nil || login != "new@example.test" {
		t.Fatalf("the sign-in address did not follow: %q %v", login, err)
	}

	wantInputError(t, store.DeleteCustomer(ctx, customer.ID, "old@example.test"), "confirmation", "new@example.test")
	if _, err := db.Exec(`INSERT INTO audit_events(actor_user_id,actor_label,action,target_type,target_id) VALUES($1,'new@example.test','session.signed_in','user',$1)`, customer.LoginUserID); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteCustomer(ctx, customer.ID, "new@example.test"); err != nil {
		t.Fatal(err)
	}
	var email, hash string
	err = db.QueryRow(`SELECT email,password_hash FROM users WHERE id=$1`, customer.LoginUserID).Scan(&email, &hash)
	if !errors.Is(err, sql.ErrNoRows) && (err != nil || !strings.HasSuffix(email, "@deleted.invalid") || strings.HasPrefix(hash, "$")) {
		t.Fatalf("the sign-in still works or keeps the address: %q %v", email, err)
	}
	var history int
	if err := db.QueryRow(`SELECT count(*) FROM audit_events WHERE action='session.signed_in'`).Scan(&history); err != nil || history != 1 {
		t.Fatalf("the history was lost: %d %v", history, err)
	}
	if _, err := store.CreateCustomer(ctx, types.CreateCustomerReq{Email: "new@example.test"}); err != nil {
		t.Fatalf("the address cannot be used again: %v", err)
	}
}
