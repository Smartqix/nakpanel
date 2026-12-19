package quota

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/mailrules"
)

func TestMailboxRulesOwnershipPolicyAndRecovery(t *testing.T) {
	f := newSubdomainMailFixture(t)
	id := f.enable(t, 1, f.child)
	box := f.mailbox(t, 1, id)
	if _, err := f.db.Exec("UPDATE mail_domains SET effective_enabled=true,convergence_status='in_sync' WHERE id=$1", id); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	var triggered int
	var fail bool
	password := "subdomain-mail-fixture-password"
	send := func(ctx context.Context, b int64, addr, pw string, settings mailrules.Settings) error {
		if addr != "hello@shop.example.test" || b != box || pw != password {
			t.Fatal("wrong Stalwart target")
		}
		triggered++
		if fail {
			return mailrules.ErrService
		}
		return nil
	}
	save := func(sub, site, rev int64, pw string, settings mailrules.Settings) error {
		return f.store.updateMailboxRules(ctx, sub, site, box, rev, pw, settings, send)
	}
	rule := mailrules.Settings{Forward: "qa@remote.test"}
	if save(2, f.foreign, 0, password, rule) == nil || save(1, f.parent, 0, password, rule) == nil {
		t.Fatal("cross-site or foreign rules accepted")
	}
	if err := save(1, f.child, 0, password, mailrules.Settings{Reply: "Away"}); !errors.Is(err, mailrules.ErrUnavailable) {
		t.Fatalf("autoresponder plan bypass: %v", err)
	}
	if err := save(1, f.child, 0, "wrong", rule); err != mailrules.ErrPassword || triggered != 0 {
		t.Fatalf("invalid or unauthorized request: %v, calls %d", err, triggered)
	}
	if err := save(1, f.child, 0, password, rule); err != nil {
		t.Fatal(err)
	}
	if err := save(1, f.child, 0, password, rule); err != mailrules.ErrStale {
		t.Fatalf("stale save: %v", err)
	}
	if _, err := f.db.Exec("UPDATE mailboxes SET local_part='changed' WHERE id=$1", box); err == nil {
		t.Fatal("renaming active mailbox succeeded")
	}
	if err := f.store.DeleteMailDomain(ctx, 1, id); err == nil {
		t.Fatal("domain marked for deletion")
	}
	if _, err := f.db.Exec("DELETE FROM mail_domains WHERE id=$1", id); err == nil {
		t.Fatal("mailbox cascade succeeded")
	}
	fail = true
	if err := save(1, f.child, 1, password, mailrules.Settings{}); err != mailrules.ErrService {
		t.Fatalf("interrupted: %v", err)
	}
	info, err := f.store.ReadMailboxRules(ctx, 1, f.child, box)
	if err != nil || !info.Pending || info.Revision != 2 {
		t.Fatalf("lost pending update: %+v %v", info, err)
	}
	if err := f.store.DeleteMailbox(ctx, 1, box); err == nil {
		t.Fatal("pending address was released")
	}
	fail = false
	if err := save(1, f.child, 2, password, mailrules.Settings{}); err != nil {
		t.Fatal(err)
	}
	if err := f.store.DeleteMailbox(ctx, 1, box); err != nil {
		t.Fatal(err)
	}
}

func TestMailboxRulesDoNotLockConvergingDomain(t *testing.T) {
	f := newSubdomainMailFixture(t)
	id := f.enable(t, 1, f.child)
	box := f.mailbox(t, 1, id)
	if _, err := f.db.Exec("UPDATE mail_domains SET effective_enabled=true,convergence_status='in_sync' WHERE id=$1", id); err != nil {
		t.Fatal(err)
	}
	// A convergence UPDATE locks the domain before the mutation gate trigger
	// takes the subscription advisory lock. Simulate the point before that trigger.
	worker, err := f.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer worker.Rollback()
	if _, err = worker.Exec("SELECT id FROM mail_domains WHERE id=$1 FOR NO KEY UPDATE", id); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := f.store.ReadMailboxRules(ctx, 1, f.child, box); err != nil {
		t.Fatal("rule lookup waited on the domain worker", err)
	}
	err = f.store.updateMailboxRules(ctx, 1, f.child, box, 0, "subdomain-mail-fixture-password", mailrules.Settings{Forward: "test@shop.example.test"}, func(context.Context, int64, string, string, mailrules.Settings) error { return nil })
	if err != nil {
		t.Fatal("rule change waited on the domain worker", err)
	}
}
