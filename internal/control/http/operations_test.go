package panelhttp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/operations"
	"github.com/nakroteck/nakpanel/internal/control/provision"
)

type fakeOperations struct {
	OperationsService
	actor             auth.SessionUser
	calls             int
	err               error
	issue             *operations.Issue
	notificationID    int64
	notificationScope operations.Resource
}

func (f *fakeOperations) Notification(_ context.Context, actor auth.SessionUser, id int64, scope operations.Resource) (operations.Notification, error) {
	f.actor, f.notificationID, f.notificationScope = actor, id, scope
	f.calls++
	return operations.Notification{ID: id, Title: "New sign-in address", Summary: "Safe message"}, f.err
}

func TestNotificationDetailHTTPBindsViewer(t *testing.T) {
	for _, role := range []auth.Role{auth.RoleAdmin, auth.RoleReseller, auth.RoleClient} {
		t.Run(string(role), func(t *testing.T) {
			svc := &fakeOperations{}
			h, _ := newTestHandlerWithOptions(t, role, ServerOptions{Operations: svc})
			cookie := login(t, h, string(role)+"@nakpanel.test", "Nakpanel"+strings.ToUpper(string(role[:1]))+string(role[1:])+"!2026")
			call := func(path string, authenticated bool) *httptest.ResponseRecorder {
				r := httptest.NewRequest("GET", "https://panel.test"+path, nil)
				r.Header.Set("Accept", "application/json")
				if authenticated {
					r.AddCookie(cookie)
				}
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				return w
			}
			path := "/api/workspace/operations/notifications/12"
			if w := call(path, false); w.Code != 401 || svc.calls != 0 {
				t.Fatal("anonymous detail", w.Code, w.Body.String())
			}
			for _, suffix := range []string{"/0", "/-1", "/bad", "/12?resource_kind=site", "/12?resource_id=42", "/12?resource_kind=unknown&resource_id=1"} {
				if w := call("/api/workspace/operations/notifications"+suffix, true); w.Code != 400 {
					t.Fatal("invalid detail", suffix, w.Code, w.Body.String())
				}
			}
			w := call(path+"?resource_kind=subscription&resource_id=42", true)
			if w.Code != 200 || !json.Valid(w.Body.Bytes()) || w.Header().Get("Cache-Control") != "no-store" || svc.actor.Role != role || svc.notificationID != 12 || svc.notificationScope.ID != 42 {
				t.Fatal("viewer/scope binding", w.Code, w.Body.String(), svc)
			}
			svc.err = operations.ErrNotFound
			if w := call(path, true); w.Code != 404 {
				t.Fatal("cross-scope detail", w.Code)
			}
			svc.err = errors.New("password=hidden")
			if w := call(path, true); w.Code != 503 || strings.Contains(w.Body.String(), "hidden") {
				t.Fatal("unsafe error", w.Code, w.Body.String())
			}
		})
	}
}

func (f *fakeOperations) Page(_ context.Context, a auth.SessionUser, _ string, _ operations.Filter) (operations.Page, error) {
	f.actor = a
	f.calls++
	return operations.Page{Counts: operations.Counts{ActiveTasks: 5}, Tasks: []operations.Operation{{ID: 42, Kind: "create_backup", Title: "Create backup", Target: "owned.example", State: operations.StateFailed}}}, f.err
}
func (f *fakeOperations) Feed(_ context.Context, a auth.SessionUser, _ int64, _ operations.Filter) (operations.Feed, error) {
	f.actor = a
	f.calls++
	return operations.Feed{Events: []operations.Event{}, Cursor: 12}, f.err
}
func (f *fakeOperations) Issue(_ context.Context, a auth.SessionUser, _ int64) (operations.Issue, error) {
	f.actor = a
	f.calls++
	if f.issue != nil {
		return *f.issue, f.err
	}
	return operations.Issue{}, operations.ErrNotFound
}

