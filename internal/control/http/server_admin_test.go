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
	"time"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/serveradmin"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestServiceBrowserFormsReachTheirHandlers(t *testing.T) {
	admin := &phase26ServerAdminFake{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{ServerAdmin: admin})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
	for _, tc := range []struct {
		path   string
		fields map[string]string
		status int
	}{
		{"/tools-settings/reauthenticate", map[string]string{"password": "NakpanelAdmin!2026"}, http.StatusOK},
		{"/tools-settings/services/action", map[string]string{"service_id": "web", "action": "reload"}, http.StatusAccepted},
	} {
		t.Run(tc.path, func(t *testing.T) {
			var body bytes.Buffer
			writer := multipart.NewWriter(&body)
			for key, value := range tc.fields {
				if err := writer.WriteField(key, value); err != nil {
					t.Fatal(err)
				}
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "https://panel.test"+tc.path, &body)
			req.Header.Set("Content-Type", writer.FormDataContentType())
			addAuthenticatedCookie(req, cookie)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("browser form status=%d, want %d: %s", rec.Code, tc.status, rec.Body.String())
			}
		})
	}
	if admin.controlCalls != 1 {
		t.Fatalf("valid service form queued %d operations", admin.controlCalls)
	}
}

type serviceProgressFake struct {
	watched []int64
	phase26ServerAdminFake
	calls int
	err   error
}

func (f *serviceProgressFake) ServiceOperations(_ context.Context, watched ...int64) ([]serveradmin.ServiceOperation, error) {
	f.calls++
	f.watched = watched
	return []serveradmin.ServiceOperation{{OperationID: "op_fixture_123456789012345", TaskID: 42, ServiceID: "web", Action: "restart", Status: serveradmin.OperationRunning}}, f.err
}

