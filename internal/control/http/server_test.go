package panelhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/nakroteck/nakpanel/internal/control/web"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nakroteck/nakpanel/internal/certificates"
	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/control/provision"
	controlquota "github.com/nakroteck/nakpanel/internal/control/quota"
	"github.com/nakroteck/nakpanel/internal/types"
)

type fakeUserStore struct {
	users map[string]auth.User
}

func (s fakeUserStore) FindUserByEmail(ctx context.Context, email string) (auth.User, error) {
	user, ok := s.users[email]
	if !ok {
		return auth.User{}, auth.ErrUserNotFound
	}
	return user, nil
}

type fakeSessionStore struct {
	tokenHash string
	user      auth.SessionUser
	expiresAt time.Time
	deleted   bool
}

func (s *fakeSessionStore) CreateSession(ctx context.Context, tokenHash string, userID int64, expiresAt time.Time, meta auth.SessionMeta) error {
	s.tokenHash = tokenHash
	s.expiresAt = expiresAt
	s.deleted = false
	s.user.AuthenticatedAt = time.Date(2026, 7, 7, 12, 0, 0, 0, time.UTC)
	s.user.LastSeenAt = s.user.AuthenticatedAt
	return nil
}

func (s *fakeSessionStore) GetSession(ctx context.Context, tokenHash string, now time.Time) (auth.SessionUser, error) {
	if s.deleted || tokenHash != s.tokenHash || !now.Before(s.expiresAt) {
		return auth.SessionUser{}, auth.ErrSessionNotFound
	}
	return s.user, nil
}

func (s *fakeSessionStore) DeleteSession(ctx context.Context, tokenHash string) error {
	if tokenHash == s.tokenHash {
		s.deleted = true
	}
	return nil
}

func (s *fakeSessionStore) MarkSessionReauthenticated(ctx context.Context, tokenHash string) (int64, error) {
	if s.deleted || tokenHash != s.tokenHash {
		return 0, nil
	}
	s.user.AuthenticatedAt = time.Date(2026, 7, 7, 12, 0, 0, 0, time.UTC)
	s.user.LastSeenAt = s.user.AuthenticatedAt
	return 1, nil
}

func (s *fakeSessionStore) RecentlyAuthenticated(user auth.SessionUser, within time.Duration) bool {
	now := time.Date(2026, 7, 7, 12, 0, 0, 0, time.UTC)
	return within > 0 && !user.AuthenticatedAt.IsZero() &&
		!user.AuthenticatedAt.After(now) && now.Sub(user.AuthenticatedAt) <= within
}

type fakeSiteCreator struct {
	owner           auth.SessionUser
	resourceOwnerID int64
	requests        []types.CreateSiteReq
	err             error
	parentSiteID    int64
	label           string
}

func (c *fakeSiteCreator) CreateSiteFor(ctx context.Context, owner auth.SessionUser, resourceOwnerID int64, req types.CreateSiteReq) (int64, error) {
	c.owner = owner
	c.resourceOwnerID = resourceOwnerID
	c.requests = append(c.requests, req)
	return 7, c.err
}

func (c *fakeSiteCreator) CreateSubdomainFor(_ context.Context, owner auth.SessionUser, parentSiteID int64, label, phpVersion string) (int64, error) {
	c.owner = owner
	c.parentSiteID = parentSiteID
	c.label = label
	c.requests = append(c.requests, types.CreateSiteReq{PHPVersion: phpVersion})
	return 7, c.err
}

type fakeDatabaseCreator struct {
	owner           auth.SessionUser
	resourceOwnerID int64
	requests        []types.CreateDatabaseReq
	err             error
}

func (c *fakeDatabaseCreator) CreateDatabaseFor(ctx context.Context, owner auth.SessionUser, resourceOwnerID int64, req types.CreateDatabaseReq) (int64, error) {
	c.owner = owner
	c.resourceOwnerID = resourceOwnerID
	c.requests = append(c.requests, req)
	return 11, c.err
}

type fakeCertificateIssuer struct {
	owner  auth.SessionUser
	domain string
	issuer types.CertIssuer
	err    error
}

type fakeCustomCertificateInstaller struct {
	owner  auth.SessionUser
	siteID int64
	bundle certificates.Bundle
	err    error
}

func (i *fakeCustomCertificateInstaller) InstallCustomCertificate(_ context.Context, owner auth.SessionUser, siteID int64, bundle certificates.Bundle) (int64, error) {
	i.owner, i.siteID, i.bundle = owner, siteID, bundle
	return 91, i.err
}

type fakeDomainManager struct {
	siteID    int64
	autoRenew bool
	called    bool
	phpReq    types.UpdateSitePHPSettingsReq
	err       error
}

func (m *fakeDomainManager) UpdateSiteSettings(context.Context, auth.SessionUser, types.UpdateSiteSettingsReq) error {
	return nil
}
func (m *fakeDomainManager) UpdateSitePHPSettings(_ context.Context, _ auth.SessionUser, req types.UpdateSitePHPSettingsReq) error {
	m.phpReq = req
	return m.err
}
func (m *fakeDomainManager) SetTLSAutoRenew(_ context.Context, _ auth.SessionUser, siteID int64, enabled bool) error {
	m.siteID, m.autoRenew, m.called = siteID, enabled, true
	return nil
}
func (m *fakeDomainManager) UpsertDNSRecord(context.Context, auth.SessionUser, int64, types.DNSRecord) error {
	return nil
}
func (m *fakeDomainManager) DeleteDNSRecord(context.Context, auth.SessionUser, int64, int64) error {
	return nil
}
func (m *fakeDomainManager) ChangeSubscriptionPlans(context.Context, auth.SessionUser, []int64, int64) error {
	return nil
}
func (m *fakeDomainManager) ChangeSubscriptionSubscriber(context.Context, auth.SessionUser, []int64, int64) error {
	return nil
}

func (c *fakeCertificateIssuer) IssueCertificate(ctx context.Context, owner auth.SessionUser, domain string, issuer types.CertIssuer) (int64, error) {
	c.owner = owner
	c.domain = domain
	c.issuer = issuer
	return 7, c.err
}

type fakeDashboardReader struct {
	user   auth.SessionUser
	data   dashboard.Data
	err    error
	called bool
}

func (r *fakeDashboardReader) GetDashboard(ctx context.Context, user auth.SessionUser) (dashboard.Data, error) {
	r.user = user
	r.called = true
	return r.data, r.err
}

type fakeQuotaManager struct {
	owner                auth.SessionUser
	limits               controlquota.Limits
	plan                 controlquota.Plan
	planID               int64
	active               bool
	lifecycle            types.PlanLifecycleStatus
	customerUserID       int64
	customerReq          types.CreateCustomerReq
	customerStatus       string
	customerID           int64
	bulkCustomerIDs      []int64
	bulkSubscriptionIDs  []int64
	bulkResellerIDs      []int64
	bulkPlanIDs          []int64
	bulkAddonIDs         []int64
	bulkResellerPlanIDs  []int64
	subscriptionReq      types.CreateSubscriptionReq
	subscriptionWarning  string
	settings             controlquota.Settings
	err                  error
	called               bool
	planCalled           bool
	previewCalled        bool
	statusCalled         bool
	customerCalled       bool
	customerLoginCalled  bool
	customerStatusCalled bool
	subCalled            bool
	settingsCalled       bool
}

func (m *fakeQuotaManager) UpsertAccountQuota(ctx context.Context, owner auth.SessionUser, limits controlquota.Limits) error {
	m.owner = owner
	m.limits = limits
	m.called = true
	return m.err
}

func (m *fakeQuotaManager) UpsertPlan(ctx context.Context, owner auth.SessionUser, plan controlquota.Plan) (controlquota.Plan, error) {
	m.owner = owner
	m.plan = plan
	m.planCalled = true
	return plan, m.err
}

func (m *fakeQuotaManager) PreviewPlan(_ context.Context, owner auth.SessionUser, plan controlquota.Plan) (types.PlanPreview, error) {
	m.owner = owner
	m.plan = plan
	m.previewCalled = true
	return types.PlanPreview{Allowed: true}, m.err
}

func (m *fakeQuotaManager) DeletePlan(context.Context, auth.SessionUser, int64) error { return nil }

func (m *fakeQuotaManager) SetPlanActive(ctx context.Context, owner auth.SessionUser, planID int64, active bool) error {
	m.owner = owner
	m.planID = planID
	m.active = active
	m.statusCalled = true
	return m.err
}

func (m *fakeQuotaManager) SetPlanLifecycle(ctx context.Context, owner auth.SessionUser, planID int64, lifecycle types.PlanLifecycleStatus) error {
	m.owner = owner
	m.planID = planID
	m.lifecycle = lifecycle
	m.active = lifecycle == types.PlanLifecycleActive
	m.statusCalled = true
	return m.err
}

func (m *fakeQuotaManager) SetPlanStatuses(ctx context.Context, owner auth.SessionUser, planIDs []int64, active bool) error {
	m.owner = owner
	m.bulkPlanIDs = append([]int64(nil), planIDs...)
	m.active = active
	m.statusCalled = true
	if len(planIDs) > 0 {
		m.planID = planIDs[len(planIDs)-1]
	}
	return m.err
}

func (m *fakeQuotaManager) AssignSubscription(ctx context.Context, owner auth.SessionUser, customerUserID int64, planID int64) (controlquota.SubscriptionAssignment, error) {
	m.owner = owner
	m.customerUserID = customerUserID
	m.planID = planID
	m.subCalled = true
	return controlquota.SubscriptionAssignment{SubscriptionID: 77, CustomerUserID: customerUserID, PlanID: planID}, m.err
}

func (m *fakeQuotaManager) CreateCustomer(ctx context.Context, owner auth.SessionUser, req types.CreateCustomerReq) (types.Customer, error) {
	m.owner = owner
	m.customerReq = req
	m.customerCalled = true
	if m.customerID == 0 {
		m.customerID = 88
	}
	return types.Customer{ID: m.customerID, Email: req.Email, DisplayName: req.DisplayName, Status: "active"}, m.err
}

func (m *fakeQuotaManager) EnableCustomerLogin(ctx context.Context, owner auth.SessionUser, customerID int64, email string, password string) (types.Customer, error) {
	m.owner = owner
	m.customerID = customerID
	m.customerReq.Email = email
	m.customerReq.Password = password
	m.customerLoginCalled = true
	return types.Customer{ID: customerID, Email: email, Status: "active"}, m.err
}

func (m *fakeQuotaManager) SetCustomerStatus(ctx context.Context, owner auth.SessionUser, customerID int64, status string) error {
	m.owner = owner
	m.customerID = customerID
	m.customerStatus = status
	m.customerStatusCalled = true
	return m.err
}

func (m *fakeQuotaManager) SetCustomerStatuses(ctx context.Context, owner auth.SessionUser, customerIDs []int64, status string) error {
	m.owner = owner
	m.bulkCustomerIDs = append([]int64(nil), customerIDs...)
	m.customerStatus = status
	m.customerStatusCalled = true
	if len(customerIDs) > 0 {
		m.customerID = customerIDs[len(customerIDs)-1]
	}
	return m.err
}

func (m *fakeQuotaManager) SetSubscriptionStatus(ctx context.Context, owner auth.SessionUser, subscriptionID int64, status string) error {
	m.owner = owner
	m.customerID = subscriptionID
	m.customerStatus = status
	m.customerStatusCalled = true
	return m.err
}

func (m *fakeQuotaManager) SetSubscriptionStatuses(ctx context.Context, owner auth.SessionUser, subscriptionIDs []int64, status string) error {
	m.owner = owner
	m.bulkSubscriptionIDs = append([]int64(nil), subscriptionIDs...)
	m.customerStatus = status
	m.customerStatusCalled = true
	if len(subscriptionIDs) > 0 {
		m.customerID = subscriptionIDs[len(subscriptionIDs)-1]
	}
	return m.err
}

func (m *fakeQuotaManager) CreateSubscription(ctx context.Context, owner auth.SessionUser, req types.CreateSubscriptionReq) (types.SubscriptionSummary, error) {
	m.owner = owner
	m.subscriptionReq = req
	m.subCalled = true
	return types.SubscriptionSummary{ID: 77, CustomerID: req.CustomerID, PlanID: req.PlanID, SubscriptionName: req.SubscriptionName, Status: "active", Warning: m.subscriptionWarning}, m.err
}

func (m *fakeQuotaManager) UpdateSettings(ctx context.Context, owner auth.SessionUser, settings controlquota.Settings) error {
	m.owner = owner
	m.settings = settings
	m.settingsCalled = true
	return m.err
}

func (m *fakeQuotaManager) UpdateCurrency(_ context.Context, owner auth.SessionUser, code string) error {
	m.owner = owner
	m.settings.Currency = code
	return m.err
}

func (m *fakeQuotaManager) CreateReseller(context.Context, auth.SessionUser, types.CreateCustomerReq, int64) (types.Reseller, error) {
	return types.Reseller{ID: 91}, m.err
}
func (m *fakeQuotaManager) SetResellerStatus(context.Context, auth.SessionUser, int64, string) error {
	return m.err
}
func (m *fakeQuotaManager) SetResellerStatuses(ctx context.Context, owner auth.SessionUser, ids []int64, status string) error {
	m.bulkResellerIDs = append([]int64(nil), ids...)
	return m.err
}
func (m *fakeQuotaManager) UpsertResellerPlan(_ context.Context, _ auth.SessionUser, p types.ResellerPlan) (types.ResellerPlan, error) {
	if p.ID == 0 {
		p.ID = 92
	}
	return p, m.err
}
func (m *fakeQuotaManager) SetResellerPlanStatuses(_ context.Context, _ auth.SessionUser, ids []int64, _ bool) error {
	m.bulkResellerPlanIDs = append([]int64(nil), ids...)
	return m.err
}
func (m *fakeQuotaManager) TransferCustomer(context.Context, auth.SessionUser, int64, int64) error {
	return m.err
}
func (m *fakeQuotaManager) UpsertAddonPlan(_ context.Context, _ auth.SessionUser, a types.AddonPlan) (types.AddonPlan, error) {
	if a.ID == 0 {
		a.ID = 93
	}
	return a, m.err
}
func (m *fakeQuotaManager) SetAddonPlanStatuses(_ context.Context, _ auth.SessionUser, ids []int64, _ bool) error {
	m.bulkAddonIDs = append([]int64(nil), ids...)
	return m.err
}
func (m *fakeQuotaManager) SetSubscriptionAddons(context.Context, auth.SessionUser, int64, []int64) error {
	return m.err
}
func (m *fakeQuotaManager) SyncSubscription(context.Context, auth.SessionUser, int64) error {
	return m.err
}
func (m *fakeQuotaManager) SetSubscriptionMode(context.Context, auth.SessionUser, int64, string, types.SubscriptionEntitlements) error {
	return m.err
}

type fakePhase6Manager struct {
	backupOwner           auth.SessionUser
	backupResourceOwnerID int64
	backupReq             types.CreateBackupReq
	webmailOwner          auth.SessionUser
	webmailDomain         string
	dnsOwner              auth.SessionUser
	dnsDomain             string
	dnsAddress            string
	reconcileOwner        auth.SessionUser
	adminerOwner          auth.SessionUser
	restoreOwner          auth.SessionUser
	restore               types.RestoreRequest
	err                   error
}

type fakeWorkspaceService struct {
	results          []types.SearchResult
	actor            auth.SessionUser
	query            string
	searchCustomerID int64
	audits           []types.AuditEvent
}

func (s *fakeWorkspaceService) Search(_ context.Context, actor auth.SessionUser, query string, _ int, customerID int64) ([]types.SearchResult, error) {
	s.actor = actor
	s.query = query
	s.searchCustomerID = customerID
	return s.results, nil
}
func (s *fakeWorkspaceService) RecordAudit(_ context.Context, event types.AuditEvent) error {
	s.audits = append(s.audits, event)
	return nil
}
func (s *fakeWorkspaceService) CustomerIDForSubscription(context.Context, int64) (int64, error) {
	return 88, nil
}
func (s *fakeWorkspaceService) CustomerIDForDomain(context.Context, string) (int64, error) {
	return 88, nil
}
func (s *fakeWorkspaceService) CustomerIDForBackup(context.Context, int64) (int64, error) {
	return 88, nil
}

func (m *fakePhase6Manager) CreateBackupFor(ctx context.Context, owner auth.SessionUser, resourceOwnerID int64, req types.CreateBackupReq) (int64, error) {
	m.backupOwner = owner
	m.backupResourceOwnerID = resourceOwnerID
	m.backupReq = req
	return 101, nil
}

