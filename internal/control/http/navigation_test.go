package panelhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	controlfiles "github.com/nakroteck/nakpanel/internal/control/filemanager"
	"github.com/nakroteck/nakpanel/internal/control/operations"
	"github.com/nakroteck/nakpanel/internal/types"
)

type unreadFragmentBody struct{ reads int }

func (b *unreadFragmentBody) Read([]byte) (int, error) {
	b.reads++
	return 0, errors.New("unauthenticated body must not be read")
}

func TestFragmentMultipartUnauthenticatedDoesNotReadBody(t *testing.T) {
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{})
	for _, path := range []string{"/sites/7/mail-imports/preview", "/subscriptions/20/mail-domains"} {
		body := &unreadFragmentBody{}
		req := httptest.NewRequest(http.MethodPost, "https://panel.test"+path, body)
		req.ContentLength = 64 << 20
		if path == "/subscriptions/20/mail-domains" {
			req.ContentLength = -1
		}
		req.Header.Set("Content-Type", "multipart/form-data; boundary=large-upload")
		req.Header.Set("X-Nakpanel-Fragment", "main")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized || rec.Header().Get("X-Nakpanel-Location") != "/login" || body.reads != 0 {
			t.Errorf("%s: status=%d location=%q reads=%d", path, rec.Code, rec.Header().Get("X-Nakpanel-Location"), body.reads)
		}
	}
}

func TestFragmentMultipartNormalisationBoundaries(t *testing.T) {
	sessions := auth.NewSessionManager(&fakeSessionStore{user: auth.SessionUser{ID: 1, Role: auth.RoleAdmin}}, auth.SessionOptions{})
	token, _, err := sessions.Create(context.Background(), 1, auth.SessionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{sessions: sessions}
	for _, tc := range []struct {
		name, path              string
		file, large, normalised bool
		status                  int
	}{
		{"small fields", "/sites", false, false, true, 204},
		{"file upload", "/sites/7/files/upload", true, false, false, 204},
		{"mail preview", "/sites/7/mail-imports/preview", true, false, false, 204},
		{"support mail preview", "/support/customers/88/sites/7/mail-imports/preview", true, false, false, 204},
		{"custom certificate", "/sites/7/certificates/custom", true, false, false, 204},
		{"oversized fields", "/database-manager/compat", false, true, true, 400},
		{"unexpected file", "/sites", true, false, true, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var body bytes.Buffer
			form := multipart.NewWriter(&body)
			value := "preserved"
			if tc.large {
				value = strings.Repeat("x", maxFormBodyBytes+1)
			}
			if err := form.WriteField("name", value); err != nil {
				t.Fatal(err)
			}
			if tc.file {
				part, err := form.CreateFormFile("upload", "example.txt")
				if err != nil {
					t.Fatal(err)
				}
				if _, err := io.WriteString(part, "file contents"); err != nil {
					t.Fatal(err)
				}
			}
			if err := form.Close(); err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "https://panel.test"+tc.path, &body)
			req.Header.Set("Content-Type", form.FormDataContentType())
			req.Header.Set("X-Nakpanel-Fragment", "main")
			req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: token})
			reached := false
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				reached = true
				if tc.normalised {
					if err := r.ParseForm(); err != nil || r.PostForm.Get("name") != "preserved" {
						t.Errorf("normalised name length=%d: %v", len(r.PostForm.Get("name")), err)
					}
				} else {
					if r.MultipartForm != nil {
						t.Error("upload was already normalised")
					}
					if err := r.ParseMultipartForm(maxFormBodyBytes); err != nil {
						t.Fatal(err)
					}
					defer r.MultipartForm.RemoveAll()
					if len(r.MultipartForm.File["upload"]) != 1 {
						t.Error("handler lost its upload")
					}
				}
				w.WriteHeader(http.StatusNoContent)
			})
			rec := httptest.NewRecorder()
			limitPostBody(s.fragmentRequests(next), nil).ServeHTTP(rec, req)
			if rec.Code != tc.status || reached != (tc.status == 204) {
				t.Errorf("status=%d reached=%v body=%s", rec.Code, reached, rec.Body.String())
			}
		})
	}
}