func TestServiceProgressIsAdministratorOnlyAndNeverCached(t *testing.T) {
	for _, role := range []auth.Role{auth.RoleAdmin, auth.RoleClient, auth.RoleReseller} {
		t.Run(string(role), func(t *testing.T) {
			svc := &serviceProgressFake{}
			h, _ := newTestHandlerWithOptions(t, role, ServerOptions{ServerAdmin: svc})
			password := "Nakpanel" + strings.ToUpper(string(role[:1])) + string(role[1:]) + "!2026"
			cookie := login(t, h, string(role)+"@nakpanel.test", password)
			req := httptest.NewRequest("GET", "https://panel.test/tools-settings/services/operations?task_id=42", nil)
			req.Header.Set("Accept", "application/json")
			addAuthenticatedCookie(req, cookie)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if role != auth.RoleAdmin {
				if w.Code != 403 || svc.calls != 0 {
					t.Fatalf("service state disclosed to %s: %d", role, w.Code)
				}
				return
			}
			if len(svc.watched) != 1 || svc.watched[0] != 42 {
				t.Fatalf("watched tasks = %v", svc.watched)
			}
			if w.Code != 200 || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") || !strings.Contains(w.Body.String(), `"task_id":42`) {
				t.Fatalf("progress response: %d %s", w.Code, w.Body.String())
			}
			svc.err = errors.New("password=private-progress-sentinel")
			w = httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != 503 || strings.Contains(w.Body.String(), "private-progress-sentinel") {
				t.Fatalf("progress error: %d %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestServiceFormLimitsApplyBeforeSharedParsing(t *testing.T) {
	admin := &phase26ServerAdminFake{}
	h, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{ServerAdmin: admin})
	cookie := login(t, h, "admin@nakpanel.test", "NakpanelAdmin!2026")
	for _, path := range []string{"/tools-settings/services/action", "/tools-settings/reauthenticate"} {
		req := httptest.NewRequest(http.MethodPost, "https://panel.test"+path, strings.NewReader(strings.Repeat("x", maxServerAdminJSONBytes+1)))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		addAuthenticatedCookie(req, cookie)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusRequestEntityTooLarge {
			t.Errorf("%s: oversized form status=%d", path, w.Code)
		}
	}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/tools-settings/services/action", nil)
	req.AddCookie(cookie)
	form := url.Values{"csrf_token": {csrfToken(req)}, "service_id": {"web"}, "action": {"reload"}}
	req = httptest.NewRequest(http.MethodPost, "https://panel.test/tools-settings/services/action", strings.NewReader(form.Encode()+"&bad=%GG"))
	req.AddCookie(cookie)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest || admin.controlCalls != 0 {
		t.Fatalf("malformed native form status=%d service calls=%d", w.Code, admin.controlCalls)
	}
}

func TestServiceFormsRejectDuplicateFieldsAndUploads(t *testing.T) {
	admin := &phase26ServerAdminFake{}
	h, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{ServerAdmin: admin})
	cookie := login(t, h, "admin@nakpanel.test", "NakpanelAdmin!2026")
	for _, upload := range []bool{false, true} {
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		_ = writer.WriteField("service_id", "web")
		_ = writer.WriteField("action", "reload")
		if upload {
			part, err := writer.CreateFormFile("config", "nginx.conf")
			if err != nil {
				t.Fatal(err)
			}
			_, _ = part.Write([]byte("fixture"))
		} else {
			_ = writer.WriteField("action", "stop")
		}
		_ = writer.Close()
		req := httptest.NewRequest("POST", "https://panel.test/tools-settings/services/action", &body)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		addAuthenticatedCookie(req, cookie)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 400 || admin.controlCalls != 0 {
			t.Fatalf("ambiguous/uploaded action accepted: %d", w.Code)
		}
	}
}

type phase26ServerAdminFake struct {
	inventory     types.ServerInventory
	inspectErr    error
	inspectCalls  int
	controlReq    types.ControlManagedServiceReq
	controlResult types.ControlManagedServiceResult
	controlErr    error
	controlCalls  int
}

func (f *phase26ServerAdminFake) InspectServer(context.Context) (types.ServerInventory, error) {
	f.inspectCalls++
	return f.inventory, f.inspectErr
}

func (f *phase26ServerAdminFake) ControlManagedService(_ context.Context, req types.ControlManagedServiceReq) (types.ControlManagedServiceResult, error) {
	f.controlCalls++
	f.controlReq = req
	return f.controlResult, f.controlErr
}

func TestServerInventoryJSONContractIsAdminOnly(t *testing.T) {
	checkedAt := time.Date(2026, 7, 23, 12, 0, 0, 0, time.UTC)
	admin := &phase26ServerAdminFake{inventory: types.ServerInventory{
		Hostname: "panel.test", Status: types.ServerStateHealthy, CheckedAt: checkedAt,
	}}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{ServerAdmin: admin})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	req := httptest.NewRequest(http.MethodGet, "https://panel.test/tools-settings/inventory", nil)
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET inventory = %d; body=%s", rec.Code, rec.Body.String())
	}
	var response struct {
		OK        bool                  `json:"ok"`
		Inventory types.ServerInventory `json:"inventory"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode inventory response: %v", err)
	}
	if !response.OK || response.Inventory.Hostname != "panel.test" || admin.inspectCalls != 1 {
		t.Fatalf("inventory response = %#v, calls=%d", response, admin.inspectCalls)
	}

	clientAdmin := &phase26ServerAdminFake{}
	clientHandler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{ServerAdmin: clientAdmin})
	clientCookie := login(t, clientHandler, "client@nakpanel.test", "NakpanelClient!2026")
	req = httptest.NewRequest(http.MethodGet, "https://panel.test/tools-settings/inventory", nil)
	addAuthenticatedCookie(req, clientCookie)
	rec = httptest.NewRecorder()
	clientHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || clientAdmin.inspectCalls != 0 {
		t.Fatalf("client inventory = %d, calls=%d; want 403, 0", rec.Code, clientAdmin.inspectCalls)
	}
}

func TestServerInventoryFailureDoesNotExposeAgentError(t *testing.T) {
	admin := &phase26ServerAdminFake{inspectErr: errors.New("agent secret: " + strings.Repeat("x", 4096))}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{ServerAdmin: admin})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
	req := httptest.NewRequest(http.MethodGet, "https://panel.test/tools-settings/status", nil)
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("GET status = %d; body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "agent secret") || len(rec.Body.String()) > 256 {
		t.Fatalf("inventory error was not safely bounded: %q", rec.Body.String())
	}
}

func TestServerInventoryReturnsSafeCachedFallback(t *testing.T) {
	admin := &phase26ServerAdminFake{
		inventory: types.ServerInventory{
			Hostname: "cached.test", Status: types.ServerStateUnknown,
		},
		inspectErr: serveradmin.ErrInventoryCacheFallback,
	}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{ServerAdmin: admin})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
	req := httptest.NewRequest(http.MethodGet, "https://panel.test/tools-settings/status", nil)
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET cached status = %d; body=%s", rec.Code, rec.Body.String())
	}
	var response struct {
		OK        bool                  `json:"ok"`
		Cached    bool                  `json:"cached"`
		Inventory types.ServerInventory `json:"inventory"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if !response.OK || !response.Cached || response.Inventory.Hostname != "cached.test" {
		t.Fatalf("cached response = %#v", response)
	}
}

func TestInventoryRefreshRequiresCSRF(t *testing.T) {
	admin := &phase26ServerAdminFake{inventory: types.ServerInventory{Status: types.ServerStateHealthy}}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{ServerAdmin: admin})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	req := httptest.NewRequest(http.MethodPost, "https://panel.test/tools-settings/inventory/refresh", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || admin.inspectCalls != 0 {
		t.Fatalf("refresh without CSRF = %d, calls=%d", rec.Code, admin.inspectCalls)
	}

	req = httptest.NewRequest(http.MethodPost, "https://panel.test/tools-settings/inventory/refresh", nil)
	addAuthenticatedCookie(req, cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || admin.inspectCalls != 1 {
		t.Fatalf("refresh with CSRF = %d, calls=%d; body=%s", rec.Code, admin.inspectCalls, rec.Body.String())
	}
}

func TestManagedServiceActionUsesOnlyRegistryIdentifiers(t *testing.T) {
	admin := &phase26ServerAdminFake{controlResult: types.ControlManagedServiceResult{
		ServiceID: "web", Action: "reload", Changed: true,
	}}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{ServerAdmin: admin})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	form := url.Values{"service_id": {"web"}, "action": {"reload"}}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/tools-settings/services/action", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("service action = %d; body=%s", rec.Code, rec.Body.String())
	}
	if admin.controlCalls != 1 || admin.controlReq.ServiceID != "web" || admin.controlReq.Action != "reload" ||
		!strings.HasPrefix(admin.controlReq.OperationID, "op_") || admin.controlReq.ActorUserID <= 0 {
		t.Fatalf("control request = %#v, calls=%d", admin.controlReq, admin.controlCalls)
	}

	for _, form := range []url.Values{
		{"service_id": {"../../nginx.service"}, "action": {"restart"}},
		{"service_id": {"web"}, "action": {"daemon-reload"}},
		{"service_id": {"php-8.6"}, "action": {"disable_redis"}},
		{"service_id": {"php-8.6"}, "action": {"enable_apcu"}, "package": {"php8.6-other"}},
		{"service_id": {"php-8.7"}, "action": {"disable_apcu"}},
		{"service_id": {"web"}, "action": {"disable_apcu"}},
		{"service_id": {"web"}, "action": {"reload"}, "unit": {"nginx.service"}},
		{"service_id": {"web"}, "action": {"reload"}, "command": {"sh -c id"}},
	} {
		req = httptest.NewRequest(http.MethodPost, "https://panel.test/tools-settings/services/action", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		addAuthenticatedCookie(req, cookie)
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("unsafe service action %#v = %d; body=%s", form, rec.Code, rec.Body.String())
		}
	}
	if admin.controlCalls != 1 {
		t.Fatalf("unsafe inputs invoked service controller: calls=%d", admin.controlCalls)
	}
}