func TestIssueDetailsOfferCurrentRoleSettingsDestinations(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		role                      auth.Role
		resource, kind, condition string
		available                 bool
		want                      string
	}{
		{"site TLS", auth.RoleClient, "site", "tls", "certificate", true, "/sites/51?tab=ssl"},
		{"site backup", auth.RoleClient, "site", "backup", "protection", true, "/sites/51?tab=backups"},
		{"site mail", auth.RoleClient, "site", "mail", "readiness", true, "/sites/51?tab=mail"},
		{"site DNS", auth.RoleClient, "site", "dns", "configuration", true, "/sites/51?tab=dns"},
		{"site runtime", auth.RoleClient, "site", "hosting", "readiness", true, "/sites/51?tab=hosting"},
		{"site tasks", auth.RoleReseller, "site", "operation_failed", "run_scheduled_task:task:9", true, "/sites/51/scheduled-tasks"},
		{"site database", auth.RoleClient, "site", "operation_failed", "create_database:9", true, "/sites/51?tab=databases"},
		{"site application", auth.RoleClient, "site", "operation_failed", "deploy_php_release:9", true, "/sites/51/applications"},
		{"site WordPress", auth.RoleClient, "site", "operation_failed", "wordpress_operation:9", true, "/sites/51/wordpress"},
		{"site import", auth.RoleClient, "site", "operation_failed", "mail_import:fixture", true, "/sites/51?tab=mail-imports"},
		{"subscription backups", auth.RoleClient, "subscription", "backup", "protection", true, "/subscriptions/51?tab=backups"},
		{"server mail", auth.RoleAdmin, "server", "mail", "readiness", true, "/tools-settings/mail-server"},
		{"server updates", auth.RoleAdmin, "server", "operation_failed", "system_apply_updates:server", true, "/tools-settings/updates"},
		{"server backup", auth.RoleAdmin, "server", "operation_failed", "server_backup:destination:9", true, "/tools-settings/backups"},
		{"customer", auth.RoleReseller, "customer", "quota", "limit", true, "/customers/51"},
		{"customer unavailable to client", auth.RoleClient, "customer", "quota", "limit", true, ""},
		{"personal delivery", auth.RoleClient, "user", "notification_delivery", "smtp", true, "/activity?tab=preferences"},
		{"removed site", auth.RoleAdmin, "site", "tls", "certificate", false, ""},
		{"server unavailable to client", auth.RoleClient, "server", "mail", "readiness", true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var issue operations.Issue
			data, _ := json.Marshal(map[string]any{"id": 9, "resource": map[string]any{"kind": tc.resource, "id": 51}, "kind": tc.kind, "condition": tc.condition, "resource_available": tc.available})
			if err := json.Unmarshal(data, &issue); err != nil {
				t.Fatal(err)
			}
			if tc.resource == "server" {
				issue.Resource.ID = 0
			}
			svc := &fakeOperations{issue: &issue}
			h, _ := newTestHandlerWithOptions(t, tc.role, ServerOptions{Operations: svc})
			password := "Nakpanel" + strings.ToUpper(string(tc.role[:1])) + string(tc.role[1:]) + "!2026"
			cookie := login(t, h, string(tc.role)+"@nakpanel.test", password)
			r := httptest.NewRequest("GET", "https://panel.test/api/workspace/operations/issues/9", nil)
			r.AddCookie(cookie)
			r.Header.Set("Accept", "application/json")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			var got struct {
				SettingsURL         string `json:"settings_url"`
				SettingsLabel       string `json:"settings_label"`
				SettingsUnavailable string `json:"settings_unavailable"`
			}
			if w.Code != 200 {
				t.Fatal(w.Code, w.Body.String())
			}
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got.SettingsURL != tc.want || (tc.want != "" && got.SettingsLabel == "") || (tc.want == "" && got.SettingsUnavailable == "") {
				t.Fatalf("settings destination: %+v want %q", got, tc.want)
			}
		})
	}
}
func (f *fakeOperations) MarkNotificationRead(_ context.Context, a auth.SessionUser, _ int64) error {
	f.actor = a
	f.calls++
	return f.err
}