func (m *fakePhase6Manager) ConfigureWebmail(ctx context.Context, owner auth.SessionUser, domain string) (int64, error) {
	m.webmailOwner = owner
	m.webmailDomain = domain
	return 102, m.err
}

func (m *fakePhase6Manager) ConfigureDNS(ctx context.Context, owner auth.SessionUser, domain string, address string) (int64, error) {
	m.dnsOwner = owner
	m.dnsDomain = domain
	m.dnsAddress = address
	return 103, nil
}

func (m *fakePhase6Manager) ReconcileSystem(ctx context.Context, owner auth.SessionUser) (int64, error) {
	m.reconcileOwner = owner
	return 104, nil
}

func (m *fakePhase6Manager) CreateAdminerToken(ctx context.Context, owner auth.SessionUser) (types.AdminerSSO, error) {
	m.adminerOwner = owner
	return types.AdminerSSO{Token: "adminer-token", ExpiresAtUnix: 1770000000}, nil
}

func (m *fakePhase6Manager) RestoreBackup(ctx context.Context, owner auth.SessionUser, req types.RestoreRequest) (int64, error) {
	m.restoreOwner = owner
	m.restore = req
	return 105, nil
}

func TestLoginSuccessSetsSecureCookieAndShowsAdminDashboard(t *testing.T) {
	handler, sessions := newTestHandler(t, auth.RoleAdmin)

	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
	if cookie.Name != SessionCookieName {
		t.Fatalf("cookie name = %q, want %q", cookie.Name, SessionCookieName)
	}
	if !cookie.Secure {
		t.Fatal("session cookie is not Secure")
	}
	if !cookie.HttpOnly {
		t.Fatal("session cookie is not HttpOnly")
	}
	if cookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("SameSite = %v, want Lax", cookie.SameSite)
	}
	if sessions.tokenHash == cookie.Value {
		t.Fatal("raw cookie value was stored instead of a token hash")
	}

	req := httptest.NewRequest(http.MethodGet, "https://panel.test/?legacy=1", nil)
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/dashboard" {
		t.Fatalf("GET /?legacy=1 status=%d location=%q, want 303 -> /dashboard", rec.Code, rec.Header().Get("Location"))
	}

	req = httptest.NewRequest(http.MethodGet, "https://panel.test/dashboard", nil)
	addAuthenticatedCookie(req, cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /dashboard status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "np-routed-layout") || !strings.Contains(rec.Body.String(), "Provider") {
		t.Fatalf("dashboard body missing routed admin shell:\n%s", rec.Body.String())
	}
}

func TestLoginFormLinksEmbeddedStylesheet(t *testing.T) {
	handler, _ := newTestHandler(t, auth.RoleAdmin)
	req := httptest.NewRequest(http.MethodGet, "https://panel.test/login", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /login status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `href="`+web.AssetURL("signin.css")+`"`) {
		t.Fatalf("login page does not link embedded stylesheet:\n%s", body)
	}
	if !strings.Contains(body, `src="`+web.AssetURL("signin.js")+`"`) {
		t.Fatalf("login page does not link embedded script:\n%s", body)
	}
	// Signing in must stay light: the panel's own files load after it.
	for _, heavy := range []string{"app.css", "app.js", "interaction.js"} {
		if strings.Contains(body, web.AssetURL(heavy)) {
			t.Errorf("login page still loads %s", heavy)
		}
	}
}

func TestEmbeddedStylesheetIsServedByPanel(t *testing.T) {
	handler, _ := newTestHandler(t, auth.RoleAdmin)
	req := httptest.NewRequest(http.MethodGet, "https://panel.test/assets/app.css", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /assets/app.css status = %d, want 200", rec.Code)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "text/css") {
		t.Fatalf("Content-Type = %q, want text/css", contentType)
	}
	if body := rec.Body.String(); !strings.Contains(body, "--np-bg") || !strings.Contains(body, ".np-app") {
		t.Fatalf("embedded stylesheet missing expected UI tokens/classes:\n%s", body)
	}
	if body := rec.Body.String(); !strings.Contains(body, ".np-routed-layout") || !strings.Contains(body, ".np-mobile-scrim") || !strings.Contains(body, ".np-object-list") {
		t.Fatalf("embedded stylesheet missing routed responsive workspace rules:\n%s", body)
	}
	if body := rec.Body.String(); !strings.Contains(body, ".np-capacity-layout") || !strings.Contains(body, ".np-global-search") {
		t.Fatalf("embedded stylesheet missing reference subscription shell rules:\n%s", body)
	}
	if body := rec.Body.String(); !strings.Contains(body, "overflow-y:auto") || !strings.Contains(body, "overscroll-behavior:contain") {
		t.Fatalf("embedded stylesheet missing scrollable sidebar rules:\n%s", body)
	}
	if body := rec.Body.String(); !strings.Contains(body, "#a6389e") ||
		!strings.Contains(body, "#6503a6") ||
		!strings.Contains(body, ".np-routed{color:var(--np-ink)") ||
		!strings.Contains(body, ".np-routed-page-head p{color:var(--np-muted)") {
		t.Fatalf("embedded stylesheet missing Nakroteck tokens or operator readability rules:\n%s", body)
	}
}

func TestEmbeddedScriptIsServedByPanel(t *testing.T) {
	handler, _ := newTestHandler(t, auth.RoleAdmin)
	req := httptest.NewRequest(http.MethodGet, "https://panel.test/assets/app.js", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /assets/app.js status = %d, want 200", rec.Code)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "javascript") {
		t.Fatalf("Content-Type = %q, want javascript", contentType)
	}
	body := rec.Body.String()
	for _, want := range []string{"nakpanel", "data-np-theme-toggle", "data-np-dialog-open", "X-Nakpanel-SPA", "X-Nakpanel-CSRF"} {
		if !strings.Contains(body, want) {
			t.Fatalf("embedded script missing %q:\n%s", want, body)
		}
	}
}

func TestBundledLucideSpriteIsServedByPanel(t *testing.T) {
	handler, _ := newTestHandler(t, auth.RoleAdmin)
	req := httptest.NewRequest(http.MethodGet, "https://panel.test/assets/icons.svg", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /assets/icons.svg status = %d, want 200", rec.Code)
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.Contains(contentType, "image/svg+xml") {
		t.Fatalf("Content-Type = %q, want image/svg+xml", contentType)
	}
	for _, marker := range []string{"Lucide static", `symbol id="search"`, `symbol id="shield"`, `symbol id="pause"`} {
		if !strings.Contains(rec.Body.String(), marker) {
			t.Fatalf("icon sprite missing %q", marker)
		}
	}
}

func TestEmbeddedAssetsDoNotExposeDirectoryListing(t *testing.T) {
	handler, _ := newTestHandler(t, auth.RoleAdmin)
	req := httptest.NewRequest(http.MethodGet, "https://panel.test/assets/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /assets/ status = %d, want 404; body:\n%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `<a href="app.css">`) || strings.Contains(rec.Body.String(), `<a href="app.js">`) {
		t.Fatalf("GET /assets/ exposed asset listing:\n%s", rec.Body.String())
	}
}

func TestEmbeddedAssetsRejectUnexpectedPathsAndMethods(t *testing.T) {
	handler, _ := newTestHandler(t, auth.RoleAdmin)
	tests := []struct {
		name   string
		method string
		target string
		want   int
	}{
		{
			name:   "missing asset",
			method: http.MethodGet,
			target: "https://panel.test/assets/missing.css",
			want:   http.StatusNotFound,
		},
		{
			name:   "stylesheet as directory",
			method: http.MethodGet,
			target: "https://panel.test/assets/app.css/",
			want:   http.StatusNotFound,
		},
		{
			name:   "post stylesheet",
			method: http.MethodPost,
			target: "https://panel.test/assets/app.css",
			want:   http.StatusMethodNotAllowed,
		},
		{
			name:   "post script",
			method: http.MethodPost,
			target: "https://panel.test/assets/app.js",
			want:   http.StatusMethodNotAllowed,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			req := httptest.NewRequest(test.method, test.target, nil)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != test.want {
				t.Fatalf("%s %s status = %d, want %d; body:\n%s", test.method, test.target, rec.Code, test.want, rec.Body.String())
			}
			if body := rec.Body.String(); strings.Contains(body, "--np-bg") || strings.Contains(body, ".np-app") || strings.Contains(body, "data-np-theme-toggle") {
				t.Fatalf("%s %s exposed asset body:\n%s", test.method, test.target, body)
			}
		})
	}
}

func TestAdminDashboardRendersOperationalInventoryAndForms(t *testing.T) {
	expiresAt := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	reader := &fakeDashboardReader{
		data: dashboard.Data{
			Sites: []dashboard.Site{{
				Username:     "npdemo",
				Domain:       "example.test",
				PHPVersion:   "8.3",
				Status:       "active",
				TLSStatus:    "active",
				TLSIssuer:    "local-self-signed",
				TLSExpiresAt: dashboard.NullableTime{Time: expiresAt, Valid: true},
			}},
			Databases: []dashboard.Database{{
				Engine:    "mariadb",
				Name:      "np_demo",
				User:      "np_demo_user",
				Status:    "failed",
				LastError: "access denied",
			}},
		},
	}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{
		SiteCreator:       &fakeSiteCreator{},
		DatabaseCreator:   &fakeDatabaseCreator{},
		CertificateIssuer: &fakeCertificateIssuer{},
		DashboardReader:   reader,
	})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	for _, tc := range []struct {
		path string
		want []string
	}{
		{path: "/sites", want: []string{"example.test", `href="/sites/new`}},
		{path: "/certificates", want: []string{"local-self-signed", "1 Oct 2026", `action="/certificates"`}},
		{path: "/databases", want: []string{"Databases", "np_demo", "np_demo_user", "access denied", "Technical details", "Not linked to a website"}},
	} {
		req := httptest.NewRequest(http.MethodGet, "https://panel.test"+tc.path, nil)
		addAuthenticatedCookie(req, cookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", tc.path, rec.Code)
		}
		if !reader.called || reader.user.Role != auth.RoleAdmin {
			t.Fatalf("dashboard reader called=%v user=%#v, want admin user", reader.called, reader.user)
		}
		body := rec.Body.String()
		for _, want := range tc.want {
			if !strings.Contains(body, want) {
				t.Fatalf("GET %s body missing %q:\n%s", tc.path, want, body)
			}
		}
	}
}

func TestAdminDashboardRendersMobileTableLabels(t *testing.T) {
	reader := &fakeDashboardReader{
		data: dashboard.Data{
			Sites: []dashboard.Site{{
				Username:   "npdemo",
				Domain:     "example.test",
				PHPVersion: "8.3",
				Status:     "active",
			}},
			Databases: []dashboard.Database{{
				Engine: "mariadb",
				Name:   "np_demo",
				User:   "np_demo_user",
				Status: "active",
			}},
		},
	}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{DashboardReader: reader})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	for _, tc := range []struct {
		path string
		want []string
	}{
		{path: "/certificates", want: []string{`data-label="Domain"`, `example.test`, `data-label="Status"`}},
		{path: "/databases", want: []string{`data-label="Database"><span><strong class="np-table-value">np_demo</strong><small>MariaDB`, `data-label="Website"`, `data-label="User"><span class="np-table-value">np_demo_user`, `data-label="Status"`}},
	} {
		req := httptest.NewRequest(http.MethodGet, "https://panel.test"+tc.path, nil)
		addAuthenticatedCookie(req, cookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", tc.path, rec.Code)
		}
		body := rec.Body.String()
		for _, want := range tc.want {
			if !strings.Contains(body, want) {
				t.Fatalf("GET %s body missing responsive table label %q:\n%s", tc.path, want, body)
			}
		}
	}
}

func TestDashboardNoticeToneDistinguishesFailures(t *testing.T) {
	for _, test := range []struct {
		code string
		want string
	}{
		{code: "wordpress-install-queued", want: "success"},
		{code: "wordpress-input-error", want: "error"},
		{code: "wordpress-disabled", want: "error"},
		{code: "wordpress-limit-reached", want: "error"},
		{code: "wordpress-resource-limit", want: "error"},
		{code: "wordpress-conflict", want: "error"},
		{code: "wordpress-unavailable", want: "error"},
		{code: "wordpress-operation-failed", want: "error"},
		{code: "", want: ""},
	} {
		if got := dashboardNoticeTone(test.code); got != test.want {
			t.Errorf("dashboardNoticeTone(%q) = %q, want %q", test.code, got, test.want)
		}
	}
}

func TestAdminCanUsePhase6Actions(t *testing.T) {
	manager := &fakePhase6Manager{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{Phase6Manager: manager})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	tests := []struct {
		name           string
		target         string
		form           url.Values
		locationPrefix string
		check          func(t *testing.T)
	}{
		{
			name:           "backup",
			target:         "https://panel.test/backups",
			form:           url.Values{"domain": {"example.test"}, "owner_user_id": {"2"}},
			locationPrefix: "/backups?notice=",
			check: func(t *testing.T) {
				if manager.backupOwner.Role != auth.RoleAdmin || manager.backupResourceOwnerID != 2 || manager.backupReq.Domain != "example.test" {
					t.Fatalf("backup request = owner:%#v resourceOwner:%d req:%#v", manager.backupOwner, manager.backupResourceOwnerID, manager.backupReq)
				}
			},
		},
		{
			name:           "webmail",
			target:         "https://panel.test/webmail",
			form:           url.Values{"domain": {"example.test"}},
			locationPrefix: "/mail?notice=",
			check: func(t *testing.T) {
				if manager.webmailOwner.Role != auth.RoleAdmin || manager.webmailDomain != "example.test" {
					t.Fatalf("webmail request = owner:%#v domain:%q", manager.webmailOwner, manager.webmailDomain)
				}
			},
		},
		{
			name:           "dns",
			target:         "https://panel.test/dns",
			form:           url.Values{"domain": {"example.test"}, "address": {"192.0.2.10"}},
			locationPrefix: "/sites?notice=",
			check: func(t *testing.T) {
				if manager.dnsOwner.Role != auth.RoleAdmin || manager.dnsDomain != "example.test" || manager.dnsAddress != "192.0.2.10" {
					t.Fatalf("dns request = owner:%#v domain:%q address:%q", manager.dnsOwner, manager.dnsDomain, manager.dnsAddress)
				}
			},
		},
		{
			name:           "reconcile",
			target:         "https://panel.test/reconcile",
			form:           url.Values{},
			locationPrefix: "/tools-settings?notice=",
			check: func(t *testing.T) {
				if manager.reconcileOwner.Role != auth.RoleAdmin {
					t.Fatalf("reconcile owner = %#v, want admin", manager.reconcileOwner)
				}
			},
		},
		{
			name:           "restore",
			target:         "https://panel.test/restores",
			form:           url.Values{"backup_id": {"7"}},
			locationPrefix: "/backups?notice=",
			check: func(t *testing.T) {
				if manager.restoreOwner.Role != auth.RoleAdmin || manager.restore.BackupID != 7 {
					t.Fatalf("restore owner=%#v backup=%d, want admin and backup 7", manager.restoreOwner, manager.restore.BackupID)
				}
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, test.target, strings.NewReader(test.form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			addAuthenticatedCookie(req, cookie)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusSeeOther {
				t.Fatalf("POST %s status = %d, want 303; body:\n%s", test.target, rec.Code, rec.Body.String())
			}
			locationPrefix := test.locationPrefix
			if locationPrefix == "" {
				locationPrefix = "/?notice="
			}
			if location := rec.Header().Get("Location"); !strings.HasPrefix(location, locationPrefix) {
				t.Fatalf("Location = %q, want %q prefix", location, locationPrefix)
			}
			test.check(t)
		})
	}
}

func TestAdminerRouteRedirectsWithoutIssuingToken(t *testing.T) {
	manager := &fakePhase6Manager{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{Phase6Manager: manager})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	req := httptest.NewRequest(http.MethodGet, "https://panel.test/db", nil)
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/databases?notice=database-select" {
		t.Fatalf("GET /db status = %d, want selection redirect; body:\n%s", rec.Code, rec.Body.String())
	}
	if manager.adminerOwner.Role != "" {
		t.Fatal("legacy token issuer was called")
	}
	if strings.Contains(rec.Body.String(), "adminer-token") {
		t.Fatal("legacy token was displayed")
	}
}