func TestWorkspaceRepresentations(t *testing.T) {
	reader := &fakeDashboardReader{data: dashboard.Data{
		Sites:         []dashboard.Site{{ID: 7, Domain: "owned.test", Username: "owned", Status: "active", CustomerID: 88, SubscriptionID: 20}},
		Customers:     []types.Customer{{ID: 88, DisplayName: "Owner"}},
		Subscriptions: []types.SubscriptionSummary{{ID: 20, CustomerID: 88, SubscriptionName: "Owned hosting", Status: "active"}},
	}}
	for _, disabled := range []bool{false, true} {
		handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{DashboardReader: reader, DisableInstantNav: disabled, FileManager: &fakeFileManagerService{site: controlfiles.Site{ID: 7, Domain: "owned.test"}}})
		cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
		for _, path := range []string{"/dashboard", "/subscriptions/20", "/subscriptions/20?tab=mail", "/sites/7?tab=dns", "/support/customers/88/dashboard", "/sites/7/files", "/tools-settings/dns"} {
			for _, fragment := range []bool{false, true} {
				req := httptest.NewRequest(http.MethodGet, "https://panel.test"+path, nil)
				addAuthenticatedCookie(req, cookie)
				if fragment {
					req.Header.Set("X-Nakpanel-Fragment", "main")
				}
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, req)
				body := rec.Body.String()
				if rec.Code != 200 {
					t.Fatalf("%s: %d %s", path, rec.Code, body)
				}
				if !strings.Contains(rec.Header().Get("Vary"), "X-Nakpanel-Fragment") {
					t.Errorf("%s missing Vary", path)
				}
				vary := strings.Join(rec.Header().Values("Vary"), ", ")
				for _, header := range []string{"X-Nakpanel-Fragment", "X-Nakpanel-Target", "X-Nakpanel-Keep-Shell"} {
					if !strings.Contains(vary, header) {
						t.Errorf("%s Vary = %q, missing %s", path, vary, header)
					}
				}
				if fragment {
					for _, marker := range []string{`data-np-fragment="main"`, `data-np-shell="meta"`, `data-np-shell="sidebar"`, `data-np-shell="topbar"`, `data-np-shell="support"`} {
						if !strings.Contains(body, marker) {
							t.Errorf("%s missing %s", path, marker)
						}
					}
					for _, marker := range []string{"<html", "routed-layout", "<script"} {
						if strings.Contains(body, marker) {
							t.Errorf("%s fragment contains %s", path, marker)
						}
					}
					if rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Content-Type") != "text/html; charset=utf-8" {
						t.Errorf("fragment headers: %v", rec.Header())
					}
				} else if !strings.Contains(body, "<html") || strings.Contains(body, `data-np-nav="on"`) == disabled {
					t.Errorf("%s full-page nav flag (disabled=%v)", path, disabled)
				}
				if path == "/dashboard" && !strings.Contains(rec.Header().Get("Server-Timing"), "render;dur=") {
					t.Errorf("missing timing: %v", rec.Header())
				}
			}
		}
		req := httptest.NewRequest(http.MethodGet, "https://panel.test/sites/7/files/edit?path=index.php", nil)
		addAuthenticatedCookie(req, cookie)
		req.Header.Set("X-Nakpanel-Fragment", "main")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), `data-np-fragment="main"`) || !strings.Contains(rec.Body.String(), `data-np-editor-form`) || strings.Contains(rec.Body.String(), `data-full-document="true"`) {
			t.Fatalf("editor fragment: %d %s", rec.Code, rec.Body.String())
		}
	}
}

func TestFragmentAuthenticationAndAssets(t *testing.T) {
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{})
	for _, path := range []string{"/dashboard", "/support/customers/88/dashboard", "/sites/7/files"} {
		req := httptest.NewRequest(http.MethodGet, "https://panel.test"+path, nil)
		req.Header.Set("X-Nakpanel-Fragment", "main")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != 401 || rec.Header().Get("X-Nakpanel-Location") != "/login" {
			t.Errorf("%s auth: %d %v", path, rec.Code, rec.Header())
		}
	}
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")
	req := httptest.NewRequest(http.MethodGet, "https://panel.test/customers", nil)
	addAuthenticatedCookie(req, cookie)
	req.Header.Set("X-Nakpanel-Fragment", "main")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != 403 || strings.Contains(rec.Body.String(), "<html") {
		t.Errorf("forbidden: %d %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodGet, "https://panel.test/assets/navigation.js", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Type"), "javascript") {
		t.Errorf("asset: %d %v", rec.Code, rec.Header())
	}
}