func TestOperationsEndpointsAuthenticateAndBindTheViewer(t *testing.T) {
	for _, role := range []auth.Role{auth.RoleAdmin, auth.RoleReseller, auth.RoleClient} {
		t.Run(string(role), func(t *testing.T) {
			service := &fakeOperations{}
			h, _ := newTestHandlerWithOptions(t, role, ServerOptions{Operations: service})
			cookie := login(t, h, string(role)+"@nakpanel.test", "Nakpanel"+strings.ToUpper(string(role[:1]))+string(role[1:])+"!2026")
			call := func(method, path string, authenticated, csrf bool) *httptest.ResponseRecorder {
				r := httptest.NewRequest(method, "https://panel.test"+path, nil)
				r.Header.Set("Accept", "application/json")
				if authenticated {
					r.AddCookie(cookie)
				}
				if csrf {
					r.Header.Set("X-Nakpanel-CSRF", csrfToken(r))
				}
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				return w
			}
			for _, path := range []string{"/api/workspace/operations?view=issues", "/api/workspace/operations/events?after=0", "/api/workspace/tasks"} {
				w := call("GET", path, true, false)
				if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || service.actor.Role != role || service.actor.ID <= 0 {
					t.Fatalf("%s role %s: %d %s", path, role, w.Code, w.Body.String())
				}
			}
			previous := service.calls
			if w := call("GET", "/api/workspace/operations", false, false); w.Code != 401 || service.calls != previous {
				t.Fatal("unauthenticated operations query")
			}
			if w := call("GET", "/api/workspace/operations?resource_id=42", true, false); w.Code != 400 {
				t.Fatal("ambiguous scope accepted")
			}
			if w := call("GET", "/api/workspace/operations?limit=201", true, false); w.Code != 400 {
				t.Fatal("unbounded page accepted")
			}
			if w := call("GET", "/api/workspace/operations/issues/99", true, false); w.Code != 404 {
				t.Fatal("foreign issue was not hidden")
			} else if !strings.Contains(w.Header().Get("Content-Type"), "application/json") || !json.Valid(w.Body.Bytes()) {
				t.Fatal("removed/denied issue is unreadable by the JSON client", w.Body.String())
			}
			if w := call("POST", "/api/workspace/operations/notifications/1/read", true, false); w.Code != 403 {
				t.Fatalf("receipt mutation without CSRF: %d", w.Code)
			}
			if w := call("POST", "/api/workspace/operations/notifications/1/read", true, true); w.Code != 204 {
				t.Fatalf("receipt: %d %s", w.Code, w.Body.String())
			}
			service.err = errors.New("database password=do-not-show")
			if w := call("GET", "/api/workspace/operations", true, false); w.Code != 503 || strings.Contains(w.Body.String(), "do-not-show") {
				t.Fatal("internal diagnostic exposed")
			}
		})
	}
}

type recoveryOperations struct {
	fakeOperations
	confirms  string
	recovered bool
}

func (f *recoveryOperations) Preflight(context.Context, auth.SessionUser, int64) (provision.RecoveryPreflight, error) {
	return provision.RecoveryPreflight{Allowed: true, Confirmation: "fresh"}, nil
}
func (f *recoveryOperations) Recover(_ context.Context, _ auth.SessionUser, _ int64, c string) (provision.RecoveryStarted, error) {
	f.confirms = c
	f.recovered = true
	return provision.RecoveryStarted{OperationID: 42}, nil
}
func (f *recoveryOperations) RequestVerification(context.Context, auth.SessionUser, int64) error {
	return nil
}
func TestOperationsRecoveryRequiresAdminConfirmationAndCSRF(t *testing.T) {
	for _, role := range []auth.Role{auth.RoleAdmin, auth.RoleClient} {
		t.Run(string(role), func(t *testing.T) {
			svc := &recoveryOperations{}
			h, _ := newTestHandlerWithOptions(t, role, ServerOptions{Operations: svc})
			password := "NakpanelAdmin!2026"
			if role == auth.RoleClient {
				password = "NakpanelClient!2026"
			}
			cookie := login(t, h, string(role)+"@nakpanel.test", password)
			for _, tc := range []struct {
				body   string
				csrf   bool
				status int
			}{{`{"confirmation":"fresh","confirmed":true}`, false, 403}, {`{"confirmation":"fresh"}`, true, 400}, {`{"confirmation":"fresh","confirmed":true}`, true, 202}} {
				r := httptest.NewRequest("POST", "https://panel.test/api/workspace/operations/issues/7/recover", strings.NewReader(tc.body))
				r.Header.Set("Content-Type", "application/json")
				r.Header.Set("Accept", "application/json")
				r.AddCookie(cookie)
				if tc.csrf {
					r.Header.Set("X-Nakpanel-CSRF", csrfToken(r))
				}
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				want := tc.status
				if role == auth.RoleClient && tc.csrf {
					want = 404
				}
				if w.Code != want {
					t.Fatalf("status=%d want=%d %s", w.Code, want, w.Body.String())
				}
			}
			if role == auth.RoleClient && svc.recovered {
				t.Fatal("client triggered recovery")
			}
		})
	}
}