func TestAdminDashboardRendersPhase6Operations(t *testing.T) {
	createdAt := time.Date(2026, 7, 7, 13, 0, 0, 0, time.UTC)
	reader := &fakeDashboardReader{
		data: dashboard.Data{
			Sites:         []dashboard.Site{{ID: 5, Domain: "example.test", Status: "active", SubscriptionID: 20}},
			Subscriptions: []types.SubscriptionSummary{{ID: 20, Status: "active", AllowBackups: true, MaxBackups: 24, BackupStorageMB: 4096}},
			Phase6: dashboard.Phase6Data{
				Backups: []dashboard.Backup{{
					ID:          1,
					SiteID:      5,
					TargetName:  "example.test",
					Status:      "active",
					ArchivePath: "/var/lib/nakpanel/backups/example.tar.gz",
					SizeBytes:   42,
					CreatedAt:   createdAt,
				}},
				Restores: []dashboard.RestoreRun{{
					BackupID:   1,
					TargetName: "example.test",
					Status:     "blocked",
					LastError:  "operator approval required",
					CreatedAt:  createdAt,
				}},
				WebmailHosts: []dashboard.WebmailHost{{
					Hostname:   "webmail.example.test",
					Status:     "active",
					ConfigPath: "/etc/nginx/sites-available/webmail.example.test.conf",
					CreatedAt:  createdAt,
				}},
				DNSZones: []dashboard.DNSZone{{
					Domain:    "example.test",
					Address:   "192.0.2.10",
					Serial:    2026070701,
					Status:    "active",
					ZonePath:  "/etc/bind/nakpanel/zones/db.example.test",
					CreatedAt: createdAt,
				}},
				Reconciliations: []dashboard.ReconciliationRun{{
					ID:         7,
					Status:     "active",
					SitesTotal: 1,
					SitesOK:    1,
					CreatedAt:  createdAt,
				}},
			},
		},
	}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{
		DashboardReader: reader,
		Phase6Manager:   &fakePhase6Manager{},
	})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	for _, tc := range []struct {
		path string
		want []string
	}{
		{path: "/backups", want: []string{"Backups", `action="/backups"`, `action="/restores"`, "example.test"}},
		{path: "/activity", want: []string{"Activity"}},
	} {
		req := httptest.NewRequest(http.MethodGet, "https://panel.test"+tc.path, nil)
		addAuthenticatedCookie(req, cookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", tc.path, rec.Code)
		}
		body := rec.Body.String()
		for _, want := range tc.want {
			if !strings.Contains(body, want) {
				t.Fatalf("GET %s body missing %q:\n%s", tc.path, want, body)
			}
		}
	}
}

