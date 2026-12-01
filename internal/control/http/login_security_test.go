package panelhttp

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/serveradmin"
)

// The handler fixtures represent an available security store with no enrolled
// authenticator. Individual login tests can inject failed or malformed state.
type loginSecurityConnector struct {
	totpError error
	envelope  []byte
}

func (c loginSecurityConnector) Connect(context.Context) (driver.Conn, error) { return c, nil }
func (c loginSecurityConnector) Driver() driver.Driver                        { return c }
func (c loginSecurityConnector) Open(string) (driver.Conn, error)             { return c, nil }
func (c loginSecurityConnector) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("unsupported test statement")
}
func (c loginSecurityConnector) Close() error { return nil }
func (c loginSecurityConnector) Begin() (driver.Tx, error) {
	return nil, errors.New("unsupported test transaction")
}
func (c loginSecurityConnector) ExecContext(context.Context, string, []driver.NamedValue) (driver.Result, error) {
	return driver.RowsAffected(1), nil
}
func (c loginSecurityConnector) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	if strings.Contains(query, "SELECT secret_envelope") {
		if c.totpError != nil {
			return nil, c.totpError
		}
		rows := &loginSecurityRows{columns: []string{"secret_envelope", "confirmed_at", "last_used_step"}}
		if c.envelope != nil {
			rows.values = []driver.Value{c.envelope, time.Now(), int64(-1)}
		}
		return rows, nil
	}
	if strings.Contains(query, "FROM login_attempts WHERE") {
		return &loginSecurityRows{columns: []string{"email_failures", "ip_failures"}, values: []driver.Value{int64(0), int64(0)}}, nil
	}
	return &loginSecurityRows{columns: []string{"unused"}}, nil
}

type loginSecurityRows struct {
	columns []string
	values  []driver.Value
}

func (r *loginSecurityRows) Columns() []string { return r.columns }
func (r *loginSecurityRows) Close() error      { return nil }
func (r *loginSecurityRows) Next(values []driver.Value) error {
	if r.values == nil {
		return io.EOF
	}
	copy(values, r.values)
	r.values = nil
	return nil
}

func loginSecurityDB(t *testing.T, connector loginSecurityConnector) *sql.DB {
	t.Helper()
	db := sql.OpenDB(connector)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestLoginFailsClosedWhenTOTPStorageUnavailable(t *testing.T) {
	for _, tc := range []struct {
		name      string
		connector *loginSecurityConnector
	}{
		{name: "missing storage"},
		{name: "lookup failed", connector: &loginSecurityConnector{totpError: errors.New("storage unavailable")}},
		{name: "malformed envelope", connector: &loginSecurityConnector{envelope: []byte(`{invalid`)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hash, err := auth.HashPassword("password", auth.TestPasswordParams)
			if err != nil {
				t.Fatal(err)
			}
			store := &fakeSessionStore{}
			options := ServerOptions{}
			if tc.connector != nil {
				options.SecurityDB = loginSecurityDB(t, *tc.connector)
			}
			server := NewServer(fakeUserStore{users: map[string]auth.User{"client@example.test": {ID: 1, Email: "client@example.test", PasswordHash: hash, Role: auth.RoleClient}}}, auth.NewSessionManager(store, auth.SessionOptions{}), options)
			r := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader("email=client%40example.test&password=password"))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()
			server.Handler().ServeHTTP(w, r)
			if w.Code != http.StatusServiceUnavailable {
				t.Errorf("status=%d, want 503", w.Code)
			}
			if store.tokenHash != "" {
				t.Error("created a full session without checking TOTP state")
			}
			for _, cookie := range w.Result().Cookies() {
				if cookie.Name == SessionCookieName {
					t.Error("set a session cookie without checking TOTP state")
				}
			}
		})
	}
}

func TestLoginWithoutEnrolledTOTPSucceeds(t *testing.T) {
	handler, store := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{SecurityDB: loginSecurityDB(t, loginSecurityConnector{})})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")
	if cookie.Value == "" || store.tokenHash == "" {
		t.Fatal("no session for a user without TOTP")
	}
}

func TestLoginWithConfirmedTOTPStartsChallengeWithoutSession(t *testing.T) {
	handler, store := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{SecurityDB: loginSecurityDB(t, loginSecurityConnector{envelope: []byte(`{}`)})})
	r := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader("email=client%40nakpanel.test&password=NakpanelClient%212026"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/login/2fa" {
		t.Fatalf("status=%d location=%q, want TOTP challenge", w.Code, w.Header().Get("Location"))
	}
	if store.tokenHash != "" {
		t.Fatal("created full session before the TOTP challenge")
	}
	challenge := false
	for _, cookie := range w.Result().Cookies() {
		if cookie.Name == SessionCookieName {
			t.Fatal("set session cookie before the TOTP challenge")
		}
		if cookie.Name == loginChallengeCookieName && cookie.Value != "" {
			challenge = true
		}
	}
	if !challenge {
		t.Fatal("missing challenge cookie")
	}
}

// fail2banFailregex mirrors deploy/fail2ban/nakpanel-login.conf with <HOST>
// expanded. If these drift apart the jail silently stops matching.
var fail2banFailregex = regexp.MustCompile(`nakpanel-auth: login failed for "[^"]*" from (\S+)\s*$`)