type preferencesOperations struct {
	fakeOperations
	mode    string
	enabled bool
}

func (f *preferencesOperations) Preferences(context.Context, auth.SessionUser) (operations.Preferences, error) {
	return operations.Preferences{EmailMode: f.mode, CriticalInApp: true, SecurityInApp: true}, nil
}
func (f *preferencesOperations) SavePreferences(_ context.Context, _ auth.SessionUser, p operations.Preferences) error {
	f.mode = p.EmailMode
	return nil
}
func (f *preferencesOperations) DeliveryPolicy(context.Context, auth.SessionUser) (operations.DeliveryPolicy, error) {
	return operations.DeliveryPolicy{Enabled: f.enabled}, nil
}
func (f *preferencesOperations) SaveDeliveryPolicy(_ context.Context, _ auth.SessionUser, p operations.DeliveryPolicy) error {
	f.enabled = p.Enabled
	return nil
}
func TestOperationsPreferenceMutationsCannotDisableMandatoryInbox(t *testing.T) {
	svc := &preferencesOperations{}
	h, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{Operations: svc})
	cookie := login(t, h, "admin@nakpanel.test", "NakpanelAdmin!2026")
	for _, tc := range []struct {
		path, body string
		code       int
	}{{"preferences", `{"email_mode":"digest","critical_in_app":false}`, 400}, {"delivery-policy", `{}`, 400}, {"preferences", `{"email_mode":"digest"}`, 204}, {"delivery-policy", `{"enabled":true}`, 204}} {
		r := httptest.NewRequest("POST", "https://panel.test/api/workspace/operations/"+tc.path, strings.NewReader(tc.body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json")
		r.AddCookie(cookie)
		r.Header.Set("X-Nakpanel-CSRF", csrfToken(r))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.code {
			t.Fatal(tc.path, w.Code, w.Body.String())
		}
	}
	if svc.mode != "digest" || !svc.enabled {
		t.Fatal("policy not persisted")
	}
}

type streamFakeOperations struct {
	fakeOperations
	mu        sync.Mutex
	page      operations.Page
	feeds     []operations.Feed
	feedAfter []int64
}

func (f *streamFakeOperations) Page(_ context.Context, actor auth.SessionUser, _ string, _ operations.Filter) (operations.Page, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.actor = actor
	f.calls++
	return f.page, f.err
}

func (f *streamFakeOperations) Feed(_ context.Context, actor auth.SessionUser, after int64, _ operations.Filter) (operations.Feed, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.actor = actor
	f.calls++
	f.feedAfter = append(f.feedAfter, after)
	if len(f.feeds) > 0 {
		next := f.feeds[0]
		f.feeds = f.feeds[1:]
		return next, f.err
	}
	return operations.Feed{Events: []operations.Event{}, Cursor: after}, f.err
}

func newTestOperationsStreamServer(t *testing.T, role auth.Role, svc OperationsService) (*Server, *http.Cookie) {
	t.Helper()
	email := "admin@nakpanel.test"
	password := "NakpanelAdmin!2026"
	switch role {
	case auth.RoleClient:
		email = "client@nakpanel.test"
		password = "NakpanelClient!2026"
	case auth.RoleReseller:
		email = "reseller@nakpanel.test"
		password = "NakpanelReseller!2026"
	}
	hash, err := auth.HashPassword(password, auth.TestPasswordParams)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	sessionStore := &fakeSessionStore{
		user: auth.SessionUser{ID: 1, Email: email, Role: role},
	}
	sessionManager := auth.NewSessionManager(sessionStore, auth.SessionOptions{
		TTL:        time.Hour,
		TokenBytes: 32,
		Now:        func() time.Time { return time.Date(2026, 7, 7, 12, 0, 0, 0, time.UTC) },
	})
	srv := NewServer(fakeUserStore{
		users: map[string]auth.User{
			email: {ID: 1, Email: email, PasswordHash: hash, Role: role},
		},
	}, sessionManager, ServerOptions{
		Operations: svc,
		SecurityDB: loginSecurityDB(t, loginSecurityConnector{}),
	})
	cookie := login(t, srv.Handler(), email, password)
	return srv, cookie
}

type sseFrame struct {
	id    string
	event string
	data  string
	ping  bool
}

func readSSEFrames(t *testing.T, scanner *bufio.Scanner, want int, timeout time.Duration) []sseFrame {
	t.Helper()
	type result struct {
		frames []sseFrame
		err    error
	}
	ch := make(chan result, 1)
	go func() {
		var frames []sseFrame
		var cur sseFrame
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" {
				if cur.id != "" || cur.event != "" || cur.data != "" || cur.ping {
					frames = append(frames, cur)
					cur = sseFrame{}
					if len(frames) >= want {
						ch <- result{frames: frames}
						return
					}
				}
				continue
			}
			switch {
			case strings.HasPrefix(line, ":"):
				cur.ping = true
			case strings.HasPrefix(line, "id: "):
				cur.id = strings.TrimPrefix(line, "id: ")
			case strings.HasPrefix(line, "event: "):
				cur.event = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				cur.data = strings.TrimPrefix(line, "data: ")
			}
		}
		ch <- result{frames: frames, err: scanner.Err()}
	}()
	select {
	case res := <-ch:
		if res.err != nil {
			t.Fatalf("readSSEFrames error: %v", res.err)
		}
		if len(res.frames) < want {
			t.Fatalf("got %d SSE frames, want %d: %+v", len(res.frames), want, res.frames)
		}
		return res.frames
	case <-time.After(timeout):
		t.Fatalf("timed out waiting for %d SSE frames", want)
		return nil
	}
}

