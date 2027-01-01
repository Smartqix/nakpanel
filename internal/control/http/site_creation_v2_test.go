package panelhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	controlwordpress "github.com/nakroteck/nakpanel/internal/control/wordpress"
	"github.com/nakroteck/nakpanel/internal/types"
)

func postWebsiteForTest(t *testing.T, handler http.Handler, cookie *http.Cookie, values url.Values) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/websites", strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Nakpanel-SPA", "true")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func wordpressWebsiteForm() url.Values {
	return url.Values{
		"subscription_id": {"20"}, "domain": {"new.example.test"}, "website_type": {"wordpress"},
		"site_title": {"My site"}, "admin_email": {"owner@example.test"}, "admin_user": {"siteadmin"},
		"admin_password": {"a-strong-test-password"},
	}
}

func TestWordPressWebsitePreflightRejectsBeforeSiteCreation(t *testing.T) {
	creator := &fakeSiteCreator{}
	wordpress := &fakeWordPressService{preflightErr: controlwordpress.ErrDisabled}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{SiteCreator: creator, WordPress: wordpress})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")
	rec := postWebsiteForTest(t, handler, cookie, wordpressWebsiteForm())
	if rec.Code != http.StatusBadRequest || len(creator.requests) != 0 || wordpress.preflightCalls != 1 {
		t.Fatalf("preflight response=%d sites=%d calls=%d body=%s", rec.Code, len(creator.requests), wordpress.preflightCalls, rec.Body.String())
	}
}

func TestWordPressWebsiteRequiresDatabaseCapacityBeforeSiteCreation(t *testing.T) {
	creator := &fakeSiteCreator{}
	wordpress := &fakeWordPressService{preflightErr: controlwordpress.ErrDatabaseLimit}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{SiteCreator: creator, WordPress: wordpress})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")
	rec := postWebsiteForTest(t, handler, cookie, wordpressWebsiteForm())
	if rec.Code != http.StatusBadRequest || len(creator.requests) != 0 || !strings.Contains(rec.Body.String(), "database limit") {
		t.Fatalf("database limit response=%d requests=%d body=%s", rec.Code, len(creator.requests), rec.Body.String())
	}
}