func TestClientCannotUsePhase6Actions(t *testing.T) {
	manager := &fakePhase6Manager{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{Phase6Manager: manager})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")

	for _, target := range []string{
		"https://panel.test/backups",
		"https://panel.test/dns",
		"https://panel.test/reconcile",
		"https://panel.test/restores",
	} {
		req := httptest.NewRequest(http.MethodPost, target, strings.NewReader("domain=example.test&address=192.0.2.10"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		addAuthenticatedCookie(req, cookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Fatalf("POST %s status = %d, want 403", target, rec.Code)
		}
	}

	req := httptest.NewRequest(http.MethodPost, "https://panel.test/webmail", strings.NewReader("domain=example.test"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || manager.webmailOwner.Role != auth.RoleClient {
		t.Fatalf("client webmail status=%d owner=%#v, want 303 client", rec.Code, manager.webmailOwner)
	}

	req = httptest.NewRequest(http.MethodGet, "https://panel.test/db", nil)
	addAuthenticatedCookie(req, cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("GET /db status = %d, want 303", rec.Code)
	}
	if manager.backupReq.Domain != "" || manager.webmailDomain != "example.test" || manager.dnsDomain != "" || manager.reconcileOwner.Role != "" || manager.adminerOwner.Role != "" || manager.restoreOwner.Role != "" {
		t.Fatalf("client invoked phase6 manager: %#v", manager)
	}
}

func TestCrossSiteAdminPostIsRejected(t *testing.T) {
	manager := &fakePhase6Manager{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{Phase6Manager: manager})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	req := httptest.NewRequest(http.MethodPost, "https://panel.test/backups", strings.NewReader("domain=example.test"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "https://attacker.test")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-site POST status = %d, want 403", rec.Code)
	}
	if manager.backupReq.Domain != "" {
		t.Fatalf("cross-site POST invoked backup manager: %#v", manager)
	}
}

func TestAdminDashboardHidesUnavailableActionForms(t *testing.T) {
	reader := &fakeDashboardReader{
		data: dashboard.Data{
			Sites:     []dashboard.Site{{Domain: "example.test", Status: "active"}},
			Databases: []dashboard.Database{{Name: "np_demo", Status: "active"}},
		},
	}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{DashboardReader: reader})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	for _, tc := range []struct {
		path     string
		want     string
		unwanted string
	}{
		{path: "/sites", want: "example.test", unwanted: `href="/sites/new`},
		{path: "/certificates", want: "example.test", unwanted: `action="/certificates"`},
		{path: "/databases", want: "np_demo", unwanted: `action="/databases"`},
	} {
		req := httptest.NewRequest(http.MethodGet, "https://panel.test"+tc.path, nil)
		addAuthenticatedCookie(req, cookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", tc.path, rec.Code)
		}
		body := rec.Body.String()
		if !strings.Contains(body, tc.want) {
			t.Fatalf("GET %s body missing inventory %q:\n%s", tc.path, tc.want, body)
		}
		if strings.Contains(body, tc.unwanted) {
			t.Fatalf("GET %s body rendered unavailable form %q:\n%s", tc.path, tc.unwanted, body)
		}
	}
}

func TestAdminDashboardRendersQuotaManagement(t *testing.T) {
	reader := &fakeDashboardReader{
		data: dashboard.Data{
			Quotas: []controlquota.Summary{{
				UserID:         2,
				Email:          "client@nakpanel.test",
				Role:           "client",
				HasQuota:       true,
				PlanID:         10,
				PlanName:       "Starter",
				SubscriptionID: 20,
				Limits:         controlquota.Limits{UserID: 2, MaxSites: 2, MaxDatabases: 1, MaxBackups: 3, BackupStorageMB: 20, SiteDiskQuotaMB: 512, PHPFPMMaxChildren: 3, PHPMemoryMB: 128},
				Usage:          controlquota.Usage{UserID: 2, Sites: 1, Domains: 1, Databases: 1, Backups: 2, BackupStorageBytes: 4096},
			}},
			Plans: []controlquota.Plan{{
				ID:                  10,
				Name:                "Starter",
				DiskMB:              5120,
				MaxSites:            1,
				MaxDatabases:        2,
				MaxBackups:          7,
				PHPFPMMaxChildren:   3,
				PHPMemoryMB:         128,
				AllowDNS:            true,
				BackupRetentionDays: 7,
				IsActive:            true,
			}},
			Customers: []types.Customer{{
				ID:          88,
				LoginUserID: 2,
				Email:       "client@nakpanel.test",
				DisplayName: "Client Contact",
				Status:      "active",
			}},
			Subscriptions: []types.SubscriptionSummary{{
				ID:               20,
				CustomerID:       88,
				CustomerUserID:   2,
				CustomerEmail:    "client@nakpanel.test",
				CustomerName:     "Client Contact",
				PlanID:           10,
				PlanName:         "Starter",
				SubscriptionName: "client.example.test",
				Status:           "active",
				MaxSites:         2,
			}},
			Settings:        controlquota.Settings{OversellPolicy: controlquota.OversellPolicyWarn, ServerDiskCapacityMB: 10000},
			CommittedDiskMB: 5120,
		},
	}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{
		DashboardReader: reader,
		QuotaManager:    &fakeQuotaManager{},
	})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	for _, tc := range []struct {
		path string
		want []string
	}{
		{
			path: "/subscriptions",
			want: []string{
				"Subscriptions",
				"Add subscription",
				`data-np-bulk-all`,
				`data-np-bulk-check`,
				`data-email="client@nakpanel.test"`,
				`data-plan="Starter"`,
				"Starter",
				`name="plan_id"`,
				"client@nakpanel.test",
			},
		},
		{
			path: "/tools-settings/capacity",
			want: []string{
				"Capacity &amp; overselling",
				"Starter",
				`action="/plans/status"`,
				`action="/settings/oversell"`,
			},
		},
	} {
		req := httptest.NewRequest(http.MethodGet, "https://panel.test"+tc.path, nil)
		addAuthenticatedCookie(req, cookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", tc.path, rec.Code)
		}
		body := rec.Body.String()
		for _, want := range tc.want {
			if !strings.Contains(body, want) {
				t.Fatalf("GET %s body missing %q:\n%s", tc.path, want, body)
			}
		}
		if strings.Contains(body, `action="/quotas"`) || strings.Contains(body, "Account quotas") {
			t.Fatalf("GET %s exposed legacy quota form:\n%s", tc.path, body)
		}
	}
}

func TestAdminDashboardRendersPrototypeShellAndCreateGateData(t *testing.T) {
	reader := &fakeDashboardReader{
		data: dashboard.Data{
			Sites: []dashboard.Site{{
				Username:   "npdemo",
				Domain:     "example.test",
				PHPVersion: "8.3",
				Status:     "active",
			}},
			Quotas: []controlquota.Summary{{
				UserID:         2,
				Email:          "client@nakpanel.test",
				Role:           "client",
				HasQuota:       true,
				PlanName:       "Starter",
				SubscriptionID: 20,
				Limits:         controlquota.Limits{UserID: 2, MaxSites: 2, StorageMB: 5120, SiteDiskQuotaMB: 5120, PHPFPMMaxChildren: 3, PHPMemoryMB: 128},
				Usage:          controlquota.Usage{UserID: 2, Sites: 2, Domains: 2},
			}},
			Plans: []controlquota.Plan{{
				ID:                  10,
				Name:                "Starter",
				Description:         "Single site",
				DiskMB:              5120,
				MaxSites:            2,
				MaxDatabases:        2,
				MaxBackups:          7,
				PHPFPMMaxChildren:   3,
				PHPMemoryMB:         128,
				SiteDiskQuotaMB:     5120,
				AllowDNS:            true,
				BackupRetentionDays: 7,
				IsActive:            true,
			}},
			Customers: []types.Customer{{
				ID:          88,
				LoginUserID: 2,
				Email:       "client@nakpanel.test",
				DisplayName: "Client Contact",
				Status:      "active",
			}},
			Subscriptions: []types.SubscriptionSummary{{
				ID:               20,
				CustomerID:       88,
				CustomerUserID:   2,
				CustomerEmail:    "client@nakpanel.test",
				CustomerName:     "Client Contact",
				PlanID:           10,
				PlanName:         "Starter",
				SubscriptionName: "client.example.test",
				Status:           "active",
				MaxSites:         2,
				SitesUsed:        2,
				DomainsUsed:      2,
			}},
			Settings:        controlquota.Settings{OversellPolicy: controlquota.OversellPolicyWarn, ServerDiskCapacityMB: 10000},
			CommittedDiskMB: 5120,
		},
	}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{
		SiteCreator:     &fakeSiteCreator{},
		DashboardReader: reader,
		QuotaManager:    &fakeQuotaManager{},
	})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	for _, tc := range []struct {
		path string
		want []string
	}{
		{
			path: "/dashboard",
			want: []string{
				`class="np-routed-layout"`,
				`panel.test`,
				`href="/dashboard"`,
				`href="/sites"`,
				`href="/subscriptions"`,
				`class="np-side-scope"`,
				`Provider`,
				`aria-label="Search Nakpanel"`,
				`data-np-palette-open`,
				`RA</span>`,
			},
		},
		{
			path: "/subscriptions",
			want: []string{
				`Add subscription`,
				`data-np-list-row`,
				`data-np-bulk-check`,
				`data-email="client@nakpanel.test"`,
				`data-plan="Starter"`,
			},
		},
		{
			path: "/tools-settings/capacity",
			want: []string{
				`Disk allocation`,
				`Committed to plans`,
				`Save capacity policy`,
				`name="oversell_policy" value="warn"`,
			},
		},
		{
			path: "/tools-settings/currency",
			want: []string{
				`action="/settings/currency"`,
				`<option value="USD" selected>USD · US dollar</option>`,
				`Saved prices keep their amount.`,
			},
		},
	} {
		req := httptest.NewRequest(http.MethodGet, "https://panel.test"+tc.path, nil)
		addAuthenticatedCookie(req, cookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", tc.path, rec.Code)
		}
		body := rec.Body.String()
		for _, want := range tc.want {
			if !strings.Contains(body, want) {
				t.Fatalf("GET %s shell missing %q:\n%s", tc.path, want, body)
			}
		}
	}
}

func TestAdminDashboardRendersSettingsDirectory(t *testing.T) {
	reader := &fakeDashboardReader{
		data: dashboard.Data{
			Plans: []controlquota.Plan{{
				ID:                  10,
				Name:                "Business",
				DiskMB:              20480,
				MaxSites:            10,
				MaxDatabases:        10,
				MaxBackups:          14,
				BackupStorageMB:     40960,
				PHPAllowlist:        "8.3,8.2",
				PHPFPMMaxChildren:   8,
				PHPMemoryMB:         256,
				AllowSSH:            true,
				AllowDNS:            true,
				BackupRetentionDays: 14,
				IsActive:            true,
			}},
			Settings:        controlquota.Settings{OversellPolicy: controlquota.OversellPolicyCap, ServerDiskCapacityMB: 512000},
			CommittedDiskMB: 245760,
			Phase6: dashboard.Phase6Data{
				Backups: []dashboard.Backup{{TargetName: "example.test", Status: "active", SizeBytes: 42}},
			},
		},
	}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{
		DashboardReader: reader,
		Phase6Manager:   &fakePhase6Manager{},
		QuotaManager:    &fakeQuotaManager{},
	})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	req := httptest.NewRequest(http.MethodGet, "https://panel.test/tools-settings", nil)
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /tools-settings status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"Tools &amp; Settings",
		"Server overview", "PHP runtimes", "Website applications", "Valkey cache",
		`href="/sites" data-np-settings-tool`, `href="/subscriptions" data-np-settings-tool`,
		"Website backups &amp; restore", "Server backups &amp; recovery",
		"Firewall", "SSH access", "MariaDB", "Scheduled tasks",
		`href="/tools-settings/databases"`, `href="/tools-settings/components"`,
		`href="/tools-settings/capacity"`, `href="/tools-settings/mail-server"`,
		`href="/activity?tab=history"`, `href="/activity?tab=tasks"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("settings hub missing %q:\n%s", want, body)
		}
	}
	for _, forbidden := range []string{`action="/settings/oversell"`, `action="/settings/mail"`, "Privileged agent op pending", "nftables preview", "Root terminal disabled"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("settings hub still renders placeholder %q", forbidden)
		}
	}
}

func TestClientDashboardDoesNotRenderSettingsHub(t *testing.T) {
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{
		DashboardReader: &fakeDashboardReader{},
		QuotaManager:    &fakeQuotaManager{},
	})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")

	req := httptest.NewRequest(http.MethodGet, "https://panel.test/dashboard", nil)
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /dashboard status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, unwanted := range []string{
		"Tools &amp; Settings",
		"Global PHP",
		"SSH Terminal",
	} {
		if strings.Contains(body, unwanted) {
			t.Fatalf("client dashboard rendered settings hub fragment %q:\n%s", unwanted, body)
		}
	}

}

func TestSettingsPagesAreAdminOnly(t *testing.T) {
	for _, role := range []auth.Role{auth.RoleClient, auth.RoleReseller} {
		handler, _ := newTestHandlerWithOptions(t, role, ServerOptions{DashboardReader: &fakeDashboardReader{}, QuotaManager: &fakeQuotaManager{}})
		password := "NakpanelClient!2026"
		if role == auth.RoleReseller {
			password = "NakpanelReseller!2026"
		}
		cookie := login(t, handler, string(role)+"@nakpanel.test", password)
		for _, path := range []string{"/tools-settings", "/tools-settings/capacity", "/tools-settings/mail-server", "/tools-settings/components"} {
			req := httptest.NewRequest(http.MethodGet, "https://panel.test"+path, nil)
			addAuthenticatedCookie(req, cookie)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Errorf("GET %s for %s status = %d, want 403", path, role, rec.Code)
			}
		}
	}
}

func TestSettingsFragmentLoadsOnlyRequiredData(t *testing.T) {
	for path, want := range map[string]dashboard.LoadSection{
		"/tools-settings":            dashboard.LoadPlansAndSettings,
		"/tools-settings/capacity":   dashboard.LoadPlansAndSettings | dashboard.LoadQuotas,
		"/tools-settings/components": 0,
		"/tools-settings/services":   0, "/tools-settings/mail-server": 0, "/tools-settings/web-statistics": 0,
	} {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		if got := workspaceSections(r, "tools-settings", "", 0, false); got != want {
			t.Errorf("fragment %s loads %v, want %v", path, got, want)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/tools-settings/components", nil)
	if workspaceSections(req, "tools-settings", "", 0, true)&dashboard.LoadCapabilities != 0 {
		t.Error("the full components page should not also request cached capabilities")
	}
}

func TestComponentsRecheckLiveCapabilities(t *testing.T) {
	reader := &fakeDashboardReader{data: dashboard.Data{
		Capabilities: types.RuntimeCapabilities{ComposerAvailable: true, ComposerVersion: "cached-version"},
	}}
	probe := &fakePHPApplicationService{capabilities: types.RuntimeCapabilities{ComposerAvailable: true, ComposerVersion: "live-version"}}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{DashboardReader: reader, PHPApplications: probe})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
	for _, fail := range []bool{false, true} {
		probe.called = ""
		if fail {
			probe.err = errors.New("private agent failure")
		}
		req := httptest.NewRequest(http.MethodGet, "https://panel.test/tools-settings/components", nil)
		addAuthenticatedCookie(req, cookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		body := rec.Body.String()
		if rec.Code != http.StatusOK || probe.called != "capabilities" || strings.Contains(body, "cached-version") || strings.Contains(body, "private agent failure") {
			t.Fatalf("recheck failed=%t: status %d, probe %q or stale/sensitive response", fail, rec.Code, probe.called)
		}
		if strings.Contains(body, "live-version") == fail || strings.Contains(body, "Runtime checks did not finish") != fail {
			t.Fatalf("recheck failed=%t: expected fresh capabilities or an explicit unknown result", fail)
		}
	}
}

func TestNonAdminDashboardRendersOwnQuotaReadOnly(t *testing.T) {
	reader := &fakeDashboardReader{
		data: dashboard.Data{
			Subscriptions: []types.SubscriptionSummary{{
				ID:               20,
				CustomerUserID:   1,
				SubscriptionName: "client.example.test",
				PlanName:         "Starter",
				Status:           "active",
				MaxSites:         2,
				DomainsUsed:      1,
			}},
		},
	}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{DashboardReader: reader, QuotaManager: &fakeQuotaManager{}})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")

	req := httptest.NewRequest(http.MethodGet, "https://panel.test/subscriptions", nil)
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /subscriptions status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "client.example.test") || !strings.Contains(body, "1 of 2 websites") {
		t.Fatalf("client subscriptions missing own quota usage:\n%s", body)
	}
	if strings.Contains(body, `action="/quotas"`) {
		t.Fatalf("client subscriptions exposed quota form:\n%s", body)
	}
}

func TestAdminCanUpsertQuota(t *testing.T) {
	manager := &fakeQuotaManager{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{QuotaManager: manager})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	form := url.Values{
		"user_id":            {"2"},
		"max_sites":          {"3"},
		"max_databases":      {"4"},
		"storage_mb":         {"2048"},
		"max_backups":        {"5"},
		"backup_storage_mb":  {"4096"},
		"site_disk_quota_mb": {"512"},
		"php_max_children":   {"6"},
		"php_memory_mb":      {"256"},
	}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/quotas", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /quotas status = %d, want 303; body:\n%s", rec.Code, rec.Body.String())
	}
	want := controlquota.Limits{UserID: 2, MaxSites: 3, MaxDatabases: 4, StorageMB: 2048, MaxBackups: 5, BackupStorageMB: 4096, SiteDiskQuotaMB: 512, PHPFPMMaxChildren: 6, PHPMemoryMB: 256}
	if !manager.called || manager.owner.Role != auth.RoleAdmin || manager.limits != want {
		t.Fatalf("quota manager = called:%v owner:%#v limits:%#v, want %#v", manager.called, manager.owner, manager.limits, want)
	}
}

func TestClientCannotUpsertQuota(t *testing.T) {
	manager := &fakeQuotaManager{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{QuotaManager: manager})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")

	req := httptest.NewRequest(http.MethodPost, "https://panel.test/quotas", strings.NewReader("user_id=1&max_sites=1"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("POST /quotas status = %d, want 403", rec.Code)
	}
	if manager.called {
		t.Fatal("client quota upsert invoked manager")
	}
}

func TestAdminCanUpsertPlan(t *testing.T) {
	manager := &fakeQuotaManager{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{QuotaManager: manager})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	form := url.Values{
		"plan_id":               {"9"},
		"name":                  {"Launch"},
		"description":           {"Launch plan"},
		"price":                 {"12"},
		"disk_mb":               {"-1"},
		"max_sites":             {"3"},
		"max_databases":         {"4"},
		"bandwidth_mb":          {"-1"},
		"max_mailboxes":         {"0"},
		"allow_ssh":             {"true"},
		"allow_dns":             {"true"},
		"backup_retention_days": {"30"},
		"php_allowlist":         {"8.3,8.2"},
		"php_max_children":      {"6"},
		"php_memory_mb":         {"256"},
		"site_disk_quota_mb":    {"1024"},
		"max_backups":           {"7"},
		"backup_storage_mb":     {"4096"},
		"is_active":             {"true"},
	}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/plans", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /plans status = %d, want 303; body:\n%s", rec.Code, rec.Body.String())
	}
	if !manager.planCalled || manager.plan.ID != 9 || manager.plan.Name != "Launch" || !manager.plan.PriceCents.Valid || manager.plan.PriceCents.Int64 != 1200 {
		t.Fatalf("plan manager = called:%v plan:%#v", manager.planCalled, manager.plan)
	}
	if manager.plan.DiskMB != -1 || manager.plan.MaxSites != 3 || !manager.plan.AllowSSH || !manager.plan.AllowDNS || !manager.plan.IsActive {
		t.Fatalf("plan limits/options = %#v", manager.plan)
	}
}

func TestPlanPriceNamesTheFieldToCorrect(t *testing.T) {
	for raw, want := range map[string]int64{"": -1, "19": 1900, "19.50": 1950, "1,250": 125000} {
		req := httptest.NewRequest(http.MethodPost, "/plans", nil)
		req.Form = url.Values{"price": {raw}}
		price, err := parsePlanPrice(req)
		if err != nil || price.Valid != (want >= 0) || price.Valid && price.Int64 != want {
			t.Errorf("parsePlanPrice(%q) = %+v, %v", raw, price, err)
		}
	}
	req := httptest.NewRequest(http.MethodPost, "/plans", nil)
	req.Form = url.Values{"price": {"19.505"}}
	var input *types.InputError
	if _, err := parsePlanPrice(req); !errors.As(err, &input) || input.Field != "price" {
		t.Fatalf("a wrong price must name its field, got %v", err)
	}
}

func TestAdminChoosesTheCurrency(t *testing.T) {
	for _, test := range []struct {
		role            auth.Role
		email, password string
		want            int
		code            string
	}{
		{auth.RoleAdmin, "admin@nakpanel.test", "NakpanelAdmin!2026", http.StatusSeeOther, "GHS"},
		{auth.RoleClient, "client@nakpanel.test", "NakpanelClient!2026", http.StatusForbidden, ""},
	} {
		manager := &fakeQuotaManager{}
		handler, _ := newTestHandlerWithOptions(t, test.role, ServerOptions{QuotaManager: manager})
		cookie := login(t, handler, test.email, test.password)
		req := httptest.NewRequest(http.MethodPost, "https://panel.test/settings/currency", strings.NewReader("currency=GHS"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		addAuthenticatedCookie(req, cookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != test.want || manager.settings.Currency != test.code {
			t.Fatalf("%s: status %d currency %q, want %d and %q", test.role, rec.Code, manager.settings.Currency, test.want, test.code)
		}
	}
}

func TestPlanPreviewAcceptsBrowserMultipartForm(t *testing.T) {
	manager := &fakeQuotaManager{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{QuotaManager: manager})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for name, value := range map[string]string{"plan_id": "5", "name": "Pro", "lifecycle_status": "active"} {
		if err := form.WriteField(name, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/plans/preview", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("X-Nakpanel-SPA", "true")
	addAuthenticatedCookie(req, cookie)
	req.Header.Set("X-Nakpanel-CSRF", csrfToken(req))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !manager.previewCalled || manager.plan.ID != 5 || manager.plan.Name != "Pro" {
		t.Fatalf("multipart preview status=%d called=%v plan=%+v body=%q", rec.Code, manager.previewCalled, manager.plan, rec.Body.String())
	}
}

func TestAdminCanAssignSubscriptionAndUpdateOversellSettings(t *testing.T) {
	manager := &fakeQuotaManager{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{QuotaManager: manager})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	subForm := url.Values{"customer_user_id": {"2"}, "plan_id": {"10"}}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/subscriptions", strings.NewReader(subForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /subscriptions status = %d, want 303; body:\n%s", rec.Code, rec.Body.String())
	}
	if !manager.subCalled || manager.customerUserID != 2 || manager.planID != 10 {
		t.Fatalf("subscription call = called:%v customer:%d plan:%d", manager.subCalled, manager.customerUserID, manager.planID)
	}

	settingsForm := url.Values{"oversell_policy": {"cap"}, "server_disk_capacity_mb": {"50000"}, "valkey_capacity_mb": {"2048"}}
	req = httptest.NewRequest(http.MethodPost, "https://panel.test/settings/oversell", strings.NewReader(settingsForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /settings/oversell status = %d, want 303; body:\n%s", rec.Code, rec.Body.String())
	}
	if !manager.settingsCalled || manager.settings.OversellPolicy != controlquota.OversellPolicyCap || manager.settings.ServerDiskCapacityMB != 50000 || manager.settings.ValkeyCapacityMB != 2048 {
		t.Fatalf("settings call = called:%v settings:%#v", manager.settingsCalled, manager.settings)
	}
}

func TestNewCustomerSubscriptionMalformedPlanDoesNotCreateCustomer(t *testing.T) {
	for _, route := range []string{"/subscriptions", "/subscriptions/onboard"} {
		t.Run(route, func(t *testing.T) {
			manager := &fakeQuotaManager{}
			handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{QuotaManager: manager})
			cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
			form := url.Values{"customer_mode": {"new"}, "customer_email": {"owner@example.test"}, "plan_id": {"invalid"}}
			req := httptest.NewRequest(http.MethodPost, "https://panel.test"+route, strings.NewReader(form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			addAuthenticatedCookie(req, cookie)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if (rec.Code != http.StatusBadRequest && rec.Code != http.StatusSeeOther) || manager.customerCalled || manager.subCalled {
				t.Fatalf("status=%d customerCreated=%v subscriptionCreated=%v", rec.Code, manager.customerCalled, manager.subCalled)
			}
		})
	}
}

func TestAdminCanCreateContactCustomerAndSubscriptionTogether(t *testing.T) {
	manager := &fakeQuotaManager{customerID: 99}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{QuotaManager: manager})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	form := url.Values{
		"customer_mode":     {"new"},
		"customer_email":    {"owner@example.test"},
		"display_name":      {"Example Owner"},
		"company":           {"Example Co"},
		"enable_login":      {"false"},
		"subscription_name": {"example.test"},
		"plan_id":           {"10"},
	}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/subscriptions", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /subscriptions status = %d, want 303; body:\n%s", rec.Code, rec.Body.String())
	}
	if manager.customerCalled || manager.subscriptionReq.NewCustomer == nil {
		t.Fatal("subscription flow must create customer atomically through subscription request")
	}
	customerReq := manager.subscriptionReq.NewCustomer
	if customerReq.Email != "owner@example.test" || customerReq.DisplayName != "Example Owner" || customerReq.Company != "Example Co" || customerReq.EnableLogin {
		t.Fatalf("customer request = %#v", customerReq)
	}
	if !manager.subCalled || manager.subscriptionReq.CustomerID != 0 || manager.subscriptionReq.PlanID != 10 || manager.subscriptionReq.SubscriptionName != "example.test" {
		t.Fatalf("subscription request = called:%v req:%#v", manager.subCalled, manager.subscriptionReq)
	}
}

func TestClientCannotManagePlansSubscriptionsOrSettings(t *testing.T) {
	manager := &fakeQuotaManager{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{QuotaManager: manager})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")

	for _, target := range []string{
		"https://panel.test/plans",
		"https://panel.test/plans/status",
		"https://panel.test/subscriptions",
		"https://panel.test/settings/oversell",
	} {
		req := httptest.NewRequest(http.MethodPost, target, strings.NewReader("plan_id=1&customer_user_id=2&name=Starter&oversell_policy=warn&server_disk_capacity_mb=1"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		addAuthenticatedCookie(req, cookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Fatalf("POST %s status = %d, want 403", target, rec.Code)
		}
	}
	if manager.planCalled || manager.statusCalled || manager.subCalled || manager.settingsCalled {
		t.Fatalf("client invoked plan manager: %#v", manager)
	}
}

func TestAdminCanSetExplicitPlanLifecycle(t *testing.T) {
	manager := &fakeQuotaManager{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{QuotaManager: manager})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	req := httptest.NewRequest(http.MethodPost, "https://panel.test/plans/status", strings.NewReader("plan_id=17&lifecycle_status=draft"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /plans/status = %d, want 303; body=%s", rec.Code, rec.Body.String())
	}
	if !manager.statusCalled || manager.planID != 17 || manager.lifecycle != types.PlanLifecycleDraft {
		t.Fatalf("lifecycle mutation = called:%v plan:%d status:%q", manager.statusCalled, manager.planID, manager.lifecycle)
	}
}

// formErrorFromRecorder decodes the one-shot cookie a failed form POST sets.
func formErrorFromRecorder(rec *httptest.ResponseRecorder) string {
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name != FormErrorCookieName {
			continue
		}
		decoded, err := url.QueryUnescape(cookie.Value)
		if err != nil {
			return cookie.Value
		}
		return decoded
	}
	return ""
}

func TestOverQuotaCreateShowsClearBadRequest(t *testing.T) {
	creator := &fakeSiteCreator{err: controlquota.ErrExceeded}
	handler, _ := newTestHandlerWithSiteCreator(t, auth.RoleAdmin, creator)
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	req := httptest.NewRequest(http.MethodPost, "https://panel.test/sites", strings.NewReader("username=npdemo&domain=example.test&php_version=8.3"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	// The operator goes back to their form with the reason preserved, which is
	// the whole point: a bare 400 discarded everything they had typed.
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /sites status = %d, want 303", rec.Code)
	}
	message := formErrorFromRecorder(rec)
	if !strings.Contains(message, "reached its limit") {
		t.Fatalf("over-quota form error = %q, want the limit explained", message)
	}
	if location := rec.Header().Get("Location"); strings.Contains(location, "limit") {
		t.Fatalf("Location = %q, want the message kept out of the URL", location)
	}
}

func TestAdminDashboardRendersAllSiteErrorsSafely(t *testing.T) {
	reader := &fakeDashboardReader{
		data: dashboard.Data{
			Sites: []dashboard.Site{{
				ID:             7,
				SubscriptionID: 20,
				Username:       "npdemo",
				Domain:         "example.test",
				PHPVersion:     "8.3",
				Status:         "failed",
				LastError:      "site create failed",
				TLSStatus:      "failed",
				TLSLastError:   "<script>alert(1)</script>",
			}},
			Subscriptions: []types.SubscriptionSummary{{
				ID:               20,
				SubscriptionName: "sub.example.test",
				PlanName:         "Starter",
				Status:           "active",
			}},
			Databases: []dashboard.Database{{
				Name:      "np_demo",
				Status:    "failed",
				LastError: "db <script>alert(2)</script> failed",
			}},
		},
	}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{DashboardReader: reader})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	for _, tc := range []struct {
		path      string
		want      string
		forbidden string
	}{
		{path: "/sites/7?tab=ssl", want: "&lt;script&gt;alert(1)&lt;/script&gt;", forbidden: "<script>alert(1)</script>"},
		{path: "/databases", want: "&lt;script&gt;alert(2)&lt;/script&gt;", forbidden: "<script>alert(2)</script>"},
	} {
		req := httptest.NewRequest(http.MethodGet, "https://panel.test"+tc.path, nil)
		addAuthenticatedCookie(req, cookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", tc.path, rec.Code)
		}
		body := rec.Body.String()
		if !strings.Contains(body, tc.want) {
			t.Fatalf("GET %s body missing escaped error %q:\n%s", tc.path, tc.want, body)
		}
		if strings.Contains(body, tc.forbidden) {
			t.Fatalf("GET %s body rendered unescaped error %q:\n%s", tc.path, tc.forbidden, body)
		}
	}
}

func TestClientDashboardDoesNotLoadAdminInventory(t *testing.T) {
	reader := &fakeDashboardReader{
		data: dashboard.Data{
			Customers: []types.Customer{{ID: 99, DisplayName: "Admin Only Customer", Email: "secret-customer@example.test"}},
			Plans:     []controlquota.Plan{{ID: 1, Name: "AdminInternalPlan"}},
		},
	}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{DashboardReader: reader})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")

	req := httptest.NewRequest(http.MethodGet, "https://panel.test/dashboard", nil)
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /dashboard status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, secret := range []string{"Admin Only Customer", "secret-customer@example.test", "AdminInternalPlan", "System pulse"} {
		if strings.Contains(body, secret) {
			t.Fatalf("client dashboard leaked admin inventory %q:\n%s", secret, body)
		}
	}

	req = httptest.NewRequest(http.MethodGet, "https://panel.test/customers", nil)
	addAuthenticatedCookie(req, cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("GET /customers for client status = %d, want 403", rec.Code)
	}
}

func TestNonAdminDashboardHidesAdminNavigationWhenConfigured(t *testing.T) {
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{
		SiteCreator:     &fakeSiteCreator{},
		DashboardReader: &fakeDashboardReader{},
	})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")

	req := httptest.NewRequest(http.MethodGet, "https://panel.test/dashboard", nil)
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /dashboard status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, blocked := range []string{`href="/customers"`, `href="/tools-settings"`, `id="create-site-modal"`} {
		if strings.Contains(body, blocked) {
			t.Fatalf("client dashboard exposed admin navigation %q:\n%s", blocked, body)
		}
	}
}

func TestClientUsesSameURLAndSeesClientDashboard(t *testing.T) {
	handler, _ := newTestHandler(t, auth.RoleClient)
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")

	req := httptest.NewRequest(http.MethodGet, "https://panel.test/dashboard", nil)
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /dashboard status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"Customer", "Websites", "Account &amp; usage"} {
		if !strings.Contains(body, want) {
			t.Fatalf("client dashboard body missing %q:\n%s", want, body)
		}
	}
}

func TestResellerUsesSameURLAndSeesResellerDashboard(t *testing.T) {
	handler, _ := newTestHandler(t, auth.RoleReseller)
	cookie := login(t, handler, "reseller@nakpanel.test", "NakpanelReseller!2026")

	req := httptest.NewRequest(http.MethodGet, "https://panel.test/dashboard", nil)
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /dashboard status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"Reseller", "Customers", "My resources"} {
		if !strings.Contains(body, want) {
			t.Fatalf("reseller dashboard body missing %q:\n%s", want, body)
		}
	}
	for _, blocked := range []string{`href="/tools-settings"`, `action="/databases"`, `action="/certificates"`} {
		if strings.Contains(body, blocked) {
			t.Fatalf("reseller dashboard exposed admin action %s:\n%s", blocked, body)
		}
	}
}

func TestLoginFailureDoesNotSetSessionCookie(t *testing.T) {
	handler, _ := newTestHandler(t, auth.RoleAdmin)
	form := url.Values{
		"email":    {"admin@nakpanel.test"},
		"password": {"wrong"},
	}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("POST /login status = %d, want 401", rec.Code)
	}
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == SessionCookieName {
			t.Fatal("login failure set a session cookie")
		}
	}
}

func TestUnauthenticatedDashboardRedirectsToLogin(t *testing.T) {
	handler, _ := newTestHandler(t, auth.RoleAdmin)
	req := httptest.NewRequest(http.MethodGet, "https://panel.test/dashboard", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("GET /dashboard status = %d, want 303", rec.Code)
	}
	if location := rec.Header().Get("Location"); location != "/login" {
		t.Fatalf("Location = %q, want /login", location)
	}
}

func TestLegacyQueryRedirectsToDashboard(t *testing.T) {
	handler, _ := newTestHandler(t, auth.RoleAdmin)
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
	req := httptest.NewRequest(http.MethodGet, "https://panel.test/?legacy=1", nil)
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/dashboard" {
		t.Fatalf("GET /?legacy=1 status=%d location=%q, want 303 -> /dashboard", rec.Code, rec.Header().Get("Location"))
	}
}

func TestLogoutDeletesSessionAndClearsCookie(t *testing.T) {
	handler, sessions := newTestHandler(t, auth.RoleAdmin)
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	req := httptest.NewRequest(http.MethodPost, "https://panel.test/logout", nil)
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /logout status = %d, want 303", rec.Code)
	}
	if !sessions.deleted {
		t.Fatal("logout did not delete the server-side session")
	}

	var cleared bool
	for _, responseCookie := range rec.Result().Cookies() {
		if responseCookie.Name == SessionCookieName && responseCookie.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Fatal("logout did not clear the session cookie")
	}

	req = httptest.NewRequest(http.MethodGet, "https://panel.test/dashboard", nil)
	addAuthenticatedCookie(req, cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("GET /dashboard after logout status = %d, want 303", rec.Code)
	}
}

func TestHealthzReturnsOK(t *testing.T) {
	handler, _ := newTestHandler(t, auth.RoleAdmin)
	req := httptest.NewRequest(http.MethodGet, "https://panel.test/healthz", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /healthz status = %d, want 200", rec.Code)
	}
	lines := strings.Split(strings.TrimSpace(rec.Body.String()), "\n")
	// Line 1 must stay exactly "ok" (external probes grep it line-based); the
	// second line carries the product version.
	if lines[0] != "ok" {
		t.Fatalf("GET /healthz first line = %q, want ok", lines[0])
	}
	if len(lines) < 2 || !strings.HasPrefix(lines[1], "version=") {
		t.Fatalf("GET /healthz body = %q, want a version= line", rec.Body.String())
	}
}

func TestAdminCanCreateSite(t *testing.T) {
	creator := &fakeSiteCreator{}
	handler, _ := newTestHandlerWithSiteCreator(t, auth.RoleAdmin, creator)
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	form := url.Values{
		"owner_user_id": {"2"},
		"username":      {"npdemo"},
		"domain":        {"example.test"},
		"php_version":   {"8.3"},
	}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/sites", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /sites status = %d, want 303", rec.Code)
	}
	if location := rec.Header().Get("Location"); location != "/sites/7/setup" {
		t.Fatalf("Location = %q, want /sites/7/setup", location)
	}
	if creator.owner.Role != auth.RoleAdmin || creator.owner.Email != "admin@nakpanel.test" {
		t.Fatalf("owner = %#v, want admin session user", creator.owner)
	}
	if creator.resourceOwnerID != 2 {
		t.Fatalf("resource owner id = %d, want selected customer 2", creator.resourceOwnerID)
	}
	want := types.CreateSiteReq{Username: "npdemo", Domain: "example.test", PHPVersion: "8.3"}
	if len(creator.requests) != 1 ||
		creator.requests[0].Username != want.Username ||
		creator.requests[0].Domain != want.Domain ||
		creator.requests[0].PHPVersion != want.PHPVersion {
		t.Fatalf("site requests = %#v, want %#v", creator.requests, []types.CreateSiteReq{want})
	}
}

func TestAddSubdomainUsesParentAndLabelOnly(t *testing.T) {
	creator := &fakeSiteCreator{}
	handler, _ := newTestHandlerWithSiteCreator(t, auth.RoleAdmin, creator)
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
	form := url.Values{"label": {"blog"}, "php_version": {"8.4"}, "domain": {"evil.test"}, "subscription_id": {"999"}}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/sites/9/subdomains", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	req.Header.Set("X-Nakpanel-CSRF", csrfToken(req))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || creator.parentSiteID != 9 || creator.label != "blog" || len(creator.requests) != 1 || creator.requests[0].PHPVersion != "" {
		t.Fatalf("subdomain status=%d parent=%d label=%q requests=%#v body=%q", rec.Code, creator.parentSiteID, creator.label, creator.requests, rec.Body.String())
	}
	if got := rec.Header().Get("Location"); got != "/sites/7/setup" {
		t.Fatalf("redirect = %q", got)
	}
}

func TestAddSubdomainAcceptsBrowserMultipartForm(t *testing.T) {
	creator := &fakeSiteCreator{}
	handler, _ := newTestHandlerWithSiteCreator(t, auth.RoleAdmin, creator)
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if err := form.WriteField("label", "kpfi"); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/sites/9/subdomains", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("X-Nakpanel-SPA", "true")
	addAuthenticatedCookie(req, cookie)
	req.Header.Set("X-Nakpanel-CSRF", csrfToken(req))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted || creator.parentSiteID != 9 || creator.label != "kpfi" {
		t.Fatalf("multipart subdomain status=%d parent=%d label=%q body=%q", rec.Code, creator.parentSiteID, creator.label, rec.Body.String())
	}
}
func TestAddSubdomainHidesForeignParent(t *testing.T) {
	creator := &fakeSiteCreator{err: provision.ErrForbidden}
	handler, _ := newTestHandlerWithSiteCreator(t, auth.RoleClient, creator)
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")
	form := url.Values{"label": {"blog"}}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/sites/9/subdomains", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	req.Header.Set("X-Nakpanel-CSRF", csrfToken(req))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("foreign parent status=%d, want 404", rec.Code)
	}
}

func TestAdminCanCreateSiteWithSPAJSON(t *testing.T) {
	creator := &fakeSiteCreator{}
	handler, _ := newTestHandlerWithSiteCreator(t, auth.RoleAdmin, creator)
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	form := url.Values{
		"subscription_id": {"39"},
		"owner_user_id":   {"2"},
		"username":        {"npdemo"},
		"domain":          {"example.test"},
		"php_version":     {"8.3"},
	}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/sites", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Nakpanel-SPA", "true")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST /sites SPA status = %d, want 202; body:\n%s", rec.Code, rec.Body.String())
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "application/json") {
		t.Fatalf("Content-Type = %q, want application/json", contentType)
	}
	var body struct {
		OK       bool   `json:"ok"`
		SiteID   int64  `json:"site_id"`
		Redirect string `json:"redirect"`
		Notice   string `json:"notice"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !body.OK || body.SiteID != 7 || body.Redirect != "/sites/7?tab=overview" || body.Notice == "" {
		t.Fatalf("SPA response = %#v, want ok site id redirect and notice", body)
	}
}

