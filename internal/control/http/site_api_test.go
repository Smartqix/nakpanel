package panelhttp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/control/sitehook"
	"github.com/nakroteck/nakpanel/internal/control/workspace"
	"github.com/nakroteck/nakpanel/internal/testutil/removaldb"
	"github.com/nakroteck/nakpanel/internal/types"
)

func siteAPIFixture(t *testing.T) (int64, ServerOptions) {
	db := removaldb.New(t, "")
	id := removaldb.Site(t, db, 2, "owned.test", nil)
	if _, err := db.Exec("INSERT INTO mail_domains(subscription_id,site_id,domain) VALUES(2,$1,'owned.test')", id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO users(id,email,password_hash,role) VALUES(910,'reseller@test.invalid','fixture','reseller');
INSERT INTO reseller_accounts(id,login_user_id,email) VALUES(910,910,'reseller@test.invalid');
INSERT INTO reseller_subscriptions(reseller_id,reseller_plan_id,status) SELECT 910,id,'active' FROM reseller_plans ORDER BY id LIMIT 1;
UPDATE customers SET reseller_id=910 WHERE id=(SELECT customer_id FROM subscriptions WHERE id=2)`); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "hooks.json")
	entry := fmt.Sprintf(`[{"url":"https://monitor.invalid/secret-path","secret_hex":"%s","site_id":%d,"domain":"owned.test","client_user_id":2}]`, strings.Repeat("ab", 32), id)
	if err := os.WriteFile(path, []byte(entry), 0600); err != nil {
		t.Fatal(err)
	}
	reader := &fakeDashboardReader{data: dashboard.Data{
		Sites:         []dashboard.Site{{ID: id, Domain: "owned.test", Status: "active", DesiredStatus: "active", PHPVersion: "8.4", CustomerID: 2, SubscriptionID: 2}},
		Customers:     []types.Customer{{ID: 2, DisplayName: "Fixture Owner", Email: "owner@example.test"}},
		Subscriptions: []types.SubscriptionSummary{{ID: 2, CustomerID: 2, Status: "active", SubscriptionName: "Shared hosting", CustomerName: "Fixture Owner"}},
	}}
	return id, ServerOptions{Workspace: workspace.NewStore(db), SiteHook: sitehook.New(db, path), Phase6Manager: &fakePhase6Manager{}, DashboardReader: reader}
}

func TestSiteAPIFlowPostgres(t *testing.T) {
	id, opts := siteAPIFixture(t)
	h, s := newTestHandlerWithOptions(t, auth.RoleAdmin, opts)
	s.tokenHash = auth.TokenHash("session")
	s.expiresAt = time.Date(2026, 7, 8, 0, 0, 0, 0, time.UTC)
	call := func(method, path, body string, csrf bool, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, "https://panel.test"+path, strings.NewReader(body))
		if strings.HasPrefix(path, "/api/") {
			r.Header.Set("Accept", "application/json")
			r.Header.Set("Content-Type", "application/json")
		} else if body != "" {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		r.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "session"})
		if csrf {
			r.Header.Set("X-Nakpanel-CSRF", csrfToken(r))
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		raw := rec.Body.String()
		if rec.Code != want || strings.Contains(raw, "secret-path") || strings.Contains(raw, strings.Repeat("ab", 32)) {
			t.Fatalf("%s %s got %d want %d: %.150s", method, path, rec.Code, want, raw)
		}
		if strings.HasPrefix(path, "/api/") && want == 200 && (!json.Valid(rec.Body.Bytes()) || !strings.Contains(rec.Header().Get("Cache-Control"), "no-store")) {
			t.Fatal("missing private JSON")
		}
		return raw
	}
	base := fmt.Sprintf("/api/workspace/sites/%d/", id)
	page := fmt.Sprintf("/sites/%d/api", id)
	raw := call("GET", page, "", false, 200)
	for _, part := range []string{base + "status", base + "limits", "Save delivery settings", "monitor.invalid"} {
		if !strings.Contains(raw, part) {
			t.Fatal("missing", part)
		}
	}
	for _, name := range []string{"limits", "mail", "cron", "backups", "status"} {
		call("GET", base+name, "", false, 200)
		call("GET", base+name+"?site_id=1", "", false, 400)
	}
	const request = `{"confirm_domain":"owned.test"}`
	call("POST", base+"backups", request, false, 403)
	call("POST", base+"backups", request+"{}", true, 400)
	call("POST", base+"backups", `{"confirm_domain":"owned.test","subscription_id":1}`, true, 400)
	call("POST", base+"backups", `{"confirm_domain":"wrong.test"}`, true, 409)
	mgr := opts.Phase6Manager.(*fakePhase6Manager)
	if mgr.backupReq.SiteID != 0 {
		t.Fatal("queued without approval")
	}
	call("POST", base+"backups", request, true, 202)
	if mgr.backupReq.SiteID != id || mgr.backupReq.SubscriptionID != 2 || mgr.backupReq.Domain != "owned.test" {
		t.Fatal("backup not site scoped")
	}
	var hook sitehook.Settings
	if err := json.Unmarshal([]byte(call("GET", base+"webhook", "", false, 200)), &hook); err != nil || hook.State != "paused" {
		t.Fatal("bad webhook", err)
	}
	hook.Enabled = true
	hook.Topics = []string{"tls", "backup"}
	body, _ := json.Marshal(hook.Preferences)
	call("POST", base+"webhook", string(body), false, 403)
	call("POST", base+"webhook", strings.Replace(string(body), "tls", "other", 1), true, 400)
	call("POST", base+"webhook", string(body), true, 200)
	call("POST", base+"webhook", string(body), true, 409)
	if err := json.Unmarshal([]byte(call("GET", base+"webhook", "", false, 200)), &hook); err != nil || hook.State != "pending" || hook.Revision != 1 {
		t.Fatal("preferences not persisted", err)
	}
	form := url.Values{"binding": {hook.Binding}, "revision": {strconv.FormatInt(hook.Revision, 10)}, "action": {"save"}}
	call("POST", page+"/webhook", form.Encode(), true, 303)
	call("POST", page+"/webhook", form.Encode(), true, 303) // stale form redirects to the refreshed controls
	if err := json.Unmarshal([]byte(call("GET", base+"webhook", "", false, 200)), &hook); err != nil || hook.Enabled || hook.Revision != 2 {
		t.Fatal("pause failed", err)
	}
	s.user.Role = auth.RoleReseller
	s.user.ID = 910
	call("GET", base+"limits", "", false, 200)
	call("GET", base+"webhook", "", false, 404)
	s.user.Role = auth.RoleClient
	s.user.ID = 2
	call("GET", base+"webhook", "", false, 404)
	call("POST", base+"webhook", string(body), true, 404)
	call("POST", page+"/webhook", form.Encode(), true, 404)
	if page := call("GET", page, "", false, 200); strings.Contains(page, "monitor.invalid") || strings.Contains(page, "Save delivery settings") {
		t.Fatal("client received admin controls")
	}
	s.user.ID = 1
	for _, name := range []string{"limits", "mail", "cron", "backups"} {
		call("GET", base+name, "", false, 404)
	}
	call("POST", base+"backups", request, true, 404)
}
