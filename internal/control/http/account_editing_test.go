package panelhttp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/types"
)

// fakeAccountEditor adds customer editing and deletion to the quota fake.
type fakeAccountEditor struct {
	fakeQuotaManager
	contents     types.SubscriptionContents
	updated      types.UpdateCustomerReq
	deleted      types.DeleteSubscriptionReq
	customer     int64
	confirmation string
	retried      []int64
	err          error
}

func (f *fakeAccountEditor) UpdateCustomer(_ context.Context, _ auth.SessionUser, req types.UpdateCustomerReq) (types.Customer, error) {
	f.updated = req
	return types.Customer{ID: req.CustomerID}, f.err
}

func (f *fakeAccountEditor) DeleteCustomer(_ context.Context, _ auth.SessionUser, id int64, confirmation string) error {
	f.customer, f.confirmation = id, confirmation
	return f.err
}

func (f *fakeAccountEditor) RetrySubscriptionDeletion(_ context.Context, _ auth.SessionUser, id int64) error {
	f.retried = append(f.retried, id)
	return f.err
}

func (f *fakeAccountEditor) SubscriptionContents(context.Context, auth.SessionUser, int64) (types.SubscriptionContents, error) {
	return f.contents, f.err
}

func (f *fakeAccountEditor) DeleteSubscription(_ context.Context, _ auth.SessionUser, req types.DeleteSubscriptionReq) error {
	f.deleted = req
	return f.err
}

func accountEditingData() dashboard.Data {
	return dashboard.Data{
		Customers:     []types.Customer{{ID: 88, Email: "ada@example.test", DisplayName: "Ada", Status: "active", LoginUserID: 2, Notes: "Pays in June"}},
		Subscriptions: []types.SubscriptionSummary{{ID: 20, CustomerID: 88, CustomerUserID: 2, CustomerName: "Ada", CustomerEmail: "ada@example.test", SubscriptionName: "Main hosting", PlanID: 10, PlanName: "Starter", Status: "active"}},
	}
}

func signedInClient(t *testing.T, role auth.Role, options ServerOptions) func(method, path string, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	handler, _ := newTestHandlerWithOptions(t, role, options)
	name := string(role)
	email, password := name+"@nakpanel.test", "Nakpanel"+strings.ToUpper(name[:1])+name[1:]+"!2026"
	cookie := login(t, handler, email, password)
	return func(method, path string, form url.Values) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "https://panel.test"+path, strings.NewReader(form.Encode()))
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("X-Nakpanel-Fragment", "main") // The panel's own forms post this way.
		}
		addAuthenticatedCookie(req, cookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
}