func TestOverQuotaCreateWithSPAJSONReturnsError(t *testing.T) {
	creator := &fakeSiteCreator{err: controlquota.ErrExceeded}
	handler, _ := newTestHandlerWithSiteCreator(t, auth.RoleAdmin, creator)
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	req := httptest.NewRequest(http.MethodPost, "https://panel.test/sites", strings.NewReader("subscription_id=39&username=npdemo&domain=example.test&php_version=8.3"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Nakpanel-SPA", "true")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("POST /sites SPA status = %d, want 400", rec.Code)
	}
	var body struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.OK || !strings.Contains(body.Error, "reached its limit") {
		t.Fatalf("SPA error response = %#v, want quota exceeded error", body)
	}
}

func TestClientCannotCreateSite(t *testing.T) {
	creator := &fakeSiteCreator{}
	handler, _ := newTestHandlerWithSiteCreator(t, auth.RoleClient, creator)
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")

	req := httptest.NewRequest(http.MethodPost, "https://panel.test/sites", strings.NewReader("username=npdemo&domain=example.test&php_version=8.3"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("POST /sites status = %d, want 403", rec.Code)
	}
	if len(creator.requests) != 0 {
		t.Fatalf("client create invoked site creator: %#v", creator.requests)
	}
}

func TestUnauthenticatedCreateSiteRedirectsToLogin(t *testing.T) {
	creator := &fakeSiteCreator{}
	handler, _ := newTestHandlerWithSiteCreator(t, auth.RoleAdmin, creator)

	req := httptest.NewRequest(http.MethodPost, "https://panel.test/sites", strings.NewReader("username=npdemo&domain=example.test&php_version=8.3"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /sites status = %d, want 303", rec.Code)
	}
	if location := rec.Header().Get("Location"); location != "/login" {
		t.Fatalf("Location = %q, want /login", location)
	}
	if len(creator.requests) != 0 {
		t.Fatalf("unauthenticated create invoked site creator: %#v", creator.requests)
	}
}

func TestAdminCanCreateDatabase(t *testing.T) {
	creator := &fakeDatabaseCreator{}
	handler, _ := newTestHandlerWithCreators(t, auth.RoleAdmin, nil, creator, nil)
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	form := url.Values{
		"owner_user_id": {"2"},
		"engine":        {"mariadb"},
		"db_name":       {"np_demo"},
		"db_user":       {"np_demo_user"},
	}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/databases", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /databases status = %d, want 303", rec.Code)
	}
	if location := rec.Header().Get("Location"); location != "/databases?notice=database-queued" {
		t.Fatalf("Location = %q, want /databases?notice=database-queued", location)
	}
	if creator.owner.Role != auth.RoleAdmin || creator.owner.Email != "admin@nakpanel.test" {
		t.Fatalf("owner = %#v, want admin session user", creator.owner)
	}
	if creator.resourceOwnerID != 2 {
		t.Fatalf("resource owner id = %d, want selected customer 2", creator.resourceOwnerID)
	}
	want := types.CreateDatabaseReq{Engine: types.EngineMariaDB, DBName: "np_demo", DBUser: "np_demo_user"}
	if len(creator.requests) != 1 || creator.requests[0] != want {
		t.Fatalf("database requests = %#v, want %#v", creator.requests, []types.CreateDatabaseReq{want})
	}
}

func TestCreateDatabaseDefaultsToMariaDB(t *testing.T) {
	creator := &fakeDatabaseCreator{}
	handler, _ := newTestHandlerWithCreators(t, auth.RoleAdmin, nil, creator, nil)
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	req := httptest.NewRequest(http.MethodPost, "https://panel.test/databases", strings.NewReader("db_name=np_demo&db_user=np_demo_user"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /databases status = %d, want 303", rec.Code)
	}
	want := types.CreateDatabaseReq{Engine: types.EngineMariaDB, DBName: "np_demo", DBUser: "np_demo_user"}
	if len(creator.requests) != 1 || creator.requests[0] != want {
		t.Fatalf("database requests = %#v, want %#v", creator.requests, []types.CreateDatabaseReq{want})
	}
}

func TestDatabaseQuotaFailureIsActionableWithoutLeakingDetails(t *testing.T) {
	for _, enhanced := range []bool{false, true} {
		t.Run(fmt.Sprintf("enhanced=%t", enhanced), func(t *testing.T) {
			creator := &fakeDatabaseCreator{err: fmt.Errorf("database password=private-db-secret: %w", controlquota.ErrExceeded)}
			handler, _ := newTestHandlerWithCreators(t, auth.RoleAdmin, nil, creator, nil)
			cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
			req := httptest.NewRequest(http.MethodPost, "https://panel.test/databases", strings.NewReader("subscription_id=39&db_name=np_demo&db_user=np_demo_user"))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if enhanced {
				req.Header.Set("X-Nakpanel-SPA", "true")
			}
			addAuthenticatedCookie(req, cookie)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			message := ""
			if enhanced {
				if rec.Code != http.StatusBadRequest {
					t.Fatalf("status = %d, want 400", rec.Code)
				}
				var body struct {
					Error string `json:"error"`
				}
				if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				message = body.Error
			} else {
				if rec.Code != http.StatusSeeOther {
					t.Fatalf("status = %d, want 303", rec.Code)
				}
				message = formErrorFromRecorder(rec)
			}
			if !strings.Contains(message, "reached its limit") || strings.Contains(message, "private-db-secret") {
				t.Fatalf("quota error = %q, want safe actionable quota message", message)
			}
		})
	}
}

func TestClientCannotCreateDatabase(t *testing.T) {
	creator := &fakeDatabaseCreator{}
	handler, _ := newTestHandlerWithCreators(t, auth.RoleClient, nil, creator, nil)
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")

	req := httptest.NewRequest(http.MethodPost, "https://panel.test/databases", strings.NewReader("engine=mariadb&db_name=np_demo&db_user=np_demo_user"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("POST /databases status = %d, want 403", rec.Code)
	}
	if len(creator.requests) != 0 {
		t.Fatalf("client create invoked database creator: %#v", creator.requests)
	}
}

func TestAdminCanIssueCertificate(t *testing.T) {
	issuer := &fakeCertificateIssuer{}
	handler, _ := newTestHandlerWithCreators(t, auth.RoleAdmin, nil, nil, issuer)
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	form := url.Values{
		"domain": {"example.test"},
		"issuer": {"local-self-signed"},
	}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/certificates", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("POST /certificates status = %d, want 303", rec.Code)
	}
	if location := rec.Header().Get("Location"); location != "/certificates?notice=certificate-queued" {
		t.Fatalf("Location = %q, want /certificates?notice=certificate-queued", location)
	}
	if issuer.owner.Role != auth.RoleAdmin || issuer.owner.Email != "admin@nakpanel.test" {
		t.Fatalf("owner = %#v, want admin session user", issuer.owner)
	}
	if issuer.domain != "example.test" || issuer.issuer != types.CertIssuerLocalSelfSigned {
		t.Fatalf("certificate request domain=%q issuer=%q, want example.test local-self-signed", issuer.domain, issuer.issuer)
	}
}

func TestClientCannotIssueCertificate(t *testing.T) {
	issuer := &fakeCertificateIssuer{}
	handler, _ := newTestHandlerWithCreators(t, auth.RoleClient, nil, nil, issuer)
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")

	req := httptest.NewRequest(http.MethodPost, "https://panel.test/certificates", strings.NewReader("domain=example.test&issuer=local-self-signed"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("POST /certificates status = %d, want 403", rec.Code)
	}
	if issuer.domain != "" {
		t.Fatalf("client issue invoked certificate issuer: %#v", issuer)
	}
}

func TestAuthenticatedUserCanQueueCustomCertificateWithoutEchoingKey(t *testing.T) {
	installer := &fakeCustomCertificateInstaller{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{CustomCertificateInstaller: installer})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")
	req := customCertificateRequest(t, "https://panel.test/sites/7/certificates/custom", cookie, []byte("leaf-pem"), []byte("private-key-secret"), []byte("chain-pem"))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if installer.siteID != 7 || installer.owner.Role != auth.RoleClient || string(installer.bundle.PrivateKeyPEM) != "private-key-secret" {
		t.Fatalf("installer call = site %d owner %#v bundle %#v", installer.siteID, installer.owner, installer.bundle)
	}
	if strings.Contains(rec.Body.String(), "private-key-secret") || strings.Contains(rec.Header().Get("Location"), "private-key-secret") {
		t.Fatal("private key was exposed in HTTP response")
	}
}

func TestCrossTenantCustomCertificateReturnsNotFound(t *testing.T) {
	installer := &fakeCustomCertificateInstaller{err: provision.ErrForbidden}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{CustomCertificateInstaller: installer})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")
	req := customCertificateRequest(t, "https://panel.test/sites/99/certificates/custom", cookie, []byte("leaf"), []byte("key"), nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status=%d, want 404; body=%s", rec.Code, rec.Body.String())
	}
}

func customCertificateRequest(t *testing.T, target string, cookie *http.Cookie, certificate, key, chain []byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for name, data := range map[string][]byte{"certificate": certificate, "private_key": key, "chain": chain} {
		if len(data) == 0 {
			continue
		}
		part, err := writer.CreateFormFile(name, name+".pem")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = part.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, target, &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	addAuthenticatedCookie(req, cookie)
	req.Header.Set("X-Nakpanel-CSRF", csrfToken(req))
	return req
}

func newTestHandler(t *testing.T, role auth.Role) (http.Handler, *fakeSessionStore) {
	return newTestHandlerWithSiteCreator(t, role, nil)
}

func newTestHandlerWithSiteCreator(t *testing.T, role auth.Role, creator *fakeSiteCreator) (http.Handler, *fakeSessionStore) {
	return newTestHandlerWithCreators(t, role, creator, nil, nil)
}

func newTestHandlerWithCreators(t *testing.T, role auth.Role, siteCreator *fakeSiteCreator, databaseCreator *fakeDatabaseCreator, certificateIssuer *fakeCertificateIssuer) (http.Handler, *fakeSessionStore) {
	return newTestHandlerWithOptions(t, role, ServerOptions{SiteCreator: siteCreator, DatabaseCreator: databaseCreator, CertificateIssuer: certificateIssuer})
}

func newTestHandlerWithOptions(t *testing.T, role auth.Role, options ServerOptions) (http.Handler, *fakeSessionStore) {
	t.Helper()
	if options.SecurityDB == nil {
		options.SecurityDB = loginSecurityDB(t, loginSecurityConnector{})
	}
	password := "NakpanelAdmin!2026"
	email := "admin@nakpanel.test"
	switch role {
	case auth.RoleClient:
		password = "NakpanelClient!2026"
		email = "client@nakpanel.test"
	case auth.RoleReseller:
		password = "NakpanelReseller!2026"
		email = "reseller@nakpanel.test"
	}

	hash, err := auth.HashPassword(password, auth.TestPasswordParams)
	if err != nil {
		t.Fatalf("HashPassword returned error: %v", err)
	}

	sessionStore := &fakeSessionStore{
		user: auth.SessionUser{
			ID:    1,
			Email: email,
			Role:  role,
		},
	}
	sessionManager := auth.NewSessionManager(sessionStore, auth.SessionOptions{
		TTL:        time.Hour,
		TokenBytes: 32,
		Now:        func() time.Time { return time.Date(2026, 7, 7, 12, 0, 0, 0, time.UTC) },
	})
	server := NewServer(fakeUserStore{
		users: map[string]auth.User{
			email: {
				ID:           1,
				Email:        email,
				PasswordHash: hash,
				Role:         role,
			},
		},
	}, sessionManager, options)
	return server.Handler(), sessionStore
}

func TestRootRedirectsToRoutedDashboard(t *testing.T) {
	handler, _ := newTestHandler(t, auth.RoleAdmin)
	req := httptest.NewRequest(http.MethodGet, "https://panel.test/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/dashboard" {
		t.Fatalf("GET / = %d Location %q, want 303 /dashboard", rec.Code, rec.Header().Get("Location"))
	}
}

func TestHandlerSetsSecurityHeaders(t *testing.T) {
	handler, _ := newTestHandler(t, auth.RoleAdmin)
	req := httptest.NewRequest(http.MethodGet, "https://panel.test/healthz", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Header().Get("Content-Security-Policy") == "" || rec.Header().Get("X-Frame-Options") != "DENY" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("security headers missing: %#v", rec.Header())
	}
}

func TestHandlerRejectsOversizedPostBody(t *testing.T) {
	handler, _ := newTestHandler(t, auth.RoleAdmin)
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/login", strings.NewReader(strings.Repeat("a", maxFormBodyBytes+1)))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized POST status = %d, want 413", rec.Code)
	}
}

func TestRoutedAdminWorkspacePagesAndDetailNavigation(t *testing.T) {
	reader := &fakeDashboardReader{data: dashboard.Data{
		Sites:         []dashboard.Site{{ID: 7, Domain: "owned.test", Username: "owned", DocumentRoot: "/home/owned/domains/owned.test/public_html", PHPVersion: "8.3", Status: "active", CustomerID: 88, SubscriptionID: 20}},
		Databases:     []dashboard.Database{{ID: 8, Name: "owned_db", User: "owned_user", Engine: "mariadb", Status: "active", CustomerID: 88, SubscriptionID: 20, SiteID: 7}},
		Customers:     []types.Customer{{ID: 88, Email: "owner@test", DisplayName: "Owner", Status: "active"}},
		Subscriptions: []types.SubscriptionSummary{{ID: 20, CustomerID: 88, CustomerName: "Owner", SubscriptionName: "Owned hosting", PlanID: 10, PlanName: "Business", Status: "active", MaxSites: 5, MaxDatabases: 5, DatabasesUsed: 1, AllowBackups: true, MaxBackups: 5, BackupStorageMB: 4096}},
		Plans:         []controlquota.Plan{{ID: 10, Name: "Business", IsActive: true, DiskMB: 1024, MaxSites: 5, MaxDatabases: 5, MaxBackups: 5}},
		Resellers:     []types.Reseller{{ID: 91, Email: "provider@test", DisplayName: "Provider", Status: "active", PlanName: "Agency"}},
		ResellerPlans: []types.ResellerPlan{{ID: 92, Name: "Agency", IsActive: true, MaxCustomers: 10}},
	}}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{
		DashboardReader: reader, SiteCreator: &fakeSiteCreator{}, DatabaseCreator: &fakeDatabaseCreator{}, CertificateIssuer: &fakeCertificateIssuer{}, Phase6Manager: &fakePhase6Manager{}, QuotaManager: &fakeQuotaManager{},
	})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
	cases := map[string]string{
		"/dashboard": "Newest websites", "/sites": "Websites", "/sites/7": "data-np-domain-tools", "/sites/7?tab=hosting": "Hosting settings", "/sites/7?tab=databases": "Database allocation summary", "/databases": "owned_db", "/backups": "Create backup", "/certificates": "Issue certificate", "/activity": "data-np-operations", "/customers": "Add customer", "/customers/88": "Open support view", "/subscriptions": "Add subscription", "/subscriptions/20": "Subscription settings", "/subscriptions/new": "Choose the customer, the plan and the first website", "/service-plans": "Create plan", "/service-plans/new": "Create Plan", "/service-plans/10": "Save and synchronize", "/service-plans/addons/new": "Create Add-on", "/service-plans/resellers/new": "Create Plan", "/service-plans/resellers/92": "Update Plan", "/tools-settings": "Tools &amp; Settings", "/tools-settings/capacity": "Save capacity policy", "/resellers": "Add reseller", "/resellers/91": "All resellers", "/reseller-plans": "Add Reseller Plan",
	}
	for path, marker := range cases {
		req := httptest.NewRequest(http.MethodGet, "https://panel.test"+path, nil)
		addAuthenticatedCookie(req, cookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), marker) {
			t.Fatalf("GET %s = %d, marker %q missing\n%s", path, rec.Code, marker, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `name="nakpanel-csrf"`) || !strings.Contains(rec.Body.String(), `src="`+web.AssetURL("app.js")+`"`) {
			t.Fatalf("GET %s missing routed assets or CSRF metadata", path)
		}
		if path == "/subscriptions" {
			for _, want := range []string{"Change plan", "Change customer", "Service plans", "Usage", "data-np-list-row", "data-np-bulk-check", "data-np-bulk-actions", "data-np-one-provider", "data-plan", "data-email"} {
				if !strings.Contains(rec.Body.String(), want) {
					t.Fatalf("GET /subscriptions missing %q", want)
				}
			}
		}
		if path == "/subscriptions/20" {
			for _, want := range []string{"Websites", "owned.test", "?tab=php", "?tab=dns", "?tab=ssl", "?tab=databases", "?tab=backups"} {
				if !strings.Contains(rec.Body.String(), want) {
					t.Fatalf("GET /subscriptions/20 missing %q", want)
				}
			}
		}
		if path == "/sites/7" {
			for _, want := range []string{"Overview", "Hosting", "PHP", "DNS", "SSL/TLS", "Databases", "Backups"} {
				if !strings.Contains(rec.Body.String(), want) {
					t.Fatalf("GET /sites/7 missing domain tab %q", want)
				}
			}
		}
		if path == "/sites/7?tab=hosting" {
			for _, want := range []string{`class="np-readonly-field"`, "/home/owned/domains/owned.test/public_html"} {
				if !strings.Contains(rec.Body.String(), want) {
					t.Fatalf("GET /sites/7?tab=hosting missing %q", want)
				}
			}
		}
		if path == "/sites/7?tab=databases" {
			for _, want := range []string{"data-np-domain-databases", "owned_db", "owned_user", "Create database", `name="site_id" value="7"`} {
				if !strings.Contains(rec.Body.String(), want) {
					t.Fatalf("GET /sites/7?tab=databases missing %q", want)
				}
			}
		}
		if path == "/service-plans/new" {
			for _, want := range []string{
				"Overview", "Resources", "Services", "Customer Permissions", "Defaults", "Advanced",
				`name="allow_managed_php_deployments"`,
				`name="allow_php_workers"`,
				`name="allow_valkey"`,
				`name="valkey_memory_mb"`,
				`name="lifecycle_status"`, `value="draft" selected`, `data-np-plan-readiness`,
				`data-np-enforcement="hard_limit"`, `data-np-preview-changes`,
				`data-np-preview-impacts`, `data-np-preview-capabilities`, `data-np-preview-blockers`,
			} {
				if !strings.Contains(rec.Body.String(), want) {
					t.Fatalf("GET /service-plans/new missing %q", want)
				}
			}
			if strings.Contains(rec.Body.String(), `name="is_active"`) {
				t.Fatal("GET /service-plans/new exposed the legacy active checkbox")
			}
		}
		if path == "/service-plans/new" || path == "/service-plans/addons/new" {
			for _, want := range []string{
				`name="dns_default_ttl" min="0"`,
				`min="0" name="valkey_max_clients"`,
				`min="0" name="valkey_cpu_percent"`,
				`min="0" name="valkey_process_limit"`,
				`min="0" name="logs_retention_days"`,
			} {
				if !strings.Contains(rec.Body.String(), want) {
					t.Fatalf("GET %s contains a hidden plan control that rejects its legitimate zero value; missing %q", path, want)
				}
			}
		}
		postActions := map[string]string{
			"/backups":                 "/backups",
			"/service-plans/new":       "/plans",
			"/tools-settings/capacity": "/settings/oversell",
		}
		if action, ok := postActions[path]; ok && !renderedFormContainsCSRF(rec.Body.String(), action) {
			t.Fatalf("GET %s form action %s missing server-rendered CSRF token", path, action)
		}
	}
}

func TestTLSAutoRenewRendersAndUpdates(t *testing.T) {
	reader := &fakeDashboardReader{data: dashboard.Data{Sites: []dashboard.Site{{ID: 7, Domain: "owned.test", Status: "active", TLSStatus: "active", TLSAutoRenew: true, CustomerID: 88, SubscriptionID: 20}}, Subscriptions: []types.SubscriptionSummary{{ID: 20, CustomerID: 88, Status: "active", AllowTLS: true}}}}
	domains := &fakeDomainManager{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{DashboardReader: reader, CertificateIssuer: &fakeCertificateIssuer{}, DomainManager: domains})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
	req := httptest.NewRequest(http.MethodGet, "https://panel.test/sites/7?tab=ssl", nil)
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `action="/sites/7/tls-auto-renew"`) || !strings.Contains(rec.Body.String(), `name="tls_auto_renew" value="true" checked`) {
		t.Fatalf("TLS auto-renew form missing or unchecked: status=%d\n%s", rec.Code, rec.Body.String())
	}
	form := url.Values{"tls_auto_renew": {"false"}}
	req = httptest.NewRequest(http.MethodPost, "https://panel.test/sites/7/tls-auto-renew", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || !domains.called || domains.siteID != 7 || domains.autoRenew {
		t.Fatalf("POST auto-renew status=%d manager=%#v", rec.Code, domains)
	}
}

func TestCombinedPHPSettingsWorkspaceAndPost(t *testing.T) {
	policy := types.HostingPolicy{
		PHP: types.HostingPHPPolicy{
			AllowedVersions: []string{"8.3"}, FPMMode: "ondemand", FPMMaxChildren: 3,
			MemoryLimitMB: 128, LogErrors: true, OPcacheEnabled: true, OPcacheMemoryMB: 64,
		},
	}
	reader := &fakeDashboardReader{data: dashboard.Data{
		Sites:         []dashboard.Site{{ID: 7, Domain: "owned.test", Status: "active", DesiredStatus: "active", PHPVersion: "8.3", DesiredPHPVersion: "8.3", CustomerID: 88, SubscriptionID: 20}},
		Subscriptions: []types.SubscriptionSummary{{ID: 20, CustomerID: 88, Status: "active", AllowPHPSettings: true, PHPAllowlist: "8.3"}},
		Capabilities:  types.RuntimeCapabilities{PHPVersions: []string{"8.3"}},
		SubscriptionServices: dashboard.SubscriptionServicesData{SitePolicies: []dashboard.SitePolicy{{
			SiteID: 7, SubscriptionID: 20, InheritedPolicy: policy,
			SiteOverride: json.RawMessage(`{"php":{"memory_limit_mb":128}}`), EffectivePolicy: policy,
		}}},
	}}
	domains := &fakeDomainManager{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{DashboardReader: reader, DomainManager: domains})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	req := httptest.NewRequest(http.MethodGet, "https://panel.test/sites/7?tab=php", nil)
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	for _, marker := range []string{`action="/sites/7/php-settings"`, "Process Manager", "Resource limits", "Error handling &amp; security", "data-np-dirty-guard", "Reset PHP"} {
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), marker) {
			t.Fatalf("PHP workspace status=%d missing %q\n%s", rec.Code, marker, rec.Body.String())
		}
	}

	form := url.Values{
		"desired_status": {"active"}, "desired_php_version": {"8.3"},
		"site_fpm_mode": {"ondemand"}, "site_fpm_children": {"3"},
		"site_php_memory": {"128"}, "site_php_log_errors": {"true"},
		"site_php_opcache": {"true"}, "site_php_opcache_memory": {"64"},
	}
	req = httptest.NewRequest(http.MethodPost, "https://panel.test/sites/7/php-settings", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || domains.phpReq.SiteID != 7 || domains.phpReq.DesiredPHPVersion != "8.3" || !strings.Contains(string(domains.phpReq.PolicyPatch), `"php"`) {
		t.Fatalf("combined PHP POST status=%d req=%#v patch=%s", rec.Code, domains.phpReq, domains.phpReq.PolicyPatch)
	}
}