func TestWordPressWebsiteCreatesSiteThenQueuesInstall(t *testing.T) {
	creator := &fakeSiteCreator{}
	wordpress := &fakeWordPressService{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{SiteCreator: creator, WordPress: wordpress})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")
	rec := postWebsiteForTest(t, handler, cookie, wordpressWebsiteForm())
	if rec.Code != http.StatusAccepted || wordpress.called != "install" || wordpress.siteID != 7 || len(creator.requests) != 1 {
		t.Fatalf("creation response=%d wordpress=%q site=%d requests=%d body=%s", rec.Code, wordpress.called, wordpress.siteID, len(creator.requests), rec.Body.String())
	}
	if creator.requests[0].PHPVersion != "" || wordpress.install.Title != "My site" || wordpress.install.AdminPassword != "a-strong-test-password" {
		t.Fatalf("site=%#v wordpress=%#v", creator.requests[0], wordpress.install)
	}
	var body struct {
		StatusURL   string `json:"status_url"`
		Redirect    string `json:"redirect"`
		WebsiteType string `json:"website_type"`
		OperationID int64  `json:"operation_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.StatusURL != "/sites/7/setup/status?next=wordpress" || body.Redirect != "/sites/7/wordpress" || body.WebsiteType != "wordpress" || body.OperationID != 41 {
		t.Fatalf("response = %#v", body)
	}
	if strings.Contains(rec.Body.String(), "a-strong-test-password") {
		t.Fatal("WordPress password leaked in response")
	}
}

func TestWordPressWebsiteReportsPartialCompletionWithoutDiscardingSite(t *testing.T) {
	creator := &fakeSiteCreator{}
	wordpress := &fakeWordPressService{err: errors.New("database unavailable")}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{SiteCreator: creator, WordPress: wordpress})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")
	rec := postWebsiteForTest(t, handler, cookie, wordpressWebsiteForm())
	if rec.Code != http.StatusAccepted || len(creator.requests) != 1 || !strings.Contains(rec.Body.String(), `"partial":true`) || !strings.Contains(rec.Body.String(), `"site_id":7`) {
		t.Fatalf("partial completion = %d body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "database unavailable") || strings.Contains(rec.Body.String(), "a-strong-test-password") {
		t.Fatal("internal error or password leaked in partial response")
	}
}

func TestWordPressWebsiteValidatesBeforeCreatingSite(t *testing.T) {
	creator := &fakeSiteCreator{}
	wordpress := &fakeWordPressService{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{SiteCreator: creator, WordPress: wordpress})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")
	form := wordpressWebsiteForm()
	form.Set("admin_password", "short")
	rec := postWebsiteForTest(t, handler, cookie, form)
	if rec.Code != http.StatusBadRequest || len(creator.requests) != 0 || wordpress.preflightCalls != 0 {
		t.Fatalf("invalid input = %d sites=%d preflight=%d", rec.Code, len(creator.requests), wordpress.preflightCalls)
	}
}

func TestWebsiteCreationPageShowsFocusedChoices(t *testing.T) {
	data := wordpressHTTPDashboard()
	service := &fakeWordPressService{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{DashboardReader: &fakeDashboardReader{data: data}, SiteCreator: &fakeSiteCreator{}, WordPress: service})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")
	req := httptest.NewRequest(http.MethodGet, "https://panel.test/sites/new?type=wordpress&subscription_id=20", nil)
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Set up WordPress") || !strings.Contains(rec.Body.String(), `action="/websites"`) {
		t.Fatalf("creation page = %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `href="/sites" class="np-routed-nav-item is-active"`) {
		t.Fatal("Add Website did not keep Websites active in the navigation")
	}
	if strings.Contains(rec.Body.String(), `name="php_version"`) && strings.Contains(rec.Body.String(), `class="np-v2-create-form"`) {
		// The legacy dialog may still be embedded elsewhere, but the focused form must not ask for PHP version.
		section := rec.Body.String()[strings.Index(rec.Body.String(), `class="np-v2-create-form"`):]
		section = section[:strings.Index(section, "</form>")]
		if strings.Contains(section, `name="php_version"`) {
			t.Fatal("focused WordPress form exposes PHP runtime selection")
		}
	}
}

func TestWebsiteCreationHidesUnavailableWordPressChoice(t *testing.T) {
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{
		DashboardReader: &fakeDashboardReader{data: wordpressHTTPDashboard()}, SiteCreator: &fakeSiteCreator{},
	})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")
	req := httptest.NewRequest(http.MethodGet, "https://panel.test/sites/new?type=wordpress", nil)
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `href="/sites/new?type=wordpress"`) || strings.Contains(rec.Body.String(), `name="website_type" value="wordpress"`) {
		t.Fatalf("unavailable WordPress was offered: status=%d", rec.Code)
	}
}

func TestWebsiteCreationWithoutJavaScriptReturnsUsableValidationForm(t *testing.T) {
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{
		DashboardReader: &fakeDashboardReader{data: wordpressHTTPDashboard()}, SiteCreator: &fakeSiteCreator{},
	})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/websites", strings.NewReader(url.Values{
		"subscription_id": {"20"}, "website_type": {"php"},
	}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Review the website details") || !strings.Contains(rec.Body.String(), `action="/websites"`) {
		t.Fatalf("validation response status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestCustomerNavigationKeepsAdvancedResourcesUnderWebsites(t *testing.T) {
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{
		DashboardReader: &fakeDashboardReader{data: wordpressHTTPDashboard()}, SiteCreator: &fakeSiteCreator{},
	})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")
	req := httptest.NewRequest(http.MethodGet, "https://panel.test/sites/new", nil)
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	body := rec.Body.String()
	start, end := strings.Index(body, `<nav class="np-routed-nav"`), strings.Index(body, `</nav>`)
	if rec.Code != http.StatusOK || start < 0 || end < start {
		t.Fatalf("customer navigation missing: status=%d", rec.Code)
	}
	nav := body[start:end]
	for _, label := range []string{"Home", "Websites", "Databases", "Mail", "Backups", "Account &amp; usage", "Activity"} {
		if !strings.Contains(nav, label) {
			t.Fatalf("customer navigation missing %q: %s", label, nav)
		}
	}
	for _, path := range []string{`href="/dns"`, `href="/certificates"`} {
		if strings.Contains(nav, path) {
			t.Fatalf("advanced route %s should not crowd customer navigation: %s", path, nav)
		}
	}
}

func TestWebsiteCreationDoesNotOfferSuspendedSubscription(t *testing.T) {
	data := wordpressHTTPDashboard()
	data.Subscriptions[0].Status = "suspended"
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{
		DashboardReader: &fakeDashboardReader{data: data}, SiteCreator: &fakeSiteCreator{},
	})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")
	req := httptest.NewRequest(http.MethodGet, "https://panel.test/sites/new", nil)
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "No active subscription") || strings.Contains(rec.Body.String(), `name="subscription_id"`) {
		t.Fatalf("suspended subscription offered for website creation: status=%d", rec.Code)
	}
}

func TestWebsiteCreationSuccessControlsHonorHiddenState(t *testing.T) {
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{})
	req := httptest.NewRequest(http.MethodGet, "https://panel.test/assets/app.css", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	css := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(css, ".np-v2-create-form[hidden]") || !strings.Contains(css, ".np-v2-type-list[hidden]") || !strings.Contains(css, ".np-v2-credential[hidden]") {
		t.Fatalf("V2 success controls lack hidden-state CSS: status=%d", rec.Code)
	}
}

func TestWordPressWebsiteNoJavaScriptShowsGeneratedPasswordOnce(t *testing.T) {
	creator := &fakeSiteCreator{}
	service := &fakeWordPressService{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{SiteCreator: creator, WordPress: service, DashboardReader: &fakeDashboardReader{data: wordpressHTTPDashboard()}})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")
	form := wordpressWebsiteForm()
	form.Del("admin_password")
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/websites", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted || rec.Header().Get("Cache-Control") != "private, no-store" || len(service.install.AdminPassword) < 20 {
		t.Fatalf("one-time response = %d cache=%q password length=%d", rec.Code, rec.Header().Get("Cache-Control"), len(service.install.AdminPassword))
	}
	if !strings.Contains(rec.Body.String(), service.install.AdminPassword) || !strings.Contains(rec.Body.String(), "Save this password now") {
		t.Fatal("one-time password was not available in the no-JavaScript response")
	}
}

func TestPHPWebsiteDoesNotRequireWordPressService(t *testing.T) {
	creator := &fakeSiteCreator{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{SiteCreator: creator})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")
	rec := postWebsiteForTest(t, handler, cookie, url.Values{"subscription_id": {"20"}, "domain": {"php.example.test"}, "website_type": {"php"}})
	if rec.Code != http.StatusAccepted || len(creator.requests) != 1 || creator.requests[0].PHPVersion != "" || !strings.Contains(rec.Body.String(), `"website_type":"php"`) {
		t.Fatalf("PHP creation = %d requests=%#v body=%s", rec.Code, creator.requests, rec.Body.String())
	}
}

func TestEnhancedWebsiteCreationAcceptsBrowserFormData(t *testing.T) {
	creator := &fakeSiteCreator{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{SiteCreator: creator})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for key, value := range map[string]string{"subscription_id": "20", "domain": "multipart.example.test", "website_type": "php"} {
		if err := writer.WriteField(key, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/websites", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("X-Nakpanel-SPA", "true")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted || len(creator.requests) != 1 {
		t.Fatalf("browser form-data response=%d requests=%d body=%s", rec.Code, len(creator.requests), rec.Body.String())
	}
}

func TestSupportViewWebsiteCreationKeepsCustomerContext(t *testing.T) {
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{
		DashboardReader: &fakeDashboardReader{data: wordpressHTTPDashboard()}, SiteCreator: &fakeSiteCreator{}, WordPress: &fakeWordPressService{},
	})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
	req := httptest.NewRequest(http.MethodGet, "https://panel.test/support/customers/88/sites", nil)
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "/support/customers/88/site-new") {
		t.Fatalf("support launch = %d body=%s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodGet, "https://panel.test/support/customers/88/site-new?type=wordpress&subscription_id=20", nil)
	addAuthenticatedCookie(req, cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `name="support_customer_id" value="88"`) || !strings.Contains(rec.Body.String(), "Set up WordPress") {
		t.Fatalf("support creation page = %d body=%s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodGet, "https://panel.test/support/customers/88/site-new?subscription_id=999", nil)
	addAuthenticatedCookie(req, cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unowned support subscription status=%d", rec.Code)
	}

}

func TestWordPressWebsiteFragmentRendersViaRoutedPageOnSuccessAndCompleteErrorPageOnFailure(t *testing.T) {
	creator := &fakeSiteCreator{}
	service := &fakeWordPressService{}
	ops := &spyOperationsService{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{
		SiteCreator:     creator,
		WordPress:       service,
		DashboardReader: &fakeDashboardReader{data: wordpressHTTPDashboard()},
		Operations:      ops,
	})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")

	// Status < 400 with X-Nakpanel-Fragment: main renders RoutedFragment with 202 Accepted.
	form := wordpressWebsiteForm()
	form.Del("admin_password")
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/websites", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Nakpanel-Fragment", "main")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	vary := strings.Join(rec.Header().Values("Vary"), ", ")
	if rec.Code != http.StatusAccepted || rec.Header().Get("Cache-Control") != "no-store" || !strings.Contains(vary, "X-Nakpanel-Target") || ops.pageCalls == 0 || !strings.Contains(rec.Body.String(), `data-np-fragment="main"`) || strings.Contains(rec.Body.String(), "<html") || !strings.Contains(rec.Body.String(), "Save this password now") {
		t.Fatalf("fragment success status=%d cache=%q vary=%q opsCalls=%d body=%s", rec.Code, rec.Header().Get("Cache-Control"), vary, ops.pageCalls, rec.Body.String())
	}

	// Status >= 400 preserves complete error page rendering and 400 status.
	bad := url.Values{"subscription_id": {"20"}, "website_type": {"php"}}
	req = httptest.NewRequest(http.MethodPost, "https://panel.test/websites", strings.NewReader(bad.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Nakpanel-Fragment", "main")
	addAuthenticatedCookie(req, cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "<html") || !strings.Contains(rec.Body.String(), "Review the website details") {
		t.Fatalf("fragment error status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestWordPressWebsiteFragmentSupportViewPopulatesCustomerNameAndClientActions(t *testing.T) {
	data := wordpressHTTPDashboard()
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{
		SiteCreator:     &fakeSiteCreator{},
		WordPress:       &fakeWordPressService{},
		DashboardReader: &fakeDashboardReader{data: data},
		Workspace:       &fakeWorkspaceService{},
		Operations:      &spyOperationsService{},
	})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	form := wordpressWebsiteForm()
	form.Set("support_customer_id", "88")
	form.Del("admin_password")
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/websites", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Nakpanel-Fragment", "main")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	body := rec.Body.String()
	if rec.Code != http.StatusAccepted || !strings.Contains(body, `data-np-fragment="main"`) || !strings.Contains(body, "Managing Owned customer as administrator") || strings.Contains(body, `href="/tools-settings"`) {
		t.Fatalf("support fragment status=%d body=%s", rec.Code, body)
	}
}

type policySiteCreator struct {
	fakeSiteCreator
	policy                 types.HostingPolicy
	capabilities           types.RuntimeCapabilities
	planID, subscriptionID int64
	policyErr              error
}

func (c *policySiteCreator) WebsitePolicy(_ context.Context, _ auth.SessionUser, plan, subscription int64, _ bool) (types.HostingPolicy, types.RuntimeCapabilities, error) {
	c.planID, c.subscriptionID = plan, subscription
	return c.policy, c.capabilities, c.policyErr
}
func allowedCreator() *policySiteCreator {
	return &policySiteCreator{policy: types.HostingPolicy{SchemaVersion: 1, PHP: types.HostingPHPPolicy{AllowedVersions: []string{"8.3", "8.4", "8.5"}}, Permissions: types.HostingPermissionPolicy{TLS: true, Hosting: true, Databases: true, Git: true, ManagedPHPDeployments: true, Composer: true, WordPressToolkit: true, NodeJS: true, Python: true}, Resources: types.HostingResourcePolicy{MaxSites: 2, MaxDatabases: 1, MaxDatabaseUsers: 1, MaxWordPressSites: 1, CPUPercent: 100, MemoryMB: 256, MaxTasks: 32}}, capabilities: types.RuntimeCapabilities{WPCLIAvailable: true, ACMEAvailable: true, PHPVersions: []string{"8.3", "8.4", "8.5"}, NodeAvailable: true, PythonAvailable: true}}
}

func TestDomainHostingChoices(t *testing.T) {
	creator := allowedCreator()
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{SiteCreator: creator})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")
	for _, kind := range []string{"php", "static", "alias", "forward", "dns", "mail", "laravel", "git"} {
		form := url.Values{"subscription_id": {"20"}, "website_type": {kind}, "domain": {"demo.test"}}
		mode := kind
		switch kind {
		case "php", "laravel", "git":
			mode = ""
			form.Set("php_version", "8.5")
		case "static":
			mode = "spa"
			form.Set("spa", "true")
			form.Set("include_www", "true")
		case "alias", "forward":
			form.Set("destination", "Example.test.")
		}
		rec := postWebsiteForTest(t, handler, cookie, form)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("%s: %d %s", kind, rec.Code, rec.Body.String())
		}
		got := creator.requests[len(creator.requests)-1]
		if got.Limits.Delivery.Mode != mode || got.PHPVersion != form.Get("php_version") || got.IncludeWWW != (mode == "spa") || (got.Limits.Delivery.Redirect() && got.Limits.Delivery.Target != "example.test") {
			t.Fatalf("%s: %+v", kind, got)
		}
		next := map[string]string{"git": "git", "laravel": "laravel", "dns": "dns", "mail": "mail"}[kind]
		statusURL := "/sites/7/setup/status"
		if next != "" {
			statusURL += "?next=" + next
		}
		if !strings.Contains(rec.Body.String(), `"status_url":"`+statusURL+`"`) {
			t.Fatalf("%s: expected %s in %s", kind, statusURL, rec.Body.String())
		}
	}
	for _, bad := range []string{"demo.test", "www.demo.test", "https://example.test/path", "localhost", ""} {
		rec := postWebsiteForTest(t, handler, cookie, url.Values{"subscription_id": {"20"}, "website_type": {"forward"}, "domain": {"demo.test"}, "destination": {bad}})
		if rec.Code != http.StatusBadRequest {
			t.Errorf("invalid destination %q: %d", bad, rec.Code)
		}
	}
}

func TestGuidedSetupSource(t *testing.T) {
	for _, source := range []string{"blank", "zip", "git", "../unsupported"} {
		req := httptest.NewRequest(http.MethodPost, "/websites", strings.NewReader("subscription_id=1&domain=guide.test&website_type=php&source="+source))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		input, err := parseWebsiteCreateInput(req)
		if source == "../unsupported" {
			if err == nil {
				t.Fatal("unsupported source accepted")
			}
			continue
		}
		if err != nil || input.Guide != source {
			t.Fatal("source dropped", source, err)
		}
		dest := setupDestination(httptest.NewRequest(http.MethodGet, "/sites/7/setup?next="+source, nil), 3, types.SiteSetupStatus{SiteID: 7})
		if !strings.HasPrefix(dest, "/support/customers/3/sites/7?tab=overview") || !strings.HasSuffix(dest, "&guide="+source) {
			t.Fatal(dest)
		}
	}
}

func TestUnifiedFirstSite(t *testing.T) {
	for _, kind := range []string{"static", "php", "wordpress", "node", "python", "laravel", "git", "blocked", "bademail", "partial", "dns", "no-runtime", "no-acme", "timed-out"} {
		t.Run(kind, func(t *testing.T) {
			q := &fakeQuotaManager{}
			c := allowedCreator()
			wp := &fakeWordPressService{}
			h, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{SiteCreator: c, QuotaManager: q, WordPress: wp, NativeApps: &fakeNative{}})
			cookie := login(t, h, "admin@nakpanel.test", "NakpanelAdmin!2026")
			form := url.Values{"customer_mode": {"existing"}, "customer_id": {"88"}, "plan_id": {"10"}, "create_site": {"true"}, "website_type": {kind}, "include_www": {"true"}, "domain": {"Example.Test"}, "admin_email": {"editor@example.test"}}
			switch kind {
			case "static":
				form.Set("spa", "true")
			case "no-runtime":
				form.Set("website_type", "php")
				c.capabilities.PHPVersions = nil
			case "no-acme":
				form.Set("website_type", "wordpress")
				form.Set("secure_with_ssl", "true")
				c.capabilities.ACMEAvailable = false
			case "timed-out":
				form.Set("website_type", "node")
				c.policyErr = context.DeadlineExceeded
			case "blocked":
				c.capabilities.NodeAvailable = false
				form.Set("website_type", "node")
			case "bademail":
				form.Set("website_type", "wordpress")
				form.Set("admin_email", "bad")
			case "partial":
				form.Set("website_type", "wordpress")
				wp.err = errors.New("install unavailable")
			case "php":
				form.Set("source", "zip")
			}
			req := httptest.NewRequest(http.MethodPost, "https://panel.test/subscriptions/onboard", strings.NewReader(form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("X-Nakpanel-SPA", "true")
			addAuthenticatedCookie(req, cookie)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if kind == "blocked" || kind == "bademail" || kind == "dns" || kind == "no-runtime" || kind == "no-acme" || kind == "timed-out" {
				if rec.Code != 400 || q.subCalled || len(c.requests) != 0 {
					t.Fatalf("invalid input wrote resources (HTTP %d)", rec.Code)
				}
				return
			}
			if rec.Code != 201 || !q.subCalled || len(c.requests) != 1 {
				t.Fatalf("unexpected status %d, site count %d", rec.Code, len(c.requests))
			}
			site := c.requests[0]
			if site.SubscriptionID != 77 || site.Domain != "example.test" || !site.IncludeWWW || q.subscriptionReq.CustomerID != 88 {
				t.Fatal("lost account or domain choices")
			}
			if kind == "static" && site.Limits.Delivery.Mode != "spa" {
				t.Fatal("missing SPA")
			}
			var result struct {
				Redirect string
				Partial  bool
				Password string `json:"admin_password"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			next := kind
			if kind == "partial" {
				next = "wordpress"
			}
			if kind == "php" {
				next = "zip"
			}
			if kind != "static" && result.Redirect != "/sites/7/setup?next="+next {
				t.Errorf("redirect %s", result.Redirect)
			}
			if kind == "wordpress" && (wp.siteID != 7 || wp.preflightCalls != 1 || result.Password == "" || rec.Header().Get("Cache-Control") != "private, no-store") {
				t.Error("first-site WordPress handoff failed")
			}
			if kind == "partial" && (!result.Partial || result.Password != "") {
				t.Error("install failure lost recovery or returned a password")
			}
		})
	}
}