func TestPrefetchPreservesOneShotFormError(t *testing.T) {
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{})
	session := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
	for _, header := range []string{"Sec-Purpose", "Purpose"} {
		request := func(prefetch bool) *httptest.ResponseRecorder {
			req := httptest.NewRequest(http.MethodGet, "https://panel.test/dashboard", nil)
			addAuthenticatedCookie(req, session)
			req.AddCookie(&http.Cookie{Name: FormErrorCookieName, Value: "Keep+this+form+error"})
			req.Header.Set("X-Nakpanel-Fragment", "main")
			if prefetch {
				req.Header.Set(header, "prefetch")
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			return rec
		}
		prefetched := request(true)
		if prefetched.Code != 200 || strings.Contains(prefetched.Body.String(), "Keep this form error") {
			t.Fatalf("prefetch consumed error: %d %s", prefetched.Code, prefetched.Body.String())
		}
		for _, cookie := range prefetched.Result().Cookies() {
			if cookie.Name == FormErrorCookieName {
				t.Fatal("prefetch wrote the one-shot cookie")
			}
		}
		real := request(false)
		if !strings.Contains(real.Body.String(), "Keep this form error") {
			t.Fatal("following real navigation lost its error")
		}
		expired := false
		for _, cookie := range real.Result().Cookies() {
			if cookie.Name == FormErrorCookieName && cookie.MaxAge < 0 {
				expired = true
			}
		}
		if !expired {
			t.Fatal("real navigation did not expire the cookie")
		}
	}
}

func TestFragmentPOSTRedirectDestination(t *testing.T) {
	service := &fakeMailDomainServices{}
	data := dashboard.Data{Subscriptions: []types.SubscriptionSummary{{ID: 20, SubscriptionName: "Hosting"}}}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{DomainManager: service, DashboardReader: &fakeDashboardReader{data: data}})
	session := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/subscriptions/20/scheduled-tasks/5/run", strings.NewReader(""))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "text/html")
	req.Header.Set("X-Nakpanel-Fragment", "main")
	addAuthenticatedCookie(req, session)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST: %d %s", rec.Code, rec.Body.String())
	}
	// Fetch follows 303 with GET, retaining custom headers on same-origin redirects.
	redirected := httptest.NewRequest(http.MethodGet, "https://panel.test"+rec.Header().Get("Location"), nil)
	redirected.Header.Set("Accept", "text/html")
	redirected.Header.Set("X-Nakpanel-Fragment", "main")
	addAuthenticatedCookie(redirected, session)
	result := httptest.NewRecorder()
	handler.ServeHTTP(result, redirected)
	if result.Code != 200 || !strings.Contains(result.Body.String(), `data-np-fragment="main"`) || strings.Contains(result.Body.String(), "<!doctype") {
		t.Fatalf("redirect GET: %d %s", result.Code, result.Body.String())
	}
}

