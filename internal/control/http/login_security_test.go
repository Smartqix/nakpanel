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
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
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
	for _, tc := range []struct {
		name, action string
		db           loginSecurityConnector
		status       int
	}{
		{"confirmed enrollment", "activate", loginSecurityConnector{envelope: []byte(`{}`)}, http.StatusConflict},
		{"unavailable enrollment", "setup", loginSecurityConnector{totpError: errors.New("connection unavailable")}, http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handler := NewServer(nil, sessions, ServerOptions{SecurityDB: loginSecurityDB(t, tc.db), SecurityKeyring: keyring}).Handler()
			req := httptest.NewRequest(http.MethodPost, "https://panel.test/account/2fa/"+tc.action, nil)
			req.Header.Set("X-Nakpanel-CSRF", csrfMatch[1])
			req.Header.Set("Origin", "https://panel.test")
			req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: token})
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.status || strings.Contains(rec.Body.String(), "data:image/png") {
				t.Fatalf("returned status %d; expected %d and no enrollment form", rec.Code, tc.status)
			}
		})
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

	// Native form errors and success retain the HTML navigation contract.
	badForm.Set("csrf_token", csrf)
	req = httptest.NewRequest(http.MethodPost, "https://panel.test/tools-settings/reauthenticate", strings.NewReader(badForm.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "text/html")
	req.Header.Set("Origin", "https://panel.test")
	req.Header.Set("Referer", "https://panel.test/account/2fa")
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") || !strings.Contains(rec.Body.String(), "Enter your account password") {
		t.Fatalf("native reauth error status=%d content=%s", rec.Code, rec.Header().Get("Content-Type"))
	}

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