func TestOperationsStreamValidationAndAuth(t *testing.T) {
	svc := &streamFakeOperations{}
	srv, cookie := newTestOperationsStreamServer(t, auth.RoleAdmin, svc)

	r := httptest.NewRequest(http.MethodGet, "https://panel.test/api/workspace/operations/stream", nil)
	w := httptest.NewRecorder()
	srv.handleOperationsStream(w, r)
	if w.Code != http.StatusUnauthorized || svc.calls != 0 {
		t.Fatalf("unauthenticated stream: code=%d calls=%d body=%q", w.Code, svc.calls, w.Body.String())
	}

	for _, tc := range []struct {
		name        string
		target      string
		lastEventID string
	}{
		{"negative after", "https://panel.test/api/workspace/operations/stream?after=-1", ""},
		{"non-numeric after", "https://panel.test/api/workspace/operations/stream?after=abc", ""},
		{"negative Last-Event-ID", "https://panel.test/api/workspace/operations/stream", "-5"},
		{"non-numeric Last-Event-ID", "https://panel.test/api/workspace/operations/stream", "bad"},
		{"invalid filter limit", "https://panel.test/api/workspace/operations/stream?limit=201", ""},
		{"invalid status", "https://panel.test/api/workspace/operations/stream?status=bad", ""},
		{"invalid severity", "https://panel.test/api/workspace/operations/stream?severity=bad", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.target, nil)
			req.AddCookie(cookie)
			if tc.lastEventID != "" {
				req.Header.Set("Last-Event-ID", tc.lastEventID)
			}
			rec := httptest.NewRecorder()
			srv.handleOperationsStream(rec, req)
			if rec.Code != http.StatusBadRequest || rec.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("%s: got code=%d cache=%q want=400/no-store body=%q", tc.name, rec.Code, rec.Header().Get("Cache-Control"), rec.Body.String())
			}
		})
	}

	srvNilOps, cookieNilOps := newTestOperationsStreamServer(t, auth.RoleAdmin, nil)
	req := httptest.NewRequest(http.MethodGet, "https://panel.test/api/workspace/operations/stream", nil)
	req.AddCookie(cookieNilOps)
	rec := httptest.NewRecorder()
	srvNilOps.handleOperationsStream(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil operations stream: code=%d want=503", rec.Code)
	}
}

