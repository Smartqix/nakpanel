package panelhttp

import (
	"testing"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/store"
	"github.com/nakroteck/nakpanel/internal/testutil/operationsdb"
)

func TestSessionBrandFollowsActiveReseller(t *testing.T) {
	db := operationsdb.New(t)
	_, err := db.Exec(`INSERT INTO users(email,password_hash,role) VALUES
    ('owner@brand.test','fixture','reseller'),('buyer@brand.test','fixture','client'),('admin@brand.test','fixture','admin');
    INSERT INTO reseller_accounts(login_user_id,email,panel_brand) SELECT id,email,'Owner' FROM users WHERE email='owner@brand.test';
    INSERT INTO reseller_subscriptions(reseller_id,reseller_plan_id,status) SELECT r.id,p.id,'active' FROM reseller_accounts r CROSS JOIN reseller_plans p WHERE r.email='owner@brand.test' ORDER BY p.id LIMIT 1;
    UPDATE customers SET login_user_id=(SELECT id FROM users WHERE email='buyer@brand.test'),reseller_id=(SELECT id FROM reseller_accounts WHERE email='owner@brand.test'),status='active' WHERE id=1;
    INSERT INTO sessions(token_hash,user_id,expires_at,ip_address,user_agent) SELECT email,id,now()+interval '1 hour','127.0.0.1','fixture' FROM users WHERE email LIKE '%@brand.test'`)
	if err != nil {
		t.Fatal(err)
	}
	check := func(name, want string) {
		t.Helper()
		row, err := store.New(db).GetSessionUser(t.Context(), store.GetSessionUserParams{TokenHash: name + "@brand.test", ExpiresAt: time.Now()})
		if err != nil || row.PanelBrand != want {
			t.Fatalf("%s got %q, want %q, error %v", name, row.PanelBrand, want, err)
		}
	}
	check("admin", "")
	check("owner", "Owner")
	check("buyer", "Owner")
	if _, err = db.Exec("UPDATE reseller_accounts SET status='suspended' WHERE email='owner@brand.test'"); err != nil {
		t.Fatal(err)
	}
	check("buyer", "")
}