func TestNativeCreationScopeAndLimits(t *testing.T) {
	for _, role := range []auth.Role{auth.RoleAdmin, auth.RoleClient} {
		c := allowedCreator()
		h, _ := newTestHandlerWithOptions(t, role, ServerOptions{SiteCreator: c, NativeApps: &fakeNative{}})
		email, pass := "admin@nakpanel.test", "NakpanelAdmin!2026"
		if role == auth.RoleClient {
			email, pass = "client@nakpanel.test", "NakpanelClient!2026"
		}
		cookie := login(t, h, email, pass)
		for _, kind := range []string{"node", "python"} {
			form := url.Values{"domain": {"app.test"}, "subscription_id": {"20"}, "website_type": {kind}}
			for _, limit := range []int{63, 64} {
				c.policy.Resources.MemoryMB = limit
				before := len(c.requests)
				rec := postWebsiteForTest(t, h, cookie, form)
				if role != auth.RoleAdmin || limit == 63 {
					if rec.Code != 400 || len(c.requests) != before {
						t.Errorf("unexpected creation %s %d", role, limit)
					}
				} else if rec.Code != 202 || c.subscriptionID != 20 || !strings.Contains(rec.Body.String(), "/setup?next="+kind) {
					t.Errorf("native handoff %d", rec.Code)
				}
			}
		}
	}
}

