package workspace

import (
	"context"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/auth"
)

func TestActivityIsLimitedToOwnedSubscriptionsPostgres(t *testing.T) {
	db := subscriptionScopePostgres(t)
	if _, err := db.Exec(`
CREATE TABLE users(id bigint,email text,role text);
CREATE TABLE reseller_accounts(id bigint,login_user_id bigint);
CREATE TABLE customers(id bigint,login_user_id bigint,reseller_id bigint);
CREATE TABLE subscriptions(id bigint,customer_id bigint);
CREATE TABLE audit_events(id bigint,actor_user_id bigint,actor_label text,customer_id bigint,subscription_id bigint,action text,target_type text,target_id bigint,metadata jsonb NOT NULL DEFAULT '{}',created_at timestamptz DEFAULT now());
INSERT INTO users VALUES(1,'staff@host.test','admin'),(11,'owner@shop.test','client'),(22,'other@shop.test','client'),(100,'sales@reseller.test','reseller');
INSERT INTO reseller_accounts VALUES(5,100);
INSERT INTO customers VALUES(10,11,5),(20,22,NULL);
INSERT INTO subscriptions VALUES(42,10),(43,20);
INSERT INTO audit_events(id,actor_user_id,actor_label,subscription_id,action,target_type,metadata) VALUES
 (1,1,'staff@host.test',42,'subscription.plan_changed','subscription','{"secret":"internal"}'),
 (2,11,'owner@shop.test',42,'mailbox.created','mailbox','{}'),
 (3,22,'other@shop.test',43,'mailbox.created','mailbox','{}'),
 (4,1,'staff@host.test',NULL,'server.reboot','server','{}');`); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name         string
		user         auth.SessionUser
		subscription int64
		want         string
	}{
		{"admin sees everything", auth.SessionUser{ID: 1, Role: auth.RoleAdmin}, 0, "4:staff@host.test 3:other@shop.test 2:owner@shop.test 1:staff@host.test"},
		{"admin on one subscription", auth.SessionUser{ID: 1, Role: auth.RoleAdmin}, 42, "2:owner@shop.test 1:staff@host.test"},
		{"customer on their own", auth.SessionUser{ID: 11, Role: auth.RoleClient}, 42, "2:owner@shop.test 1:Your provider"},
		{"customer on someone else's", auth.SessionUser{ID: 11, Role: auth.RoleClient}, 43, ""},
		{"customer without a subscription", auth.SessionUser{ID: 11, Role: auth.RoleClient}, 0, ""},
		{"reseller on their customer", auth.SessionUser{ID: 100, Role: auth.RoleReseller}, 42, "2:owner@shop.test 1:Your provider"},
		{"reseller on another provider's", auth.SessionUser{ID: 100, Role: auth.RoleReseller}, 43, ""},
	} {
		events, err := NewStore(db).ListAudit(context.Background(), tc.user, tc.subscription, 50)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		var got []string
		for _, event := range events {
			got = append(got, string(rune('0'+event.ID))+":"+event.ActorEmail)
			if tc.user.Role != auth.RoleAdmin && strings.Contains(string(event.Metadata), "internal") {
				t.Errorf("%s: internal details were exposed", tc.name)
			}
		}
		if strings.Join(got, " ") != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, strings.Join(got, " "), tc.want)
		}
	}
}