func TestOperationsStreamEmitsSnapshotEventsHeartbeatAndExitsOnCancel(t *testing.T) {
	origPoll := operationsStreamPollInterval
	origHeartbeat := operationsStreamHeartbeatInterval
	operationsStreamPollInterval = 15 * time.Millisecond
	operationsStreamHeartbeatInterval = 35 * time.Millisecond
	defer func() {
		operationsStreamPollInterval = origPoll
		operationsStreamHeartbeatInterval = origHeartbeat
	}()

	svc := &streamFakeOperations{
		page: operations.Page{
			Cursor: 10,
			Counts: operations.Counts{OpenIssues: 2, ActiveTasks: 0, Unread: 3},
			Tasks: []operations.Operation{
				{ID: 42, Kind: "create_backup", Title: "Create backup", Target: "owned.example", State: operations.StateSucceeded},
			},
		},
		feeds: []operations.Feed{
			{
				Cursor: 11,
				Events: []operations.Event{
					{ID: 101, Cursor: 11, Kind: "task.succeeded", OperationID: 42, Summary: "Backup completed"},
				},
			},
		},
	}
	srv, cookie := newTestOperationsStreamServer(t, auth.RoleAdmin, svc)

	handlerDone := make(chan struct{})
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(handlerDone)
		srv.handleOperationsStream(w, r)
	}))
	defer ts.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/workspace/operations/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(cookie)
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d want=200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("Content-Type=%q want text/event-stream", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control=%q want no-store", cc)
	}

	scanner := bufio.NewScanner(resp.Body)
	// Expect: initial snapshot (cursor 10), then operation_event (cursor 11), then refreshed snapshot (cursor 11), plus at least a ping.
	frames := readSSEFrames(t, scanner, 4, 2*time.Second)

	if frames[0].event != "snapshot" || frames[0].id != "10" {
		t.Fatalf("frame[0] = %+v, want snapshot id=10", frames[0])
	}
	var snap struct {
		Cursor int64                  `json:"cursor"`
		Counts operations.Counts      `json:"counts"`
		Tasks  []operations.Operation `json:"tasks"`
	}
	if err := json.Unmarshal([]byte(frames[0].data), &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Cursor != 10 || snap.Counts.OpenIssues != 2 || snap.Counts.Unread != 3 || len(snap.Tasks) != 1 || snap.Tasks[0].ID != 42 {
		t.Fatalf("initial snapshot payload = %+v", snap)
	}

	if frames[1].event != "operation_event" || frames[1].id != "11" {
		t.Fatalf("frame[1] = %+v, want operation_event id=11", frames[1])
	}
	var ev operations.Event
	if err := json.Unmarshal([]byte(frames[1].data), &ev); err != nil {
		t.Fatal(err)
	}
	if ev.ID != 101 || ev.Summary != "Backup completed" {
		t.Fatalf("operation_event payload = %+v", ev)
	}

	if frames[2].event != "snapshot" || frames[2].id != "11" {
		t.Fatalf("frame[2] = %+v, want refreshed snapshot id=11", frames[2])
	}

	sawPing := frames[3].ping
	for !sawPing {
		more := readSSEFrames(t, scanner, 1, 2*time.Second)
		if more[0].ping {
			sawPing = true
		}
	}

	svc.mu.Lock()
	firstFeedAfter := svc.feedAfter[0]
	svc.mu.Unlock()
	if firstFeedAfter != 10 {
		t.Fatalf("first Feed after=%d, want 10 (synced from initial page cursor)", firstFeedAfter)
	}

	cancel()
	select {
	case <-handlerDone:
	case <-time.After(2 * time.Second):
		t.Fatal("handleOperationsStream did not exit cleanly after context cancellation")
	}
}