// TestAuthFailureLineAlwaysMatchesFail2banFilter pins a one-character jail
// bypass: the email is attacker-controlled, and %q escapes an embedded quote
// as \", which made [^"]* stop early so the line never matched and the source
// IP was never banned.
func TestAuthFailureLineAlwaysMatchesFail2banFilter(t *testing.T) {
	hostile := []string{
		"victim@example.com",
		`a"b@example.com`,
		`" from 1.2.3.4` + "\n" + `nakpanel-auth: login failed for "x`,
		`back\slash@example.com`,
		strings.Repeat("a", 500) + "@example.com",
		"user with spaces@example.com",
		"\x00\x1b[31m@example.com",
	}
	for _, email := range hostile {
		line := "Aug 27 00:00:00 host nakpanel-auth: login failed for \"" +
			sanitizeLogField(email) + "\" from 203.0.113.5"
		if strings.Count(line, "\n") != 0 {
			t.Fatalf("sanitized line contains a newline for %q", email)
		}
		match := fail2banFailregex.FindStringSubmatch(line)
		if match == nil {
			t.Fatalf("fail2ban filter does not match the line produced for %q:\n%s", email, line)
		}
		if match[1] != "203.0.113.5" {
			t.Fatalf("filter captured host %q (expected 203.0.113.5) for %q", match[1], email)
		}
	}
}

func TestSanitizeLogFieldKeepsOrdinaryEmailsIntact(t *testing.T) {
	for _, email := range []string{"admin@nakpanel.test", "first.last+tag@sub.example.co.uk", "a_b-c@x.io"} {
		if got := sanitizeLogField(email); got != email {
			t.Fatalf("sanitizeLogField(%q) = %q, want it unchanged", email, got)
		}
	}
}

func TestTwoFactorFragmentRequestsRenderInsideMainShell(t *testing.T) {
	store := &fakeSessionStore{
		user: auth.SessionUser{
			ID:    1,
			Email: "client@nakpanel.test",
			Role:  auth.RoleClient,
		},
	}
	sessions := auth.NewSessionManager(store, auth.SessionOptions{})
	token, _, err := sessions.Create(context.Background(), 1, auth.SessionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	store.user.AuthenticatedAt = time.Now()
	key, err := hex.DecodeString("000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	keyring, err := serveradmin.NewKeyring(1, map[int][]byte{1: key})
	if err != nil {
		t.Fatal(err)
	}
	securityDB := loginSecurityDB(t, loginSecurityConnector{})

	handler := NewServer(nil, sessions, ServerOptions{
		SecurityDB:      securityDB,
		SecurityKeyring: keyring,
	}).Handler()

	req := httptest.NewRequest(http.MethodGet, "https://panel.test/account/2fa", nil)
	req.Header.Set("X-Nakpanel-Fragment", "main")
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: token})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /account/2fa fragment status = %d, want 200", rec.Code)
	}
	getBody := rec.Body.String()
	if strings.Contains(strings.ToLower(getBody), "<!doctype html") || !strings.Contains(getBody, `data-np-fragment="main"`) {
		t.Fatalf("GET /account/2fa did not return main fragment:\n%s", getBody)
	}
	csrfMatch := regexp.MustCompile(`name="csrf_token" value="([^"]+)"`).FindStringSubmatch(getBody)
	if len(csrfMatch) < 2 {
		t.Fatalf("GET /account/2fa fragment missing csrf_token input:\n%s", getBody)
	}

	req = httptest.NewRequest(http.MethodPost, "https://panel.test/account/2fa/setup", nil)
	req.Header.Set("X-Nakpanel-Fragment", "main")
	req.Header.Set("X-Nakpanel-CSRF", csrfMatch[1])
	req.Header.Set("Origin", "https://panel.test")
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: token})
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /account/2fa/setup fragment status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	postBody := rec.Body.String()
	if strings.Contains(strings.ToLower(postBody), "<!doctype html") || !strings.Contains(postBody, `data-np-fragment="main"`) || !strings.Contains(postBody, `data:image/png;base64,`) {
		t.Fatalf("POST /account/2fa/setup did not return fragment with QR code:\n%s", postBody)
	}
}

func TestClientReauthenticateFlowsForAccount2FA(t *testing.T) {
	handler, _ := newTestHandler(t, auth.RoleClient)
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")

	getReq := httptest.NewRequest(http.MethodGet, "https://panel.test/account/2fa", nil)
	getReq.AddCookie(cookie)
	getRec := httptest.NewRecorder()
	handler.ServeHTTP(getRec, getReq)
	csrfMatch := regexp.MustCompile(`name="csrf_token" value="([^"]+)"`).FindStringSubmatch(getRec.Body.String())
	if len(csrfMatch) < 2 {
		t.Fatalf("GET /account/2fa missing csrf_token")
	}
	csrf := csrfMatch[1]

	// 1. JSON SPA submit with wrong password returns 401 JSON error
	badForm := url.Values{"password": {"wrong-password"}}
	req := httptest.NewRequest(http.MethodPost, "https://panel.test/tools-settings/reauthenticate", strings.NewReader(badForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Nakpanel-CSRF", csrf)
	req.Header.Set("Origin", "https://panel.test")
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "Password verification failed") {
		t.Fatalf("wrong password status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 2. JSON SPA submit with valid URL-encoded password returns 200 JSON ok:true
	okForm := url.Values{"password": {"NakpanelClient!2026"}}
	req = httptest.NewRequest(http.MethodPost, "https://panel.test/tools-settings/reauthenticate", strings.NewReader(okForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Nakpanel-CSRF", csrf)
	req.Header.Set("Origin", "https://panel.test")
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("valid JSON reauth status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 3. No-JS HTML form POST with Referer: /account/2fa redirects 303 -> /account/2fa
	noJSForm := url.Values{"password": {"NakpanelClient!2026"}, "csrf_token": {csrf}}
	req = httptest.NewRequest(http.MethodPost, "https://panel.test/tools-settings/reauthenticate", strings.NewReader(noJSForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "text/html")
	req.Header.Set("Referer", "https://panel.test/account/2fa")
	req.Header.Set("Origin", "https://panel.test")
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/account/2fa" {
		t.Fatalf("no-JS reauth redirect status=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}
}