func TestServiceRestartAndStopRequireRecentPasswordReauthentication(t *testing.T) {
	admin := &phase26ServerAdminFake{}
	handler, sessions := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{ServerAdmin: admin})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
	sessions.user.AuthenticatedAt = time.Date(2026, 7, 7, 11, 49, 0, 0, time.UTC)

	var req *http.Request
	var rec *httptest.ResponseRecorder
	for _, action := range []string{"restart", "stop", "enable_apcu", "disable_apcu"} {
		service := "web"
		if strings.HasSuffix(action, "_apcu") {
			service = "php-8.6"
		}
		form := url.Values{"service_id": {service}, "action": {action}}
		req = httptest.NewRequest(http.MethodPost, "https://panel.test/tools-settings/services/action", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		addAuthenticatedCookie(req, cookie)
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusPreconditionRequired || admin.controlCalls != 0 {
			t.Fatalf("stale service %s = %d, calls=%d; body=%s", action, rec.Code, admin.controlCalls, rec.Body.String())
		}
	}

	reauthForm := url.Values{"password": {"NakpanelAdmin!2026"}}
	req = httptest.NewRequest(http.MethodPost, "https://panel.test/tools-settings/reauthenticate", strings.NewReader(reauthForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("reauthenticate = %d; body=%s", rec.Code, rec.Body.String())
	}

	stopForm := url.Values{"service_id": {"web"}, "action": {"stop"}}
	req = httptest.NewRequest(http.MethodPost, "https://panel.test/tools-settings/services/action", strings.NewReader(stopForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted || admin.controlCalls != 1 {
		t.Fatalf("recent service stop = %d, calls=%d; body=%s", rec.Code, admin.controlCalls, rec.Body.String())
	}
}

func TestCustomerCanReauthenticateForProtectedDomainChanges(t *testing.T) {
	handler, sessions := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")
	sessions.user.AuthenticatedAt = time.Date(2026, 7, 7, 11, 49, 0, 0, time.UTC)

	form := url.Values{"password": {"NakpanelClient!2026"}}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/tools-settings/reauthenticate", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("customer reauthenticate = %d; body=%s", rec.Code, rec.Body.String())
	}
	if !sessions.RecentlyAuthenticated(sessions.user, 10*time.Minute) {
		t.Fatal("customer session was not marked recently authenticated")
	}
}

func TestServerReauthenticationThrottlesAndAuditsFailures(t *testing.T) {
	workspace := &fakeWorkspaceService{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{Workspace: workspace})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")

	for attempt := 1; attempt <= reauthenticationFailureLimit; attempt++ {
		form := url.Values{"password": {"definitely-wrong"}}
		req := httptest.NewRequest(http.MethodPost, "https://panel.test/tools-settings/reauthenticate", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		addAuthenticatedCookie(req, cookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		want := http.StatusUnauthorized
		if attempt == reauthenticationFailureLimit {
			want = http.StatusTooManyRequests
			if rec.Header().Get("Retry-After") == "" {
				t.Fatal("locked reauthentication omitted Retry-After")
			}
		}
		if rec.Code != want {
			t.Fatalf("failed reauthentication %d = %d; body=%s", attempt, rec.Code, rec.Body.String())
		}
	}

	form := url.Values{"password": {"NakpanelAdmin!2026"}}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/tools-settings/reauthenticate", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("locked correct password = %d; body=%s", rec.Code, rec.Body.String())
	}

	failures := 0
	for _, event := range workspace.audits {
		if event.Action == "server.reauthentication_failed" {
			failures++
		}
	}
	if failures != reauthenticationFailureLimit {
		t.Fatalf("reauthentication failure audits = %d, want %d", failures, reauthenticationFailureLimit)
	}
}

func TestFocusedServerAdminWorkspacesReuseAdminSettingsPage(t *testing.T) {
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{PHPApplications: &fakePHPApplicationService{}})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
	for _, path := range []string{
		"/tools-settings/server",
		"/tools-settings/php",
		"/tools-settings/security",
		"/tools-settings/services",
		"/tools-settings/updates",
		"/tools-settings/logs",
		"/tools-settings/mail",
		"/tools-settings/databases",
		"/tools-settings/operations",
	} {
		req := httptest.NewRequest(http.MethodGet, "https://panel.test"+path, nil)
		addAuthenticatedCookie(req, cookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Tools &amp; Settings") {
			t.Fatalf("GET %s = %d; body=%s", path, rec.Code, rec.Body.String())
		}
	}
	req := httptest.NewRequest(http.MethodGet, "https://panel.test/tools-settings/services", nil)
	addAuthenticatedCookie(req, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	body := rec.Body.String()
	for _, marker := range []string{
		"Service inventory summary",
		"Protected service controls",
		"data-np-service-refresh",
		"data-np-focus-services",
	} {
		if rec.Code != http.StatusOK || !strings.Contains(body, marker) {
			t.Fatalf("managed services page missing %q: status=%d; body=%s", marker, rec.Code, body)
		}
	}
	req = httptest.NewRequest(http.MethodGet, "https://panel.test/tools-settings/updates", nil)
	addAuthenticatedCookie(req, cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	body = rec.Body.String()
	for _, marker := range []string{
		"Update inventory summary",
		"Protected update controls",
		"data-np-update-search",
		"data-np-update-select-all",
		"data-np-update-install-form",
	} {
		if rec.Code != http.StatusOK || !strings.Contains(body, marker) {
			t.Fatalf("system updates page missing %q: status=%d; body=%s", marker, rec.Code, body)
		}
	}

	resellerHandler, _ := newTestHandlerWithOptions(t, auth.RoleReseller, ServerOptions{})
	resellerCookie := login(t, resellerHandler, "reseller@nakpanel.test", "NakpanelReseller!2026")
	req = httptest.NewRequest(http.MethodGet, "https://panel.test/tools-settings/services", nil)
	addAuthenticatedCookie(req, resellerCookie)
	rec = httptest.NewRecorder()
	resellerHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("reseller focused workspace = %d, want 403", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "https://panel.test/tools-utilities", nil)
	addAuthenticatedCookie(req, resellerCookie)
	rec = httptest.NewRecorder()
	resellerHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Tools &amp; Utilities") ||
		strings.Contains(rec.Body.String(), "Service Management") {
		t.Fatalf("reseller utilities = %d; body=%s", rec.Code, rec.Body.String())
	}
}

type freshInventoryAdmin struct {
	phase26ServerAdminFake
	fresh bool
}

func (a *freshInventoryAdmin) CachedServerInventory(context.Context) (*types.ServerInventory, bool) {
	return &types.ServerInventory{Hostname: "snapshot.test"}, a.fresh
}

func TestInventoryOnlyReusesFreshSnapshotOnRead(t *testing.T) {
	a := &freshInventoryAdmin{fresh: true}
	a.inventory.Hostname = "live.test"
	s := Server{serverAdmin: a}
	for _, test := range []struct {
		method string
		fresh  bool
		calls  int
		host   string
	}{
		{http.MethodGet, true, 0, "snapshot.test"},
		{http.MethodPost, true, 1, "live.test"},
		{http.MethodGet, false, 2, "live.test"},
	} {
		a.fresh = test.fresh
		w := httptest.NewRecorder()
		live := s.writeServerInventory(w, httptest.NewRequest(test.method, "/tools-settings/inventory", nil))
		if a.inspectCalls != test.calls || w.Code != 200 || !strings.Contains(w.Body.String(), test.host) || live != (test.host == "live.test") {
			t.Fatalf("unexpected inventory response %d %s", a.inspectCalls, w.Body.String())
		}
	}
}

func TestComponentChecksAreAdminOnly(t *testing.T) {
	for _, tc := range []struct {
		role          auth.Role
		email, pass   string
		status, calls int
	}{
		{auth.RoleAdmin, "admin@nakpanel.test", "NakpanelAdmin!2026", 200, 1},
		{auth.RoleClient, "client@nakpanel.test", "NakpanelClient!2026", 403, 0},
	} {
		provider := &phase26ServerAdminFake{}
		handler, _ := newTestHandlerWithOptions(t, tc.role, ServerOptions{ServerAdmin: provider, DashboardReader: &fakeDashboardReader{}})
		req := httptest.NewRequest(http.MethodGet, "https://panel.test/tools-settings/components", nil)
		addAuthenticatedCookie(req, login(t, handler, tc.email, tc.pass))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != tc.status || provider.inspectCalls != tc.calls || strings.Contains(rec.Body.String(), "Component checks") != (tc.calls == 1) {
			t.Fatalf("role %s got %d, %d calls", tc.role, rec.Code, provider.inspectCalls)
		}
	}
}

type rotationAdmin struct {
	phase26ServerAdminFake
	changes int
}

func (a *rotationAdmin) WebsiteRotation(context.Context) (serveradmin.WebsiteRotation, error) {
	return serveradmin.WebsiteRotation{}, nil
}
func (a *rotationAdmin) SetWebsiteRotation(_ context.Context, actor int64, enabled bool, revision int64) error {
	if actor == 0 || !enabled || revision != 0 {
		return errors.New("unexpected setting")
	}
	a.changes++
	return nil
}
func TestWebsiteRotationRequiresAdminConfirmationAndRecentLogin(t *testing.T) {
	admin := &rotationAdmin{}
	handler, sessions := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{ServerAdmin: admin})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
	post := func(fields string, csrf bool, status int) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "https://panel.test/tools-settings/backups/rotation", strings.NewReader(fields))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if csrf {
			addAuthenticatedCookie(req, cookie)
		} else {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("rotation returned %d, want %d", rec.Code, status)
		}
		return rec.Header().Get("Location")
	}
	body := "mode=enable&revision=0&confirm=yes"
	post(body, false, 403)
	post("mode=enable&revision=0", true, 400)
	if !strings.Contains(post(body, true, 303), "rotation-saved") {
		t.Fatal("change was not saved")
	}
	sessions.user.AuthenticatedAt = time.Date(2026, 7, 7, 11, 49, 0, 0, time.UTC)
	if !strings.Contains(post(body, true, 303), "rotation-auth") {
		t.Fatal("stale session")
	}
	handler, _ = newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{ServerAdmin: admin})
	cookie = login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")
	post(body, true, 403)
	if admin.changes != 1 {
		t.Fatal("unexpected change count", admin.changes)
	}
}