func TestFragmentMultipartPOSTPreservesFields(t *testing.T) {
	service := &fakeMailDomainServices{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{DomainManager: service})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for name, value := range map[string]string{"site_id": "7", "dmarc_policy": "reject"} {
		if err := form.WriteField(name, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/subscriptions/20/mail-domains", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Accept", "text/html")
	req.Header.Set("X-Nakpanel-Fragment", "main")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != 303 || service.subscriptionID != 20 || service.input.DMARCPolicy != "reject" || service.input.SiteID != 7 || rec.Header().Get("Location") != "/subscriptions/20?tab=mail&notice=service-saved" {
		t.Fatalf("multipart fields lost: status=%d input=%+v location=%s body=%s", rec.Code, service.input, rec.Header().Get("Location"), rec.Body.String())
	}
}

type spyOperationsService struct {
	pageCalls int
	views     []string
}

func (s *spyOperationsService) Page(_ context.Context, _ auth.SessionUser, view string, _ operations.Filter) (operations.Page, error) {
	s.pageCalls++
	s.views = append(s.views, view)
	return operations.Page{}, nil
}
func (s *spyOperationsService) Feed(context.Context, auth.SessionUser, int64, operations.Filter) (operations.Feed, error) {
	return operations.Feed{}, nil
}
func (s *spyOperationsService) Issue(context.Context, auth.SessionUser, int64) (operations.Issue, error) {
	return operations.Issue{}, nil
}
func (s *spyOperationsService) Operation(context.Context, auth.SessionUser, int64) (operations.OperationDetail, error) {
	return operations.OperationDetail{}, nil
}
func (s *spyOperationsService) Notification(context.Context, auth.SessionUser, int64, operations.Resource) (operations.Notification, error) {
	return operations.Notification{}, nil
}
func (s *spyOperationsService) MarkNotificationRead(context.Context, auth.SessionUser, int64) error {
	return nil
}
func (s *spyOperationsService) MarkAllNotificationsRead(context.Context, auth.SessionUser, operations.Filter) error {
	return nil
}
func (s *spyOperationsService) ArchiveNotification(context.Context, auth.SessionUser, int64) error {
	return nil
}
func (s *spyOperationsService) AcknowledgeIssue(context.Context, auth.SessionUser, int64) error {
	return nil
}

type spyRouteDashboardReader struct {
	data     dashboard.Data
	sections []dashboard.LoadSection
}

func (r *spyRouteDashboardReader) GetDashboard(ctx context.Context, user auth.SessionUser) (dashboard.Data, error) {
	r.sections = append(r.sections, dashboard.LoadAll)
	return r.data, nil
}

func (r *spyRouteDashboardReader) GetDashboardSections(ctx context.Context, user auth.SessionUser, sections dashboard.LoadSection) (dashboard.Data, error) {
	r.sections = append(r.sections, sections)
	return r.data, nil
}

func TestFragmentKeepShellAndTargetSkipOperationsAndShellSections(t *testing.T) {
	ops := &spyOperationsService{}
	reader := &spyRouteDashboardReader{data: dashboard.Data{
		Sites:         []dashboard.Site{{ID: 7, Domain: "owned.test", Username: "owned", Status: "active", CustomerID: 88, SubscriptionID: 20}},
		Subscriptions: []types.SubscriptionSummary{{ID: 20, CustomerID: 88, SubscriptionName: "Owned hosting", Status: "active"}},
	}}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{DashboardReader: reader, Operations: ops})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	// Keep-shell fragment on /sites skips loadOperationsView and omits shell sections.
	req := httptest.NewRequest(http.MethodGet, "https://panel.test/sites", nil)
	addAuthenticatedCookie(req, cookie)
	req.Header.Set("X-Nakpanel-Fragment", "main")
	req.Header.Set("X-Nakpanel-Keep-Shell", "true")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || ops.pageCalls != 0 {
		t.Fatalf("keep-shell /sites status=%d opsCalls=%d", rec.Code, ops.pageCalls)
	}
	if len(reader.sections) != 1 || reader.sections[0] != (dashboard.LoadSites|dashboard.LoadSubscriptions) {
		t.Fatalf("/sites sections = %v, want LoadSites|LoadSubscriptions", reader.sections)
	}
	vary := strings.Join(rec.Header().Values("Vary"), ", ")
	for _, header := range []string{"X-Nakpanel-Fragment", "X-Nakpanel-Target", "X-Nakpanel-Keep-Shell"} {
		if !strings.Contains(vary, header) {
			t.Fatalf("Vary = %q, missing %s", vary, header)
		}
	}

	// X-Nakpanel-Target implies keep-shell on /sites/7?tab=databases.
	reader.sections = nil
	req = httptest.NewRequest(http.MethodGet, "https://panel.test/sites/7?tab=databases", nil)
	addAuthenticatedCookie(req, cookie)
	req.Header.Set("X-Nakpanel-Fragment", "main")
	req.Header.Set("X-Nakpanel-Target", "site-tab")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || ops.pageCalls != 0 {
		t.Fatalf("target /sites/7 status=%d opsCalls=%d", rec.Code, ops.pageCalls)
	}
	wantSiteDB := dashboard.LoadSites | dashboard.LoadSubscriptions | dashboard.LoadCapabilities | dashboard.LoadPhase6 | dashboard.LoadDatabases | dashboard.LoadServices
	if len(reader.sections) != 1 || reader.sections[0] != wantSiteDB {
		t.Fatalf("/sites/7?tab=databases sections = %v, want %v", reader.sections, wantSiteDB)
	}

	// /activity with keep-shell still loads operations and passes 0 sections to dashboard reader.
	reader.sections = nil
	req = httptest.NewRequest(http.MethodGet, "https://panel.test/activity", nil)
	addAuthenticatedCookie(req, cookie)
	req.Header.Set("X-Nakpanel-Fragment", "main")
	req.Header.Set("X-Nakpanel-Keep-Shell", "true")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || ops.pageCalls == 0 {
		t.Fatalf("/activity keep-shell status=%d opsCalls=%d", rec.Code, ops.pageCalls)
	}
	if len(reader.sections) != 1 || reader.sections[0] != 0 {
		t.Fatalf("/activity keep-shell sections = %v, want 0", reader.sections)
	}

	// /dashboard with keep-shell still loads operations for the Home Operations Cockpit.
	ops.pageCalls = 0
	reader.sections = nil
	req = httptest.NewRequest(http.MethodGet, "https://panel.test/dashboard", nil)
	addAuthenticatedCookie(req, cookie)
	req.Header.Set("X-Nakpanel-Fragment", "main")
	req.Header.Set("X-Nakpanel-Keep-Shell", "true")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || ops.pageCalls == 0 {
		t.Fatalf("/dashboard keep-shell status=%d opsCalls=%d", rec.Code, ops.pageCalls)
	}
}