func TestCombinedPHPSettingsReturnsFieldAwareEnhancedError(t *testing.T) {
	domains := &fakeDomainManager{err: errors.New("site policy exceeds subscription: php_memory_limit_mb exceeds or removes the subscription ceiling")}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{DomainManager: domains})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
	form := url.Values{
		"desired_status": {"active"}, "desired_php_version": {"8.4"},
		"site_fpm_mode": {"ondemand"}, "site_php_memory": {"256"},
	}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/sites/7/php-settings", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Nakpanel-SPA", "true")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	var payload struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
		Field string `json:"field"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode PHP settings error: %v\n%s", err, rec.Body.String())
	}
	if payload.OK || payload.Field != "site_php_memory" || payload.Error != "PHP memory cannot be higher than the limit allowed for this subscription." {
		t.Fatalf("PHP settings error payload = %#v", payload)
	}
}

func TestSitePolicyResetIgnoresUnsavedFieldsAndResetsRequestedScope(t *testing.T) {
	domains := &fakeMailDomainServices{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{DomainManager: domains})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
	form := url.Values{
		"reset_scope":       {"php"},
		"site_fpm_mode":     {"ondemand"},
		"site_fpm_children": {"999"},
	}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/sites/7/policy", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("reset status = %d, want 303; body=%s", rec.Code, rec.Body.String())
	}
	if domains.resetSiteID != 7 || domains.resetScope != "php" || domains.setSiteCalled {
		t.Fatalf("reset dispatch = site %d scope %q set-called=%t", domains.resetSiteID, domains.resetScope, domains.setSiteCalled)
	}
}

func TestClientDomainTabsHonorSubscriptionPermissions(t *testing.T) {
	reader := &fakeDashboardReader{data: dashboard.Data{
		Sites:         []dashboard.Site{{ID: 7, Domain: "owned.test", Username: "owned", PHPVersion: "8.3", DesiredPHPVersion: "8.3", Status: "active", CustomerID: 88, SubscriptionID: 20}},
		Subscriptions: []types.SubscriptionSummary{{ID: 20, CustomerID: 88, SubscriptionName: "Restricted hosting", PlanName: "Restricted", Status: "active", PHPAllowlist: "8.3"}},
	}}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{
		DashboardReader: reader, CertificateIssuer: &fakeCertificateIssuer{}, Phase6Manager: &fakePhase6Manager{},
	})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")
	cases := []struct {
		path, gate, action string
	}{
		{"/sites/7?tab=php", "PHP settings are disabled", `/sites/7/php`},
		{"/sites/7?tab=dns", "DNS management is disabled", `/sites/7/dns-records`},
		{"/sites/7?tab=ssl", "SSL/TLS management is disabled", `/certificates`},
		{"/sites/7?tab=backups", "Backup and restore are disabled", `/backups`},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, "https://panel.test"+tc.path, nil)
		addAuthenticatedCookie(req, cookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), tc.gate) {
			t.Fatalf("GET %s = %d, missing gate %q\n%s", tc.path, rec.Code, tc.gate, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), `action="`+tc.action+`"`) {
			t.Fatalf("GET %s exposed disabled action %s", tc.path, tc.action)
		}
	}
}

func TestClientSubscriptionToolbarHidesProviderActions(t *testing.T) {
	reader := &fakeDashboardReader{data: dashboard.Data{Subscriptions: []types.SubscriptionSummary{{ID: 20, CustomerID: 88, CustomerName: "Owner", CustomerEmail: "owner@test", SubscriptionName: "Owned hosting", PlanName: "Business", Status: "active"}}}}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{DashboardReader: reader})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")
	req := httptest.NewRequest(http.MethodGet, "https://panel.test/subscriptions", nil)
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /subscriptions = %d", rec.Code)
	}
	for _, hidden := range []string{"Change Plan", "Change Subscriber", "Service Plans", "data-np-bulk-check", "data-np-bulk-actions"} {
		if strings.Contains(rec.Body.String(), hidden) {
			t.Fatalf("client subscription page exposed provider control %q", hidden)
		}
	}
	if !strings.Contains(rec.Body.String(), "Search subscriptions") || !strings.Contains(rec.Body.String(), "Owned hosting") {
		t.Fatal("client subscription page lost read-only workspace content")
	}
}

func renderedFormContainsCSRF(body, action string) bool {
	start := strings.Index(body, `action="`+action+`"`)
	if start < 0 {
		return false
	}
	end := strings.Index(body[start:], "</form>")
	if end < 0 {
		return false
	}
	return strings.Contains(body[start:start+end], `name="csrf_token"`)
}

func addAuthenticatedCookie(req *http.Request, cookie *http.Cookie) {
	req.AddCookie(cookie)
	if req.Method == http.MethodPost && req.URL.Path != "/login" {
		req.Header.Set("X-Nakpanel-CSRF", csrfToken(req))
	}
}

func TestClientWorkspaceHidesAdminModulesAndUnknownSite(t *testing.T) {
	reader := &fakeDashboardReader{data: dashboard.Data{Sites: []dashboard.Site{{ID: 7, Domain: "owned.test", Status: "active", CustomerID: 88}}}}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{DashboardReader: reader, SiteCreator: &fakeSiteCreator{}})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")

	req := httptest.NewRequest(http.MethodGet, "https://panel.test/dashboard", nil)
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /dashboard = %d", rec.Code)
	}
	for _, blocked := range []string{"Customers", "Service Plans", "Tools &amp; Settings"} {
		if strings.Contains(rec.Body.String(), blocked) {
			t.Fatalf("client dashboard exposed %q", blocked)
		}
	}

	req = httptest.NewRequest(http.MethodGet, "https://panel.test/sites/999", nil)
	addAuthenticatedCookie(req, cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET cross-customer site = %d, want 404", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "https://panel.test/customers", nil)
	addAuthenticatedCookie(req, cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("GET /customers as client = %d, want 403", rec.Code)
	}
}

func TestBrowserPostRequiresSessionBoundCSRFToken(t *testing.T) {
	handler, sessions := newTestHandler(t, auth.RoleAdmin)
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	req := httptest.NewRequest(http.MethodPost, "https://panel.test/logout", nil)
	req.Header.Set("Origin", "https://panel.test")
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || sessions.deleted {
		t.Fatalf("POST without CSRF = %d deleted=%v, want 403 false", rec.Code, sessions.deleted)
	}

	req = httptest.NewRequest(http.MethodPost, "https://panel.test/logout", nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || sessions.deleted {
		t.Fatalf("headerless POST without CSRF = %d deleted=%v, want 403 false", rec.Code, sessions.deleted)
	}

	tokenRequest := httptest.NewRequest(http.MethodGet, "https://panel.test/dashboard", nil)
	addAuthenticatedCookie(tokenRequest, cookie)
	form := url.Values{"csrf_token": {csrfToken(tokenRequest)}}
	req = httptest.NewRequest(http.MethodPost, "https://panel.test/logout", strings.NewReader(form.Encode()))
	req.Header.Set("Origin", "https://panel.test")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || !sessions.deleted {
		t.Fatalf("POST with CSRF = %d deleted=%v, want 303 true", rec.Code, sessions.deleted)
	}
}

func TestProviderBulkLifecycleRoutesUseSelectedObjects(t *testing.T) {
	quotaManager := &fakeQuotaManager{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleReseller, ServerOptions{QuotaManager: quotaManager})
	cookie := login(t, handler, "reseller@nakpanel.test", "NakpanelReseller!2026")
	tokenRequest := httptest.NewRequest(http.MethodGet, "https://panel.test/customers", nil)
	addAuthenticatedCookie(tokenRequest, cookie)

	form := url.Values{
		"csrf_token":  {csrfToken(tokenRequest)},
		"customer_id": {"77", "78"},
		"status":      {"suspended"},
	}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/customers/bulk-status", strings.NewReader(form.Encode()))
	req.Header.Set("Origin", "https://panel.test")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || !quotaManager.customerStatusCalled || !slices.Equal(quotaManager.bulkCustomerIDs, []int64{77, 78}) || quotaManager.customerStatus != "suspended" {
		t.Fatalf("bulk customers = %d manager=%#v", rec.Code, quotaManager)
	}

	form = url.Values{
		"csrf_token":      {csrfToken(tokenRequest)},
		"subscription_id": {"31"},
		"status":          {"active"},
	}
	req = httptest.NewRequest(http.MethodPost, "https://panel.test/subscriptions/bulk-status", strings.NewReader(form.Encode()))
	req.Header.Set("Origin", "https://panel.test")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || !slices.Equal(quotaManager.bulkSubscriptionIDs, []int64{31}) || quotaManager.customerStatus != "active" {
		t.Fatalf("bulk subscriptions = %d manager=%#v", rec.Code, quotaManager)
	}

	form = url.Values{"csrf_token": {csrfToken(tokenRequest)}, "plan_id": {"41", "42"}, "is_active": {"false"}}
	req = httptest.NewRequest(http.MethodPost, "https://panel.test/plans/bulk-status", strings.NewReader(form.Encode()))
	req.Header.Set("Origin", "https://panel.test")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || !slices.Equal(quotaManager.bulkPlanIDs, []int64{41, 42}) || quotaManager.active {
		t.Fatalf("bulk plans = %d manager=%#v", rec.Code, quotaManager)
	}

	form = url.Values{"csrf_token": {csrfToken(tokenRequest)}, "addon_id": {"51"}, "is_active": {"true"}}
	req = httptest.NewRequest(http.MethodPost, "https://panel.test/addons/bulk-status", strings.NewReader(form.Encode()))
	req.Header.Set("Origin", "https://panel.test")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || !slices.Equal(quotaManager.bulkAddonIDs, []int64{51}) {
		t.Fatalf("bulk add-ons = %d manager=%#v", rec.Code, quotaManager)
	}

	form = url.Values{"csrf_token": {csrfToken(tokenRequest)}, "reseller_plan_id": {"61"}, "is_active": {"true"}}
	req = httptest.NewRequest(http.MethodPost, "https://panel.test/reseller-plans/bulk-status", strings.NewReader(form.Encode()))
	req.Header.Set("Origin", "https://panel.test")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || len(quotaManager.bulkResellerPlanIDs) != 0 {
		t.Fatalf("reseller bulk reseller plans = %d manager=%#v", rec.Code, quotaManager)
	}
}

func TestResellerCanProvisionOnlyWithSelectedSubscription(t *testing.T) {
	creator := &fakeSiteCreator{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleReseller, ServerOptions{SiteCreator: creator})
	cookie := login(t, handler, "reseller@nakpanel.test", "NakpanelReseller!2026")

	form := url.Values{"subscription_id": {"21"}, "username": {"reseller-site"}, "domain": {"reseller.test"}, "php_version": {"8.3"}}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/sites", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || len(creator.requests) != 1 || creator.requests[0].SubscriptionID != 21 {
		t.Fatalf("reseller site create = %d creator=%#v", rec.Code, creator)
	}

	creator.requests = nil
	form.Del("subscription_id")
	req = httptest.NewRequest(http.MethodPost, "https://panel.test/sites", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || len(creator.requests) != 0 {
		t.Fatalf("reseller site create without subscription = %d requests=%d", rec.Code, len(creator.requests))
	}
}

func TestScopedSearchReturnsJSON(t *testing.T) {
	workspace := &fakeWorkspaceService{results: []types.SearchResult{{Kind: "site", ID: 7, Label: "owned.test", URL: "/sites/7"}}}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{Workspace: workspace})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")
	req := httptest.NewRequest(http.MethodGet, "https://panel.test/search?q=owned", nil)
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"url":"/sites/7"`) {
		t.Fatalf("GET /search = %d %s", rec.Code, rec.Body.String())
	}
	if workspace.actor.Role != auth.RoleClient || workspace.query != "owned" {
		t.Fatalf("search scope actor=%#v query=%q", workspace.actor, workspace.query)
	}
}

