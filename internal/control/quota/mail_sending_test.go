package quota

import (
	"sync"
	"sync/atomic"
	"testing"

	"github.com/nakroteck/nakpanel/internal/testutil/removaldb"
)

func TestSMTPRecipientBudgetPostgres(t *testing.T) {
	db := removaldb.New(t, "")
	var accessSafe bool
	if err := db.QueryRow(`SELECT NOT EXISTS(
    SELECT FROM pg_proc p CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) acl
    WHERE p.oid='nakpanel_reserve_mail_recipient(text)'::regprocedure AND acl.grantee=0
) AND NOT EXISTS(
    SELECT FROM pg_roles WHERE rolname='stalwart_directory' AND (
       NOT has_function_privilege(oid,'nakpanel_reserve_mail_recipient(text)','EXECUTE')
       OR has_table_privilege(oid,'mail_sending','UPDATE')
    )
)`).Scan(&accessSafe); err != nil || !accessSafe {
		t.Fatalf("unsafe SMTP function grants, err=%v", err)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	for name, sub := range map[string]int64{"one.test": 1, "other.test": 2, "two.test": 1} {
		id := removaldb.Site(t, db, sub, name, nil)
		exec("INSERT INTO mail_domains(subscription_id,site_id,domain,enabled,effective_enabled) SELECT subscription_id,id,domain,true,true FROM sites WHERE id=$1", id)
		exec("INSERT INTO mailboxes(mail_domain_id,local_part,password_hash,enabled) SELECT id,'test','fixture',true FROM mail_domains WHERE site_id=$1", id)
	}
	exec(`UPDATE subscription_entitlements SET hosting_policy='{"mail":{"external_recipients_per_hour":3}}'`)
	allowed := func(address string) bool {
		var ok bool
		if err := db.QueryRow("SELECT nakpanel_reserve_mail_recipient($1)", address).Scan(&ok); err != nil {
			t.Error(err)
		}
		return ok
	}
	exec(`INSERT INTO mailboxes(mail_domain_id,local_part,password_hash,enabled)
 SELECT id,'two','fixture',true FROM mail_domains WHERE domain='one.test'`)
	exec(`UPDATE subscription_entitlements SET hosting_policy='{"mail":{"external_recipients_per_hour":10,"domain_recipients_per_hour":2,"mailbox_recipients_per_hour":1}}'`)
	if !allowed("test@one.test") || allowed("TEST@one.test") || !allowed("two@one.test") || !allowed("test@two.test") {
		t.Fatal("mailbox isolation or cap failed")
	}
	exec(`UPDATE subscription_entitlements SET hosting_policy='{"mail":{"external_recipients_per_hour":10,"domain_recipients_per_hour":2}}'`)
	if allowed("two@one.test") {
		t.Fatal("domain cap failed after policy change")
	}
	exec(`UPDATE mail_recipient_usage SET window_start=window_start-interval '1 hour'`)
	exec(`UPDATE mail_sending SET window_start=window_start-interval '1 hour'`)
	exec(`UPDATE subscription_entitlements SET hosting_policy='{"mail":{"external_recipients_per_hour":3,"domain_recipients_per_hour":3}}'`)
	var count atomic.Int32
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			if allowed([]string{"test@one.test", "test@two.test"}[i%2]) {
				count.Add(1)
			}
		})
	}
	wg.Wait()
	if count.Load() != 3 || !allowed("test@other.test") || allowed("missing@one.test") {
		t.Fatalf("customer isolation or atomic limit failed, accepted %d", count.Load())
	}
	var refused int
	if err := db.QueryRow("SELECT refused FROM mail_sending WHERE customer_id=(SELECT customer_id FROM subscriptions WHERE id=1)").Scan(&refused); err != nil || refused != 9 {
		t.Fatalf("refused=%d err=%v", refused, err)
	}
	store := NewSQLStore(db)
	statuses, err := store.MailSending(t.Context())
	if err != nil || len(statuses) != 2 || statuses[0].Refused != 9 || statuses[0].Limit != 3 || statuses[0].Accepted != 3 {
		t.Fatalf("bad status %+v err=%v", statuses, err)
	}
	owner := statuses[0].CustomerID
	if err := store.SetMailSendingPaused(t.Context(), 1, owner, true); err != nil {
		t.Fatal(err)
	}
	exec("UPDATE mail_sending SET window_start=window_start-interval '1 hour'")
	if allowed("test@one.test") {
		t.Fatal("pause did not persist across hour boundary")
	}
	if !allowed("test@other.test") {
		t.Fatal("pause crossed customer boundaries")
	}
	if err := store.SetMailSendingPaused(t.Context(), 1, owner, false); err != nil {
		t.Fatal(err)
	}
	var audits int
	if err := db.QueryRow("SELECT count(*) FROM audit_events WHERE action='mail.sending_changed' AND customer_id=$1 AND actor_user_id=1", owner).Scan(&audits); err != nil || audits != 2 {
		t.Fatalf("audits %d err=%v", audits, err)
	}
	if !allowed("TEST@ONE.TEST") {
		t.Fatal("hour did not reset")
	}
	exec("UPDATE mail_domains SET effective_enabled=false WHERE domain='one.test'")
	if allowed("test@one.test") {
		t.Fatal("disabled mailbox retained relay access")
	}
}
