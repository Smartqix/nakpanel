package panelhttp

import (
	"fmt"
	"github.com/nakroteck/nakpanel/internal/control/auth"
	"net/http"
	"net/http/httptest"
	"strings"

	"testing"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/store"
	"github.com/nakroteck/nakpanel/internal/testutil/operationsdb"
)

func TestSessionBrandFollowsActiveReseller(t *testing.T) {
	db := operationsdb.New(t)
	_, err := db.Exec(`INSERT INTO users(email,password_hash,role) VALUES
    ('owner@brand.test','fixture','reseller'),('buyer@brand.test','fixture','client'),('admin@brand.test','fixture','admin');
    INSERT INTO reseller_accounts(login_user_id,email,panel_brand,panel_theme) SELECT id,email,'Owner','ocean' FROM users WHERE email='owner@brand.test';
    INSERT INTO reseller_subscriptions(reseller_id,reseller_plan_id,status) SELECT r.id,p.id,'active' FROM reseller_accounts r CROSS JOIN reseller_plans p WHERE r.email='owner@brand.test' ORDER BY p.id LIMIT 1;
    UPDATE customers SET login_user_id=(SELECT id FROM users WHERE email='buyer@brand.test'),reseller_id=(SELECT id FROM reseller_accounts WHERE email='owner@brand.test'),status='active' WHERE id=1;
    INSERT INTO sessions(token_hash,user_id,expires_at,ip_address,user_agent) SELECT email,id,now()+interval '1 hour','127.0.0.1','fixture' FROM users WHERE email LIKE '%@brand.test'`)
	if err != nil {
		t.Fatal(err)
	}
	check := func(name, want string) {
		t.Helper()
		row, err := store.New(db).GetSessionUser(t.Context(), store.GetSessionUserParams{TokenHash: name + "@brand.test", ExpiresAt: time.Now()})
		theme := "default"
		if want != "" {
			theme = "ocean"
		}
		if err != nil || row.PanelBrand != want || row.PanelTheme != theme {
			t.Fatalf("%s got %q %q, want %q %q, error %v", name, row.PanelBrand, row.PanelTheme, want, theme, err)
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

func TestPanelThemeOnlyAdminCanSaveAndConflictsDoNotOverwrite(t *testing.T) {
	db := operationsdb.New(t)
	var id int64
	if err := db.QueryRow(`WITH account AS (
 INSERT INTO users(email,password_hash,role) VALUES('color@brand.test','fixture','reseller') RETURNING id,email)
 INSERT INTO reseller_accounts(login_user_id,email) SELECT id,email FROM account RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		role   auth.Role
		theme  string
		status int
	}{
		{auth.RoleReseller, "plum", 403},
		{auth.RoleClient, "plum", 403},
		{auth.RoleAdmin, "url%28x%29", 400},
		{auth.RoleAdmin, "ocean&theme=plum", 400},
		{auth.RoleAdmin, "ocean", 303},
		{auth.RoleAdmin, "plum", 409},
	} {
		srv, cookie := newTestOperationsStreamServer(t, tc.role, nil)
		srv.securityDB = db
		req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("https://panel.test/resellers/%d/branding", id), strings.NewReader("brand=Studio&previous=&previous_theme=default&theme="+tc.theme))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		addAuthenticatedCookie(req, cookie)
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Fatalf("role=%s theme=%s got %d, %s", tc.role, tc.theme, rec.Code, rec.Body.String())
		}
	}
	var brand, theme string
	if err := db.QueryRow("SELECT panel_brand,panel_theme FROM reseller_accounts WHERE id=$1", id).Scan(&brand, &theme); err != nil || brand != "Studio" || theme != "ocean" {
		t.Fatalf("saved %q/%q err=%v", brand, theme, err)
	}
	if _, err := db.Exec("UPDATE reseller_accounts SET panel_theme='custom' WHERE id=$1", id); err == nil {
		t.Fatal("arbitrary theme allowed")
	}
}