type recordingDomainManager struct {
	fakeDomainManager
	settingsReq types.UpdateSiteSettingsReq
}

func (m *recordingDomainManager) UpdateSiteSettings(_ context.Context, _ auth.SessionUser, req types.UpdateSiteSettingsReq) error {
	m.settingsReq = req
	return m.err
}

func TestInlineToggleJSONResponses(t *testing.T) {
	reader := &fakeDashboardReader{data: dashboard.Data{
		Sites: []dashboard.Site{{
			ID: 7, Domain: "owned.test", Status: "active", DesiredStatus: "active",
			PHPVersion: "8.4", DesiredPHPVersion: "8.4", TLSStatus: "active", CustomerID: 88, SubscriptionID: 20,
		}},
	}}
	domains := &recordingDomainManager{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{DashboardReader: reader, DomainManager: domains})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	// TLS auto-renew SPA JSON response.
	form := url.Values{"tls_auto_renew": {"true"}}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/sites/7/tls-auto-renew", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Nakpanel-SPA", "true")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !domains.called || !domains.autoRenew {
		t.Fatalf("tls auto-renew SPA=%d manager=%+v body=%s", rec.Code, domains, rec.Body.String())
	}
	var tlsBody map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &tlsBody); err != nil {
		t.Fatal(err)
	}
	if tlsBody["ok"] != true || tlsBody["tls_auto_renew"] != true || tlsBody["notice"] != "Certificate auto-renewal updated." {
		t.Fatalf("tls JSON = %#v", tlsBody)
	}

	// HTTPS redirect inline toggle preserves DesiredStatus & DesiredPHPVersion and returns SPA JSON.
	form = url.Values{"inline_toggle": {"https_redirect"}, "desired_https_redirect": {"true"}}
	req = httptest.NewRequest(http.MethodPost, "https://panel.test/sites/7/hosting", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Nakpanel-SPA", "true")
	addAuthenticatedCookie(req, cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("https redirect inline toggle=%d body=%s", rec.Code, rec.Body.String())
	}
	if !domains.settingsReq.PreserveStatus || domains.settingsReq.DesiredStatus != "" || domains.settingsReq.DesiredPHPVersion != "" || !domains.settingsReq.DesiredHTTPSRedirect {
		t.Fatalf("settingsReq = %+v, want preserved active/8.4 and https_redirect=true", domains.settingsReq)
	}
	var httpsBody map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &httpsBody); err != nil {
		t.Fatal(err)
	}
	if httpsBody["ok"] != true || httpsBody["https_redirect"] != true || httpsBody["notice"] != "HTTPS redirect change queued." {
		t.Fatalf("https JSON = %#v", httpsBody)
	}
}