func (c *fakeSiteCreator) WebsitePolicy(context.Context, auth.SessionUser, int64, int64, bool) (types.HostingPolicy, types.RuntimeCapabilities, error) {
	f := allowedCreator()
	return f.policy, f.capabilities, nil
}

func TestWordPressWebsiteChecksSelectedSubscriptionAndWPCLIBeforeCreation(t *testing.T) {
	for _, missing := range []string{"WP-CLI", "database user", "Toolkit"} {
		t.Run(missing, func(t *testing.T) {
			creator := allowedCreator()
			switch missing {
			case "WP-CLI":
				creator.capabilities.WPCLIAvailable = false
			case "database user":
				creator.policy.Resources.MaxDatabaseUsers = 0
			case "Toolkit":
				creator.policy.Permissions.WordPressToolkit = false
			}
			wp := &fakeWordPressService{}
			handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{SiteCreator: creator, WordPress: wp})
			cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")
			rec := postWebsiteForTest(t, handler, cookie, wordpressWebsiteForm())
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), missing) || creator.subscriptionID != 20 || creator.planID != 0 || len(creator.requests) != 0 || wp.preflightCalls != 0 || wp.called != "" {
				t.Fatalf("failed gate: %d %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestWordPressPresetOnlyAppliesToNewHostingPlansByRequest(t *testing.T) {
	data := wordpressHTTPDashboard()
	data.Capabilities = allowedCreator().capabilities
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{DashboardReader: &fakeDashboardReader{data: data}})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
	for path, want := range map[string]bool{
		"/service-plans/new?preset=wordpress&tab=services": true,
		"/service-plans/new":                               false,
		"/service-plans/new?preset=wordpress&clone_from=7": false,
		"/service-plans/addons/new?preset=wordpress":       false,
	} {
		req := httptest.NewRequest(http.MethodGet, "https://panel.test"+path, nil)
		addAuthenticatedCookie(req, cookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `name="allow_wordpress_toolkit" value="true" checked`) != want || strings.Contains(rec.Body.String(), "WordPress Starter") != want {
			t.Errorf("%s status %d, expected preset=%t", path, rec.Code, want)
		}
	}
}