func TestOperationsStreamPreservesExplicitReconnectCursor(t *testing.T) {
	origPoll := operationsStreamPollInterval
	origHeartbeat := operationsStreamHeartbeatInterval
	operationsStreamPollInterval = 15 * time.Millisecond
	operationsStreamHeartbeatInterval = time.Hour
	defer func() {
		operationsStreamPollInterval = origPoll
		operationsStreamHeartbeatInterval = origHeartbeat
	}()

	for _, after := range []int64{0, 15} {
		t.Run(strconv.FormatInt(after, 10), func(t *testing.T) {
			svc := &streamFakeOperations{
				page: operations.Page{
					Cursor: 20,
					Counts: operations.Counts{ActiveTasks: 0},
				},
				feeds: []operations.Feed{
					{
						Cursor: 18,
						Events: []operations.Event{
							{ID: 55, Cursor: 18, Kind: "task.failed", Summary: "Missed event"},
						},
					},
				},
			}
			srv, cookie := newTestOperationsStreamServer(t, auth.RoleClient, svc)

			handlerDone := make(chan struct{})
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				defer close(handlerDone)
				srv.handleOperationsStream(w, r)
			}))
			defer ts.Close()

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/workspace/operations/stream", nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Last-Event-ID", strconv.FormatInt(after, 10))
			req.AddCookie(cookie)
			resp, err := ts.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()

			scanner := bufio.NewScanner(resp.Body)
			frames := readSSEFrames(t, scanner, 3, 2*time.Second)
			if frames[0].event != "snapshot" || frames[0].id != strconv.FormatInt(after, 10) {
				t.Fatalf("reconnect snapshot = %+v, want id=%d", frames[0], after)
			}
			if frames[1].event != "operation_event" || frames[1].id != "18" {
				t.Fatalf("reconnect event = %+v, want operation_event id=18", frames[1])
			}
			if frames[2].event != "snapshot" || frames[2].id != "18" {
				t.Fatalf("post-event snapshot = %+v, want id=18", frames[2])
			}
			svc.mu.Lock()
			firstFeedAfter := svc.feedAfter[0]
			svc.mu.Unlock()
			if firstFeedAfter != after {
				t.Fatalf("reconnect Feed after=%d, want %d", firstFeedAfter, after)
			}

			cancel()
			select {
			case <-handlerDone:
			case <-time.After(2 * time.Second):
				t.Fatal("handleOperationsStream did not exit cleanly")
			}
		})
	}
}

type syncSessionStore struct {
	mu    sync.Mutex
	inner fakeSessionStore
	err   error
}

func (s *syncSessionStore) CreateSession(ctx context.Context, tokenHash string, userID int64, expiresAt time.Time, meta auth.SessionMeta) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.err = nil
	return s.inner.CreateSession(ctx, tokenHash, userID, expiresAt, meta)
}

func (s *syncSessionStore) GetSession(ctx context.Context, tokenHash string, now time.Time) (auth.SessionUser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return auth.SessionUser{}, s.err
	}
	return s.inner.GetSession(ctx, tokenHash, now)
}

func (s *syncSessionStore) DeleteSession(ctx context.Context, tokenHash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.inner.DeleteSession(ctx, tokenHash)
}

func (s *syncSessionStore) MarkSessionReauthenticated(ctx context.Context, tokenHash string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.inner.MarkSessionReauthenticated(ctx, tokenHash)
}

func (s *syncSessionStore) RecentlyAuthenticated(user auth.SessionUser, within time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.inner.RecentlyAuthenticated(user, within)
}

func (s *syncSessionStore) setError(err error) {
	s.mu.Lock()
	s.err = err
	s.mu.Unlock()
}