func TestFilterDashboardForCustomerPreservesDNSRecordsAndRetainedBackups(t *testing.T) {
	data := dashboard.Data{
		Sites:             []dashboard.Site{{ID: 7, Domain: "owned.test", CustomerID: 88, SubscriptionID: 20}, {ID: 8, Domain: "other.test", CustomerID: 99, SubscriptionID: 30}},
		Subscriptions:     []types.SubscriptionSummary{{ID: 20, CustomerID: 88}, {ID: 30, CustomerID: 99}},
		Customers:         []types.Customer{{ID: 88, ResellerID: 2}, {ID: 99, ResellerID: 3}},
		Resellers:         []types.Reseller{{ID: 2}, {ID: 3}},
		SubscriptionUsage: []types.SubscriptionUsage{{SubscriptionID: 20}, {SubscriptionID: 30}},
		UsageAlerts:       []types.UsageAlert{{SubscriptionID: 20}, {SubscriptionID: 30}},
		Phase6: dashboard.Phase6Data{
			Backups: []dashboard.Backup{
				{ID: 1, TargetName: "owned.test", SubscriptionID: 20},
				{ID: 2, TargetName: "deleted-site.test", SubscriptionID: 20},
				{ID: 3, TargetName: "owned.test", SubscriptionID: 30},
			},
			DNSZones: []dashboard.DNSZone{
				{ID: 11, SiteID: 7, Domain: "owned.test"},
				{ID: 12, SiteID: 8, Domain: "other.test"},
			},
			DNSRecords: []types.DNSRecord{
				{ID: 101, ZoneID: 11, Host: "@", Type: "A", Value: "192.0.2.1"},
				{ID: 102, ZoneID: 12, Host: "@", Type: "A", Value: "192.0.2.2"},
			},
		},
	}
	filtered := filterDashboardForCustomer(data, 88)
	if len(filtered.Customers) != 1 || filtered.Customers[0].ID != 88 || len(filtered.Resellers) != 1 || filtered.Resellers[0].ID != 2 || len(filtered.SubscriptionUsage) != 1 || filtered.SubscriptionUsage[0].SubscriptionID != 20 || len(filtered.UsageAlerts) != 1 || filtered.UsageAlerts[0].SubscriptionID != 20 {
		t.Fatal("support view included rows from a different customer or omitted the selected customer")
	}
	if len(filtered.Phase6.Backups) != 2 || filtered.Phase6.Backups[0].ID != 1 || filtered.Phase6.Backups[1].ID != 2 {
		t.Fatalf("filtered backups = %+v, want IDs 1 and 2", filtered.Phase6.Backups)
	}
	if len(filtered.Phase6.DNSRecords) != 1 || filtered.Phase6.DNSRecords[0].ID != 101 {
		t.Fatalf("filtered DNSRecords = %+v, want ID 101", filtered.Phase6.DNSRecords)
	}
}