func TestTwoFactorEnrollmentTransitionsPostgres(t *testing.T) {
	dsn := os.Getenv("NAKPANEL_OPERATIONS_TEST_DSN")
	if dsn == "" {
		t.Skip("local PostgreSQL DSN not configured")
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(cfg.Host, "/") && cfg.Host != "localhost" && cfg.Host != "127.0.0.1" && cfg.Host != "::1" {
		t.Skip("local PostgreSQL required")
	}
	db := stdlib.OpenDB(*cfg)
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx := context.Background()
	_, err = db.Exec(`
CREATE TEMP TABLE user_totp(user_id bigint PRIMARY KEY,secret_envelope jsonb NOT NULL,confirmed_at timestamptz,last_used_step bigint NOT NULL DEFAULT 0,updated_at timestamptz DEFAULT now());
CREATE TEMP TABLE user_recovery_codes(id bigserial PRIMARY KEY,user_id bigint NOT NULL,code_hash text NOT NULL,used_at timestamptz);
CREATE TEMP TABLE sessions(user_id bigint,token_hash text);
CREATE TEMP TABLE login_challenges(user_id bigint,token_hash text,expires_at timestamptz DEFAULT now()+interval '1 minute',attempts int DEFAULT 0);
INSERT INTO sessions VALUES (1,'current'),(1,'second'),(2,'different');
INSERT INTO login_challenges(user_id,token_hash) VALUES (1,'old'),(2,'different');`)
	if err != nil {
		t.Fatal(err)
	}
	keyring, err := serveradmin.NewKeyring(1, map[int][]byte{1: make([]byte, 32)})
	if err != nil {
		t.Fatal(err)
	}
	s := Server{securityDB: db, securityKeyring: keyring}
	start := func() userTOTPRecord {
		secret, err := auth.GenerateTOTPSecret()
		if err != nil {
			t.Fatal(err)
		}
		if err := s.upsertProvisionalTOTP(ctx, 1, secret); err != nil {
			t.Fatal(err)
		}
		rec, ok, err := s.getUserTOTP(ctx, 1)
		if err != nil || !ok || rec.Confirmed {
			t.Fatalf("pending factor: exists=%t confirmed=%t err=%v", ok, rec.Confirmed, err)
		}
		return rec
	}
	count := func(query string, want int) {
		t.Helper()
		var n int
		if err := db.QueryRow(query).Scan(&n); err != nil || n != want {
			t.Fatalf("row count %d want %d: %v", n, want, err)
		}
	}
	earlier, pending := start(), start()
	if _, err := s.replaceRecoveryCodes(ctx, 1, 10, earlier, "current"); !errors.Is(err, errTOTPStateChanged) {
		t.Fatalf("replaced setup result %v", err)
	}
	// A recovery-code persistence failure rolls back enrollment and session revocation.
	if _, err := db.Exec(`ALTER TABLE pg_temp.user_recovery_codes ADD CHECK (user_id<>1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.replaceRecoveryCodes(ctx, 1, 11, pending, "current"); err == nil {
		t.Fatal("expected code persistence failure")
	}
	count("SELECT count(*) FROM pg_temp.user_totp WHERE confirmed_at IS NULL", 1)
	count("SELECT count(*) FROM pg_temp.sessions", 3)
	count("SELECT count(*) FROM pg_temp.login_challenges", 2)
	if _, err := db.Exec(`ALTER TABLE pg_temp.user_recovery_codes DROP CONSTRAINT user_recovery_codes_user_id_check`); err != nil {
		t.Fatal(err)
	}
	codes, err := s.replaceRecoveryCodes(ctx, 1, 11, pending, "current")
	if err != nil || len(codes) != auth.RecoveryCodeCount {
		t.Fatalf("activate %v", err)
	}
	count("SELECT count(*) FROM pg_temp.sessions WHERE token_hash IN ('current','different')", 2)
	count("SELECT count(*) FROM pg_temp.sessions WHERE token_hash='second'", 0)
	count("SELECT count(*) FROM pg_temp.login_challenges WHERE user_id=1", 0)
	count("SELECT count(*) FROM pg_temp.login_challenges WHERE user_id=2", 1)
	if err := s.upsertProvisionalTOTP(ctx, 1, []byte("unused")); !errors.Is(err, errTOTPStateChanged) {
		t.Fatalf("confirmed enrollment overwrite: %v", err)
	}
	enabled, _, err := s.getUserTOTP(ctx, 1)
	if err != nil || !enabled.Confirmed {
		t.Fatal("confirmed enrollment missing")
	}
	if _, err := s.replaceRecoveryCodes(ctx, 1, 11, enabled, ""); !errors.Is(err, errTOTPStateChanged) {
		t.Fatalf("reusing same step: %v", err)
	}
	challenge := loginChallenge{UserID: 1, TokenHash: "new"}
	secret, err := s.openTOTPSecret(enabled, 1)
	if err != nil {
		t.Fatal(err)
	}
	code := auth.TOTPCode(secret, auth.TOTPStep(time.Now()))
	if _, err := s.verifyLoginChallenge(ctx, challenge, code, ""); !errors.Is(err, errTOTPStateChanged) {
		t.Fatalf("missing challenge %v", err)
	}
	count("SELECT count(*) FROM pg_temp.user_totp WHERE last_used_step=11", 1)
	if _, err := db.Exec(`INSERT INTO pg_temp.login_challenges(user_id,token_hash) VALUES(1,'new')`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.verifyLoginChallenge(ctx, challenge, code, ""); err != nil {
		t.Fatalf("TOTP sign-in: %v", err)
	}
	count("SELECT count(*) FROM pg_temp.login_challenges WHERE token_hash='new'", 0)
	if _, err := s.verifyLoginChallenge(ctx, challenge, "", codes[0]); !errors.Is(err, errTOTPStateChanged) {
		t.Fatalf("recovery code without live challenge %v", err)
	}
	count("SELECT count(*) FROM pg_temp.user_recovery_codes WHERE used_at IS NOT NULL", 0)
	if _, err := db.Exec(`INSERT INTO pg_temp.login_challenges(user_id,token_hash) VALUES(1,'new')`); err != nil {
		t.Fatal(err)
	}
	if remaining, err := s.verifyLoginChallenge(ctx, challenge, "", codes[1]); err != nil || remaining != len(codes)-1 {
		t.Fatalf("recovery sign-in remaining=%d err=%v", remaining, err)
	}
	if err := s.deleteTOTP(ctx, 1, enabled, "current", 0, "not-a-code"); !errors.Is(err, errTOTPProofRequired) {
		t.Fatalf("expected missing proof: %v", err)
	}
	count("SELECT count(*) FROM pg_temp.user_totp", 1)
	if err := s.deleteTOTP(ctx, 1, enabled, "current", 0, codes[0]); err != nil {
		t.Fatal(err)
	}
	count("SELECT count(*) FROM pg_temp.user_totp", 0)
	count("SELECT count(*) FROM pg_temp.user_recovery_codes", 0)
}