func TestOnboardingRetainsSubscriptionWhenInitialSiteFails(t *testing.T) {
	quotas := &fakeQuotaManager{}
	sites := &fakeSiteCreator{err: errors.New("agent unavailable")}
	workspace := &fakeWorkspaceService{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{QuotaManager: quotas, SiteCreator: sites, Workspace: workspace})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
	form := url.Values{"customer_mode": {"existing"}, "customer_id": {"88"}, "plan_id": {"10"}, "subscription_name": {"Owned hosting"}, "create_site": {"true"}, "domain": {"owned.test"}, "username": {"owned"}, "php_version": {"8.3"}}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/subscriptions/onboard", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/subscriptions/77?notice=subscription-site-warning" {
		t.Fatalf("onboard = %d Location %q; body=%s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	if !quotas.subCalled || len(sites.requests) != 1 {
		t.Fatalf("subscription called=%v site calls=%d", quotas.subCalled, len(sites.requests))
	}
	if len(workspace.audits) != 1 || workspace.audits[0].Action != "subscription.created" {
		t.Fatalf("audits = %#v", workspace.audits)
	}
}

func TestOnboardingSPACreatesSubscriptionAndSite(t *testing.T) {
	quotas := &fakeQuotaManager{}
	sites := &fakeSiteCreator{}
	workspace := &fakeWorkspaceService{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{QuotaManager: quotas, SiteCreator: sites, Workspace: workspace})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	form := url.Values{
		"customer_mode":   {"existing"},
		"customer_id":     {"88"},
		"plan_id":         {"10"},
		"create_site":     {"true"},
		"domain":          {"https://Example.TEST/path?a=1#frag"},
		"secure_with_ssl": {"true"},
		"php_version":     {"8.4"},
	}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/subscriptions/onboard", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Nakpanel-SPA", "true")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /subscriptions/onboard = %d; body=%s", rec.Code, rec.Body.String())
	}
	if quotas.subscriptionReq.SubscriptionName != "example.test" {
		t.Fatalf("subscription_name = %q, want %q", quotas.subscriptionReq.SubscriptionName, "example.test")
	}
	if len(sites.requests) != 1 {
		t.Fatalf("site calls = %d, want 1", len(sites.requests))
	}
	if sites.requests[0].Domain != "example.test" || sites.requests[0].Username != "" || !sites.requests[0].SecureWithSSL || sites.requests[0].PHPVersion != "8.4" || sites.requests[0].SubscriptionID != 77 {
		t.Fatalf("site req = %+v", sites.requests[0])
	}
	var payload struct {
		OK              bool   `json:"ok"`
		SubscriptionID  int64  `json:"subscription_id"`
		SiteID          int64  `json:"site_id"`
		Redirect        string `json:"redirect"`
		SubscriptionURL string `json:"subscription_url"`
		Notice          string `json:"notice"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal response: %v (%s)", err, rec.Body.String())
	}
	if !payload.OK || payload.SubscriptionID != 77 || payload.SiteID != 7 || payload.Redirect != "/sites/7/setup" || payload.SubscriptionURL != "/subscriptions/77" || payload.Notice == "" {
		t.Fatalf("unexpected SPA payload: %+v", payload)
	}
}

func TestOnboardingSPAPartialFailureWhenInitialSiteFails(t *testing.T) {
	quotas := &fakeQuotaManager{}
	sites := &fakeSiteCreator{err: errors.New("agent unavailable")}
	workspace := &fakeWorkspaceService{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{QuotaManager: quotas, SiteCreator: sites, Workspace: workspace})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	form := url.Values{
		"customer_mode": {"existing"},
		"customer_id":   {"88"},
		"plan_id":       {"10"},
		"create_site":   {"true"},
		"domain":        {"owned.test"},
		"php_version":   {"8.3"},
	}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/subscriptions/onboard", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Nakpanel-SPA", "true")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /subscriptions/onboard = %d; body=%s", rec.Code, rec.Body.String())
	}
	var payload struct {
		OK             bool   `json:"ok"`
		Partial        bool   `json:"partial"`
		SubscriptionID int64  `json:"subscription_id"`
		Redirect       string `json:"redirect"`
		Warning        string `json:"warning"`
		Notice         string `json:"notice"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal response: %v (%s)", err, rec.Body.String())
	}
	if !payload.OK || !payload.Partial || payload.SubscriptionID != 77 || payload.Redirect != "/subscriptions/77?notice=subscription-site-warning" || payload.Warning == "" || !strings.Contains(payload.Notice, payload.Warning) {
		t.Fatalf("unexpected partial payload: %+v", payload)
	}
}