func TestOperationsStreamSessionRevalidation(t *testing.T) {
	origPoll := operationsStreamPollInterval
	origHeartbeat := operationsStreamHeartbeatInterval
	operationsStreamPollInterval = 15 * time.Millisecond
	operationsStreamHeartbeatInterval = time.Hour
	defer func() {
		operationsStreamPollInterval = origPoll
		operationsStreamHeartbeatInterval = origHeartbeat
	}()

	for _, tc := range []struct {
		name    string
		err     error
		expired bool
	}{{"revoked", auth.ErrSessionNotFound, true}, {"temporary error", errors.New("database temporarily unavailable"), false}} {
		t.Run(tc.name, func(t *testing.T) {
			password := "NakpanelAdmin!2026"
			hash, err := auth.HashPassword(password, auth.TestPasswordParams)
			if err != nil {
				t.Fatalf("HashPassword: %v", err)
			}
			store := &syncSessionStore{inner: fakeSessionStore{user: auth.SessionUser{ID: 1, Email: "admin@nakpanel.test", Role: auth.RoleAdmin}}}
			sessions := auth.NewSessionManager(store, auth.SessionOptions{
				TTL:        time.Hour,
				TokenBytes: 32,
				Now:        func() time.Time { return time.Date(2026, 7, 7, 12, 0, 0, 0, time.UTC) },
			})
			svc := &streamFakeOperations{page: operations.Page{Cursor: 10}}
			srv := NewServer(fakeUserStore{
				users: map[string]auth.User{"admin@nakpanel.test": {ID: 1, Email: "admin@nakpanel.test", PasswordHash: hash, Role: auth.RoleAdmin}},
			}, sessions, ServerOptions{
				Operations: svc,
				SecurityDB: loginSecurityDB(t, loginSecurityConnector{}),
			})
			cookie := login(t, srv.Handler(), "admin@nakpanel.test", password)

			handlerDone := make(chan struct{})
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				defer close(handlerDone)
				srv.handleOperationsStream(w, r)
			}))
			defer ts.Close()

			req, err := http.NewRequest(http.MethodGet, ts.URL+"/api/workspace/operations/stream", nil)
			if err != nil {
				t.Fatal(err)
			}
			req.AddCookie(cookie)
			resp, err := ts.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()

			scanner := bufio.NewScanner(resp.Body)
			initial := readSSEFrames(t, scanner, 1, 2*time.Second)
			if initial[0].event != "snapshot" {
				t.Fatalf("initial frame = %+v, want snapshot", initial[0])
			}

			store.setError(tc.err)

			if tc.expired {
				expired := readSSEFrames(t, scanner, 1, 2*time.Second)
				if expired[0].event != "auth_expired" || expired[0].data != `{"status":401,"location":"/login"}` {
					t.Fatalf("expired frame = %+v, want auth_expired", expired[0])
				}

			}
			select {
			case <-handlerDone:
			case <-time.After(2 * time.Second):
				t.Fatal("handleOperationsStream did not exit after session revalidation failed")
			}
			if !tc.expired {
				for scanner.Scan() {
					if scanner.Text() == "event: auth_expired" {
						t.Fatal("temporary store error should allow reconnect")
					}
				}
			}
		})
	}
}

func TestOperationsStreamDrainsFeedMoreBoundedPerTick(t *testing.T) {
	origPoll := operationsStreamPollInterval
	origHeartbeat := operationsStreamHeartbeatInterval
	operationsStreamPollInterval = 15 * time.Millisecond
	operationsStreamHeartbeatInterval = time.Hour
	defer func() {
		operationsStreamPollInterval = origPoll
		operationsStreamHeartbeatInterval = origHeartbeat
	}()

	feeds := make([]operations.Feed, 6)
	for i := range feeds {
		c := int64(11 + i)
		feeds[i] = operations.Feed{
			Cursor: c,
			More:   true,
			Events: []operations.Event{{ID: int64(200 + i), Cursor: c, Kind: "task.progress", Summary: "step"}},
		}
	}
	svc := &streamFakeOperations{
		page:  operations.Page{Cursor: 10},
		feeds: feeds,
	}
	srv, cookie := newTestOperationsStreamServer(t, auth.RoleAdmin, svc)

	handlerDone := make(chan struct{})
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(handlerDone)
		srv.handleOperationsStream(w, r)
	}))
	defer ts.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/workspace/operations/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(cookie)
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	scanner := bufio.NewScanner(resp.Body)
	// First tick drains max 5 pages (cursors 11..15) and flushes them before emitting snapshot id=15.
	frames := readSSEFrames(t, scanner, 7, 2*time.Second)
	if frames[0].event != "snapshot" || frames[0].id != "10" {
		t.Fatalf("frame[0] = %+v", frames[0])
	}
	for i := 1; i <= 5; i++ {
		if frames[i].event != "operation_event" || frames[i].id != []string{"", "11", "12", "13", "14", "15"}[i] {
			t.Fatalf("frame[%d] = %+v", i, frames[i])
		}
	}
	if frames[6].event != "snapshot" || frames[6].id != "15" {
		t.Fatalf("frame[6] = %+v, want snapshot id=15 after 5-page cap", frames[6])
	}

	cancel()
	select {
	case <-handlerDone:
	case <-time.After(2 * time.Second):
		t.Fatal("handleOperationsStream did not exit cleanly")
	}
}