func TestSupportSearchPassesCustomerScopeAndPrefixesResults(t *testing.T) {
	ws := &fakeWorkspaceService{
		results: []types.SearchResult{
			{Kind: "site", ID: 7, Label: "owned.test", URL: "/sites/7"},
			{Kind: "database", ID: 11, Label: "owned_db", URL: "/databases?focus=11"},
			{Kind: "subscription", ID: 20, Label: "Owned Sub", URL: "/subscriptions/20"},
			{Kind: "mail_domain", ID: 31, Label: "owned.test", URL: "/sites/7?tab=mail"},
			{Kind: "mailbox", ID: 41, Label: "info@owned.test", URL: "/sites/7?tab=mail"},
		},
	}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{Workspace: ws})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	req := httptest.NewRequest(http.MethodGet, "https://panel.test/search?q=owned&support_customer_id=88", nil)
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("search status=%d body=%s", rec.Code, rec.Body.String())
	}
	var payload struct {
		OK      bool                 `json:"ok"`
		Results []types.SearchResult `json:"results"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if ws.searchCustomerID != 88 || !payload.OK || len(payload.Results) != 5 {
		t.Fatalf("support search results = %+v", payload.Results)
	}
	for _, r := range payload.Results {
		if !strings.HasPrefix(r.URL, "/support/customers/88/") {
			t.Fatalf("unprefixed support URL: %+v", r)
		}
	}
}

func TestSectionsForRouteSkipsServicesOnDNSSSLBackupsAndNarrowsSiteNew(t *testing.T) {
	for _, tab := range []string{"dns", "ssl", "backups"} {
		sections := sectionsForRoute("site-detail", tab, 0, false)
		if sections&dashboard.LoadServices != 0 {
			t.Fatalf("site-detail tab=%s unexpectedly loaded LoadServices: %v", tab, sections)
		}
	}
	siteNew := sectionsForRoute("site-new", "", 0, false)
	wantSiteNew := dashboard.LoadSubscriptions | dashboard.LoadCapabilities | dashboard.LoadSites | dashboard.LoadCustomers
	if siteNew != wantSiteNew {
		t.Fatalf("site-new sections = %v, want %v", siteNew, wantSiteNew)
	}
}

func TestSiteSettingsAndTLSAutoRenewHardening(t *testing.T) {
	domains := &recordingDomainManager{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{DomainManager: domains})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	// Independent toggles preserve unrelated fields under the store lock.
	for _, tc := range []struct {
		form      url.Values
		keepHTTPS bool
	}{
		{url.Values{"inline_toggle": {"https_redirect"}, "desired_php_version": {"8.3"}, "desired_status": {"suspended"}}, false},
		{url.Values{"preserve_https_redirect": {"true"}, "desired_status": {"active"}}, true},
	} {
		req := httptest.NewRequest(http.MethodPost, "https://panel.test/sites/7/hosting", strings.NewReader(tc.form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-Nakpanel-SPA", "true")
		addAuthenticatedCookie(req, cookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		got := domains.settingsReq
		if rec.Code != http.StatusOK || got.PreserveHTTPSRedirect != tc.keepHTTPS || got.PreserveStatus == tc.keepHTTPS ||
			got.DesiredPHPVersion != "" || (!tc.keepHTTPS && got.DesiredStatus != "") {
			t.Fatalf("partial update = %+v, response %d", got, rec.Code)
		}
	}

	// Oversized form triggers MaxBytesError -> 413 on both handleTLSAutoRenew and handleSiteSettings.
	for _, target := range []string{"/sites/7/tls-auto-renew", "/sites/7/hosting"} {
		large := "tls_auto_renew=" + strings.Repeat("a", maxFormBodyBytes+64)
		req := httptest.NewRequest(http.MethodPost, "https://panel.test"+target, strings.NewReader(large))
		req.ContentLength = -1
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-Nakpanel-SPA", "true")
		addAuthenticatedCookie(req, cookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("%s oversized status=%d body=%s", target, rec.Code, rec.Body.String())
		}
	}
}

func TestDeploymentGuideRedirectBoundToSiteAndSupportScope(t *testing.T) {
	const site = "/sites/7"
	const support = "/support/customers/88"
	const origin = "https://panel.test"
	for _, tc := range []struct {
		from, target, customer, want string
	}{
		{origin + site + "/applications?guide=laravel&app_tab=releases", site + "/applications?notice=saved", "", site + "/applications?guide=laravel&notice=saved"},
		{origin + site + "?tab=ssl&guide=zip", site + "?tab=ssl&notice=saved", "", site + "?guide=zip&notice=saved&tab=ssl"},
		{origin + support + site + "?guide=git", site + "/git", "88", support + site + "/git?guide=git"},
		{origin + support + site + "?guide=git", site, "", site},
		{origin + support + site + "?guide=git", site, "89", "/support/customers/89/sites/7"},
		{origin + site + "?guide=git", site, "88", support + site},
		{origin + site + "?guide=git", "/sites/70/git", "", "/sites/70/git"},
		{origin + site + "?guide=git", "/subscriptions/7", "", "/subscriptions/7"},
		{origin + site + "?guide=git", "https://other.test/sites/7", "", "https://other.test/sites/7"},
		{origin + site + "?guide=git", site + "?guide=laravel", "", site + "?guide=laravel"},
		{origin + site + "?guide=unknown", site, "", site},
		{"https://other.test/sites/7?guide=git", site, "", site},
		{origin + site + "/../8?guide=git", site, "", site},
		{"", site, "", site},
	} {
		r := httptest.NewRequest(http.MethodPost, origin+site+"/php-application", nil)
		r.Header.Set("Referer", tc.from)
		r.Form = url.Values{"support_customer_id": {tc.customer}}
		if got := supportRedirectPath(r, auth.SessionUser{Role: auth.RoleAdmin}, tc.target); got != tc.want {
			t.Errorf("from %q to %q in support scope %q: got %q, want %q", tc.from, tc.target, tc.customer, got, tc.want)
		}
	}
}