func TestOnboardingSPAWithoutSiteAndValidationErrors(t *testing.T) {
	quotas := &fakeQuotaManager{}
	sites := &fakeSiteCreator{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{QuotaManager: quotas, SiteCreator: sites})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	// Subscription only (no initial website).
	form := url.Values{
		"customer_mode":     {"existing"},
		"customer_id":       {"88"},
		"plan_id":           {"10"},
		"subscription_name": {"Mail hosting"},
	}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/subscriptions/onboard", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Nakpanel-SPA", "true")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("subscription-only onboard = %d; body=%s", rec.Code, rec.Body.String())
	}
	var okPayload struct {
		OK             bool   `json:"ok"`
		SubscriptionID int64  `json:"subscription_id"`
		Redirect       string `json:"redirect"`
		Notice         string `json:"notice"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &okPayload); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if !okPayload.OK || okPayload.SubscriptionID != 77 || okPayload.Redirect != "/subscriptions/77?notice=subscription-saved" || len(sites.requests) != 0 {
		t.Fatalf("unexpected subscription-only payload=%+v siteCalls=%d", okPayload, len(sites.requests))
	}

	validationCases := []struct {
		name string
		form url.Values
		want string
	}{
		{
			name: "create_site_empty_domain",
			form: url.Values{"customer_mode": {"existing"}, "customer_id": {"88"}, "plan_id": {"10"}, "subscription_name": {"Owned"}, "create_site": {"true"}, "domain": {""}},
			want: "Enter a domain name, such as example.com.",
		},
		{
			name: "new_customer_login_without_password",
			form: url.Values{"customer_mode": {"new"}, "customer_email": {"new@test"}, "enable_login": {"true"}, "password": {""}, "plan_id": {"10"}, "subscription_name": {"Owned"}},
			want: "Enter a password so this customer can sign in.",
		},
		{
			name: "new_customer_without_email",
			form: url.Values{"customer_mode": {"new"}, "plan_id": {"10"}, "subscription_name": {"Owned"}},
			want: "Enter the customer's email address.",
		},
		{
			name: "no_site_empty_subscription_name",
			form: url.Values{"customer_mode": {"existing"}, "customer_id": {"88"}, "plan_id": {"10"}},
			want: "Subscription name is required",
		},
		{
			name: "invalid_customer_mode",
			form: url.Values{"customer_mode": {"unknown"}, "customer_id": {"88"}, "plan_id": {"10"}, "subscription_name": {"Owned"}},
			want: "Invalid customer selection",
		},
		{
			name: "new_customer_invalid_email",
			form: url.Values{"customer_mode": {"new"}, "customer_email": {"input@@invalid.test"}, "plan_id": {"10"}, "subscription_name": {"Owned"}},
			want: "Enter a complete email address, such as name@example.com.",
		},
		{
			name: "new_customer_control_char_company",
			form: url.Values{"customer_mode": {"new"}, "customer_email": {"new@test"}, "company": {"Acme\nCorp"}, "plan_id": {"10"}, "subscription_name": {"Owned"}},
			want: "Customer details contain invalid characters",
		},
		{
			name: "invalid_domain_rejected_before_subscription",
			form: url.Values{"customer_mode": {"existing"}, "customer_id": {"88"}, "plan_id": {"10"}, "subscription_name": {"Owned"}, "create_site": {"true"}, "domain": {"https://user@host:8080/path"}},
			want: "Enter the full domain name, such as example.com.",
		},
		{
			name: "subscription_name_control_char",
			form: url.Values{"customer_mode": {"existing"}, "customer_id": {"88"}, "plan_id": {"10"}, "subscription_name": {"Owned\r\nSub"}},
			want: "Subscription name contains invalid characters",
		},
		{
			name: "subscription_name_too_long",
			form: url.Values{"customer_mode": {"existing"}, "customer_id": {"88"}, "plan_id": {"10"}, "subscription_name": {strings.Repeat("a", 121)}},
			want: "Subscription name must be 120 characters or fewer",
		},
	}
	for _, tc := range validationCases {
		t.Run(tc.name, func(t *testing.T) {
			quotas.subCalled = false
			req := httptest.NewRequest(http.MethodPost, "https://panel.test/subscriptions/onboard", strings.NewReader(tc.form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("X-Nakpanel-SPA", "true")
			addAuthenticatedCookie(req, cookie)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("%s = %d; body=%s", tc.name, rec.Code, rec.Body.String())
			}
			var errPayload struct {
				OK    bool   `json:"ok"`
				Error string `json:"error"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &errPayload); err != nil {
				t.Fatalf("unmarshal error: %v", err)
			}
			if errPayload.OK || errPayload.Error != tc.want || quotas.subCalled {
				t.Fatalf("%s payload=%+v subCalled=%v", tc.name, errPayload, quotas.subCalled)
			}
		})
	}
}

func TestOnboardingOversizedBodyReturns413(t *testing.T) {
	quotas := &fakeQuotaManager{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{QuotaManager: quotas, SiteCreator: &fakeSiteCreator{}})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	large := "customer_mode=existing&customer_id=88&plan_id=10&subscription_name=" + strings.Repeat("a", maxFormBodyBytes+64)
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/subscriptions/onboard", strings.NewReader(large))
	req.ContentLength = -1 // exercise *http.MaxBytesError in ParseForm rather than ContentLength precheck
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Nakpanel-SPA", "true")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("POST /subscriptions/onboard oversized = %d, want 413; body=%s", rec.Code, rec.Body.String())
	}
	if quotas.subCalled {
		t.Fatal("CreateSubscription should not be called for oversized request")
	}
}

func TestOnboardingSurfacesOversellWarning(t *testing.T) {
	const oversellWarning = "Warning: committed disk 5000 MB exceeds capacity 2000 MB."
	quotas := &fakeQuotaManager{subscriptionWarning: oversellWarning}
	sites := &fakeSiteCreator{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{QuotaManager: quotas, SiteCreator: sites})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	t.Run("spa_with_site", func(t *testing.T) {
		form := url.Values{"customer_mode": {"existing"}, "customer_id": {"88"}, "plan_id": {"10"}, "create_site": {"true"}, "domain": {"warn-site.test"}}
		req := httptest.NewRequest(http.MethodPost, "https://panel.test/subscriptions/onboard", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-Nakpanel-SPA", "true")
		addAuthenticatedCookie(req, cookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
		}
		var payload struct {
			OK      bool   `json:"ok"`
			Warning string `json:"warning"`
			Notice  string `json:"notice"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if !payload.OK || payload.Warning != oversellWarning || !strings.Contains(payload.Notice, oversellWarning) {
			t.Fatalf("unexpected payload: %+v", payload)
		}
	})

	t.Run("spa_without_site", func(t *testing.T) {
		form := url.Values{"customer_mode": {"existing"}, "customer_id": {"88"}, "plan_id": {"10"}, "subscription_name": {"Warn sub"}}
		req := httptest.NewRequest(http.MethodPost, "https://panel.test/subscriptions/onboard", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-Nakpanel-SPA", "true")
		addAuthenticatedCookie(req, cookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
		}
		var payload struct {
			OK       bool   `json:"ok"`
			Redirect string `json:"redirect"`
			Warning  string `json:"warning"`
			Notice   string `json:"notice"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if !payload.OK || payload.Warning != oversellWarning || !strings.Contains(payload.Notice, oversellWarning) || payload.Redirect != "/subscriptions/77?notice=subscription-warning" {
			t.Fatalf("unexpected payload: %+v", payload)
		}
	})

	t.Run("redirect_uses_subscription_warning_notice", func(t *testing.T) {
		form := url.Values{"customer_mode": {"existing"}, "customer_id": {"88"}, "plan_id": {"10"}, "subscription_name": {"Warn sub"}}
		req := httptest.NewRequest(http.MethodPost, "https://panel.test/subscriptions/onboard", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		addAuthenticatedCookie(req, cookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/subscriptions/77?notice=subscription-warning" {
			t.Fatalf("redirect = %d %q", rec.Code, rec.Header().Get("Location"))
		}
	})
}

func TestOnboardingSectionsForRouteIncludeDrawerDependencies(t *testing.T) {
	if got, want := sectionsForRoute("subscription-new", "", 0, false), dashboard.LoadCustomers|dashboard.LoadPlansAndSettings|dashboard.LoadCapabilities|dashboard.LoadSubscriptions; got != want {
		t.Fatalf("subscription-new sections = %v, want %v", got, want)
	}
	required := dashboard.LoadCustomers | dashboard.LoadPlansAndSettings | dashboard.LoadCapabilities
	for _, route := range []string{"dashboard", "subscriptions", "customer-detail"} {
		if got := sectionsForRoute(route, "", 0, false); got&required != required {
			t.Fatalf("route %s missing drawer sections: got %v, want bits %v", route, got, required)
		}
	}
}

func TestSupportViewFiltersCustomerInventory(t *testing.T) {
	reader := &fakeDashboardReader{data: dashboard.Data{
		Customers:     []types.Customer{{ID: 88, DisplayName: "Owned", Email: "owned@test", Status: "active"}, {ID: 99, DisplayName: "Other", Email: "other@test", Status: "active"}},
		Sites:         []dashboard.Site{{ID: 7, Domain: "owned.test", CustomerID: 88, Status: "active"}, {ID: 9, Domain: "other.test", CustomerID: 99, Status: "active"}},
		Subscriptions: []types.SubscriptionSummary{{ID: 20, CustomerID: 88, SubscriptionName: "Owned sub", Status: "active"}, {ID: 30, CustomerID: 99, SubscriptionName: "Other sub", Status: "active"}},
	}}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{DashboardReader: reader, SiteCreator: &fakeSiteCreator{}})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
	req := httptest.NewRequest(http.MethodGet, "https://panel.test/support/customers/88/sites", nil)
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Support view") || !strings.Contains(rec.Body.String(), "owned.test") || strings.Contains(rec.Body.String(), "other.test") {
		t.Fatalf("support inventory = %d\n%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `/support/customers/88/sites/7`) {
		t.Fatalf("support site link is not scoped:\n%s", rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "https://panel.test/support/customers/88/sites/9", nil)
	addAuthenticatedCookie(req, cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-customer support detail = %d, want 404", rec.Code)
	}
}

func TestSupportRedirectPathPreservesOnlyAdminObjectScope(t *testing.T) {
	form := url.Values{"support_customer_id": {"88"}}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/sites/7/policy", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if err := req.ParseForm(); err != nil {
		t.Fatal(err)
	}
	admin := auth.SessionUser{ID: 1, Role: auth.RoleAdmin}
	if got := supportRedirectPath(req, admin, "/sites/7/web-server?notice=saved"); got != "/support/customers/88/sites/7/web-server?notice=saved" {
		t.Fatalf("supportRedirectPath() = %q", got)
	}
	if got := supportRedirectPath(req, auth.SessionUser{ID: 2, Role: auth.RoleClient}, "/sites/7"); got != "/sites/7" {
		t.Fatalf("client controlled support scope = %q", got)
	}
	if got := supportRedirectPath(req, admin, "/tools-settings"); got != "/tools-settings" {
		t.Fatalf("non-object support redirect = %q", got)
	}
}

func login(t *testing.T, handler http.Handler, email string, password string) *http.Cookie {
	t.Helper()

	form := url.Values{
		"email":    {email},
		"password": {password},
	}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		body, _ := io.ReadAll(rec.Result().Body)
		t.Fatalf("POST /login status = %d, want 303; body=%q", rec.Code, string(body))
	}
	if location := rec.Header().Get("Location"); location != "/dashboard" {
		t.Fatalf("Location = %q, want /dashboard", location)
	}
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == SessionCookieName {
			return cookie
		}
	}
	t.Fatal("login did not set session cookie")
	return nil
}

// A failed form POST must not put its message in the URL: a reflected
// parameter lets anyone craft a link that renders arbitrary text inside the
// panel's own error banner.
func TestFormErrorTravelsInAOneShotCookieNotTheURL(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/sites", nil)
	req.Header.Set("Referer", "https://panel.test/sites?tab=hosting")
	rec := httptest.NewRecorder()

	redirectFormError(rec, req, "/dashboard", "Could not create site: limit reached")

	location := rec.Header().Get("Location")
	if strings.Contains(location, "error=") || strings.Contains(location, "limit reached") {
		t.Fatalf("Location = %q, want the message kept out of the URL", location)
	}
	if location != "/sites?tab=hosting" {
		t.Fatalf("Location = %q, want the operator returned to their form", location)
	}

	var carrier *http.Cookie
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == FormErrorCookieName {
			carrier = cookie
		}
	}
	if carrier == nil {
		t.Fatal("no form-error cookie was set")
	}
	if !carrier.HttpOnly || !carrier.Secure || carrier.SameSite != http.SameSiteLaxMode {
		t.Fatalf("cookie = %+v, want HttpOnly, Secure and SameSite=Lax", carrier)
	}

	// Reading it clears it, so the failure is reported once.
	read := httptest.NewRequest(http.MethodGet, "https://panel.test/sites", nil)
	read.AddCookie(carrier)
	readRec := httptest.NewRecorder()
	message, kind := workspaceNotice(readRec, read)
	if message != "Could not create site: limit reached" {
		t.Fatalf("message = %q", message)
	}
	if kind != dashboard.NoticeError {
		t.Fatalf("kind = %q, want an error notice", kind)
	}
	cleared := false
	for _, cookie := range readRec.Result().Cookies() {
		if cookie.Name == FormErrorCookieName && cookie.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Fatal("the message must be cleared after it is shown once")
	}
}

func TestSanitizeNoticeTextBoundsAndFlattensInput(t *testing.T) {
	got := sanitizeNoticeText("line one\nline\ttwo\x00\x07")
	if got != "line one line two" {
		t.Fatalf("sanitizeNoticeText = %q", got)
	}
	if long := sanitizeNoticeText(strings.Repeat("x", 900)); len([]rune(long)) > 241 {
		t.Fatalf("sanitized length = %d, want bounded", len([]rune(long)))
	}
}

// Every notice code a handler can emit must resolve to text; an unlisted code
// renders nothing, which is how creating a website used to confirm silently.
func TestEveryEmittedNoticeCodeResolves(t *testing.T) {
	for _, code := range []string{
		"database-queued", "certificate-queued", "task-queued",
		"policy-saved", "provider-saved", "reseller-saved", "reseller-status-saved",
		"reseller-plan-saved", "addon-saved", "addons-saved", "subscription-mode-saved",
		"subscription-synced", "dns-record-restored", "dns-soa-saved",
		"dns-subdomain-mode-saved", "dns-sync-started", "dns-template-saved",
		"dns-template-started", "dns-template-reset", "dns-template-record-saved",
		"dns-template-record-deleted", "dns-zone-mode-saved", "dns-zone-reset",
	} {
		message, kind := dashboardNotice(code)
		if strings.TrimSpace(message) == "" {
			t.Errorf("notice %q renders nothing", code)
		}
		if kind == "" {
			t.Errorf("notice %q has no severity", code)
		}
	}
}

func TestFailedOutcomesDoNotRenderAsSuccess(t *testing.T) {
	for _, code := range []string{"subscription-warning", "subscription-site-warning"} {
		if _, kind := dashboardNotice(code); kind != dashboard.NoticeWarning {
			t.Errorf("notice %q kind = %q, want a warning", code, kind)
		}
	}
}
