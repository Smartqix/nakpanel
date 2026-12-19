package quota

import (
	"context"
	"errors"
	"testing"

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