func TestCustomerCanBeCorrectedAndDeleted(t *testing.T) {
	editor := &fakeAccountEditor{}
	send := signedInClient(t, auth.RoleAdmin, ServerOptions{DashboardReader: &fakeDashboardReader{data: accountEditingData()}, QuotaManager: editor})
	page := send(http.MethodGet, "/customers/88", nil).Body.String()
	for _, want := range []string{`id="customer-edit-dialog"`, `action="/customers/88"`, "Pays in June", "/subscriptions/20?tab=delete"} {
		if !strings.Contains(page, want) {
			t.Errorf("customer page is missing %q", want)
		}
	}
	if strings.Contains(page, `action="/customers/88/delete"`) {
		t.Error("a customer who still has hosting must not get a delete button")
	}
	rec := send(http.MethodPost, "/customers/88", url.Values{"customer_email": {"new@example.test"}, "customer_name": {"Ada L"}, "company": {"Lovelace"}, "notes": {"Pays in July"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/customers/88?notice=customer-saved" {
		t.Fatalf("edit: status %d, location %q", rec.Code, rec.Header().Get("Location"))
	}
	if want := (types.UpdateCustomerReq{CustomerID: 88, Email: "new@example.test", DisplayName: "Ada L", Company: "Lovelace", Notes: "Pays in July"}); editor.updated != want {
		t.Fatalf("edit saved %+v", editor.updated)
	}
	rec = send(http.MethodPost, "/customers/88/delete", url.Values{"confirmation": {"ada@example.test"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/customers?notice=customer-deleted" || editor.customer != 88 || editor.confirmation != "ada@example.test" {
		t.Fatalf("delete: status %d, location %q, customer %d", rec.Code, rec.Header().Get("Location"), editor.customer)
	}
	editor.err = &types.InputError{Field: "customer_email", Message: "Another account already uses this email address."}
	if rec = send(http.MethodPost, "/customers/88", url.Values{"customer_email": {"taken@example.test"}}); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Another account already uses this email address.") {
		t.Fatalf("a refused edit must say why, got %d", rec.Code)
	}
}

func TestSubscriptionDeletionShowsItsContentsFirst(t *testing.T) {
	contents := types.SubscriptionContents{Websites: []string{"ada.test"}, Databases: []string{"ada_shop"}, Mailboxes: []string{"hello@ada.test"}, Backups: 2, BackupBytes: 2048}
	editor := &fakeAccountEditor{contents: contents}
	send := signedInClient(t, auth.RoleAdmin, ServerOptions{DashboardReader: &fakeDashboardReader{data: accountEditingData()}, QuotaManager: editor})
	page := send(http.MethodGet, "/subscriptions/20?tab=delete", nil).Body.String()
	for _, want := range []string{"This cannot be undone.", "ada.test", "ada_shop", "hello@ada.test", "2 backups", "What stays", contents.Fingerprint(), `action="/subscriptions/20/delete"`} {
		if !strings.Contains(page, want) {
			t.Errorf("deletion page is missing %q", want)
		}
	}
	rec := send(http.MethodPost, "/subscriptions/20/delete", url.Values{"contents": {contents.Fingerprint()}, "confirmation": {" Main hosting "}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/subscriptions?notice=subscription-deleting" {
		t.Fatalf("status %d, location %q", rec.Code, rec.Header().Get("Location"))
	}
	if want := (types.DeleteSubscriptionReq{SubscriptionID: 20, Fingerprint: contents.Fingerprint(), Confirmation: "Main hosting"}); editor.deleted != want {
		t.Fatalf("deleted %+v", editor.deleted)
	}
	editor.err = errors.New("database is unavailable")
	if body := send(http.MethodGet, "/subscriptions/20?tab=delete", nil).Body.String(); strings.Contains(body, `action="/subscriptions/20/delete"`) {
		t.Error("deletion is offered although the contents could not be read")
	}
}

func TestClientsCannotEditOrDeleteAccounts(t *testing.T) {
	editor := &fakeAccountEditor{contents: types.SubscriptionContents{Websites: []string{"ada.test"}}}
	send := signedInClient(t, auth.RoleClient, ServerOptions{DashboardReader: &fakeDashboardReader{data: accountEditingData()}, QuotaManager: editor})
	for _, path := range []string{"/customers/88", "/customers/88/delete", "/subscriptions/20/delete"} {
		if rec := send(http.MethodPost, path, url.Values{"confirmation": {"Main hosting"}}); rec.Code != http.StatusForbidden {
			t.Errorf("POST %s = %d, want 403", path, rec.Code)
		}
	}
	if editor.customer != 0 || editor.deleted.SubscriptionID != 0 || editor.updated.CustomerID != 0 {
		t.Fatal("a client's request reached the account editor")
	}
	if body := send(http.MethodGet, "/subscriptions/20?tab=delete", nil).Body.String(); strings.Contains(body, "Delete subscription") {
		t.Error("a client sees the deletion page")
	}
}

func bulkSiteData() dashboard.Data {
	return dashboard.Data{
		Sites: []dashboard.Site{
			{ID: 7, Domain: "one.test", CustomerID: 88, SubscriptionID: 20, Status: "active", DesiredStatus: "active", PHPVersion: "8.4"},
			{ID: 8, Domain: "two.test", CustomerID: 88, SubscriptionID: 20, Status: "active", DesiredStatus: "active", PHPVersion: "8.4"},
		},
		Subscriptions: []types.SubscriptionSummary{{ID: 20, CustomerID: 88, SubscriptionName: "Main hosting", Status: "active"}},
	}
}

func TestBulkWebsiteActionsKeepEachWebsitesOwnRules(t *testing.T) {
	domains := &bulkDomainManager{refuse: map[int64]error{8: &types.InputError{Message: "PHP 8.5 is not in the plan."}}}
	send := signedInClient(t, auth.RoleClient, ServerOptions{DashboardReader: &fakeDashboardReader{data: bulkSiteData()}, DomainManager: domains, Phase6Manager: &fakePhase6Manager{}})

	rec := send(http.MethodPost, "/sites/bulk", url.Values{"site_id": {"7", "8"}, "action": {"php"}, "php_version": {"8.5"}})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "1 of 2 websites changed. Not changed: two.test: PHP 8.5 is not in the plan.") {
		t.Fatalf("partial result = %d %s", rec.Code, rec.Body.String())
	}
	if len(domains.saved) != 2 || domains.saved[0].DesiredPHPVersion != "8.5" || !domains.saved[0].PreserveStatus || !domains.saved[0].PreserveHTTPSRedirect {
		t.Fatalf("saved %+v", domains.saved)
	}
	domains.refuse, domains.saved = nil, nil
	rec = send(http.MethodPost, "/sites/bulk", url.Values{"site_id": {"7", "8"}, "action": {"suspended"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/sites?notice=sites-updating" || len(domains.saved) != 2 || domains.saved[1].DesiredStatus != "suspended" {
		t.Fatalf("suspend = %d %q %+v", rec.Code, rec.Header().Get("Location"), domains.saved)
	}
	if rec = send(http.MethodPost, "/sites/bulk", url.Values{"site_id": {"7"}, "action": {"backup"}}); rec.Header().Get("Location") != "/sites?notice=sites-backing-up" {
		t.Fatalf("backup = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	domains.saved = nil
	for name, form := range map[string]url.Values{
		"another customer's website": {"site_id": {"99"}, "action": {"suspended"}},
		"one of several is gone":     {"site_id": {"7", "99"}, "action": {"suspended"}},
		"nothing selected":           {"action": {"suspended"}},
		"no PHP version":             {"site_id": {"7"}, "action": {"php"}},
		"unknown action":             {"site_id": {"7"}, "action": {"delete"}},
	} {
		if rec = send(http.MethodPost, "/sites/bulk", form); rec.Code < 400 || len(domains.saved) != 0 {
			t.Errorf("%s: status %d, saved %d", name, rec.Code, len(domains.saved))
		}
	}
	if rec = send(http.MethodPost, "/sites/bulk", url.Values{"site_id": {"99"}, "action": {"suspended"}}); !strings.Contains(rec.Body.String(), "no longer in this list, so nothing was changed") {
		t.Errorf("a website the person cannot see must look missing: %s", rec.Body.String())
	}
}

type bulkDomainManager struct {
	fakeDomainManager
	refuse map[int64]error
	saved  []types.UpdateSiteSettingsReq
}

func (m *bulkDomainManager) UpdateSiteSettings(_ context.Context, _ auth.SessionUser, req types.UpdateSiteSettingsReq) error {
	m.saved = append(m.saved, req)
	return m.refuse[req.SiteID]
}

func TestSubscriptionDeletionStates(t *testing.T) {
	const deleteForm, retryForm = `action="/subscriptions/20/delete"`, `action="/subscriptions/20/delete/retry"`
	for _, tc := range []struct {
		name      string
		contents  types.SubscriptionContents
		deleting  bool
		want      []string
		mustNotBe []string
	}{
		{"blocked", types.SubscriptionContents{Blocked: []string{"DNSSEC is on for a domain."}}, false, []string{"This subscription cannot be deleted yet.", "DNSSEC is on for a domain."}, []string{deleteForm, retryForm}},
		{"ended by billing", types.SubscriptionContents{Managed: true, Ended: true}, false, []string{"Your billing system ended this subscription"}, []string{deleteForm, retryForm, "Cancel it there"}},
		{"managed by billing", types.SubscriptionContents{Managed: true}, false, []string{"Cancel it there"}, []string{deleteForm, retryForm}},
		{"being deleted", types.SubscriptionContents{Deleting: true}, true, []string{"This subscription is being deleted."}, []string{deleteForm, retryForm}},
		{"stopped", types.SubscriptionContents{Deleting: true, Stopped: true}, true, []string{"stopped before it finished", "Continue deleting", retryForm}, []string{deleteForm + ">"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := accountEditingData()
			data.Subscriptions[0].Deleting = tc.deleting
			send := signedInClient(t, auth.RoleAdmin, ServerOptions{DashboardReader: &fakeDashboardReader{data: data}, QuotaManager: &fakeAccountEditor{contents: tc.contents}})
			page := send(http.MethodGet, "/subscriptions/20?tab=delete", nil).Body.String()
			for _, want := range tc.want {
				if !strings.Contains(page, want) {
					t.Errorf("page is missing %q", want)
				}
			}
			for _, unwanted := range tc.mustNotBe {
				if strings.Contains(page, unwanted) {
					t.Errorf("page must not have %q", unwanted)
				}
			}
		})
	}
}

func TestStoppedDeletionCanBeContinued(t *testing.T) {
	editor := &fakeAccountEditor{}
	send := signedInClient(t, auth.RoleAdmin, ServerOptions{DashboardReader: &fakeDashboardReader{data: accountEditingData()}, QuotaManager: editor})
	rec := send(http.MethodPost, "/subscriptions/20/delete/retry", nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/subscriptions?notice=subscription-deleting" || len(editor.retried) != 1 || editor.retried[0] != 20 {
		t.Fatalf("status %d, location %q, continued %v", rec.Code, rec.Header().Get("Location"), editor.retried)
	}
	client := &fakeAccountEditor{}
	send = signedInClient(t, auth.RoleClient, ServerOptions{DashboardReader: &fakeDashboardReader{data: accountEditingData()}, QuotaManager: client})
	if rec = send(http.MethodPost, "/subscriptions/20/delete/retry", nil); rec.Code != http.StatusForbidden || len(client.retried) != 0 {
		t.Fatalf("a customer continued a deletion: status %d, continued %v", rec.Code, client.retried)
	}
}
