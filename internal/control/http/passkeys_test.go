package panelhttp

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/operator"
	"github.com/nakroteck/nakpanel/internal/control/serveradmin"
	"github.com/nakroteck/nakpanel/internal/control/store"
)

func TestPasskeyOriginAndLoginCSRF(t *testing.T) {
	db := loginSecurityDB(t, loginSecurityConnector{})
	for _, origin := range []string{"", "http://panel.test", "https://127.0.0.1:7443", "https://panel.test/path", "https://panel.test?query", "https://foo@panel.test", "https://panel.test:99999", "https://co.uk", "https://panel.test#test"} {
		if newPasskeyService(origin, db) != nil {
			t.Errorf("accepted invalid origin %q", origin)
		}
	}
	const origin = "https://panel.test:7443"
	s := NewServer(nil, nil, ServerOptions{SecurityDB: db, PasskeyOrigin: origin})
	handler := s.Handler()
	for _, base := range []string{origin, "https://panel.test", "https://sub.panel.test:7443", "http://panel.test:7443"} {
		r := httptest.NewRequest("GET", base+"/login", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, r)
		if strings.Contains(rec.Body.String(), "Sign in with a passkey") != (base == origin) {
			t.Fatalf("unexpected passkey option for %s", base)
		}
	}
	for _, path := range []string{"/login/passkey/begin", "/login/passkey/finish"} {
		for _, tester := range []struct{ cookie, token, origin string }{
			{"", "", origin}, {"correct", "", origin}, {"correct", passkeyToken("wrong"), origin}, {"correct", passkeyToken("correct"), "https://other.test"},
		} {
			r := httptest.NewRequest("POST", origin+path, nil)
			r.Header.Set("Origin", tester.origin)
			r.Header.Set("X-Nakpanel-CSRF", tester.token)
			r.AddCookie(&http.Cookie{Name: passkeyBrowserCookie, Value: tester.cookie})
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, r)
			if rec.Code != 403 {
				t.Errorf("%s invalid CSRF/origin status=%d", path, rec.Code)
			}
		}
	}
}

// Only local PostgreSQL and private temporary relations are permitted. The
// production migration runs unmodified in pg_temp, on one dedicated connection.
func passkeyFixture(t *testing.T) (*Server, *sql.DB) {
	t.Helper()
	dsn := os.Getenv("NAKPANEL_OPERATIONS_TEST_DSN")
	if dsn == "" {
		t.Skip("set NAKPANEL_OPERATIONS_TEST_DSN to a disposable local database")
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(cfg.Host, "/") && cfg.Host != "127.0.0.1" && cfg.Host != "::1" && cfg.Host != "localhost" {
		t.Skip("local PostgreSQL required")
	}
	cfg.RuntimeParams["search_path"] = "pg_temp"
	db := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`
 CREATE TEMP TABLE users(id BIGINT PRIMARY KEY,email TEXT,role TEXT,password_hash TEXT, login_disabled BOOLEAN DEFAULT false,created_at TIMESTAMPTZ DEFAULT now(),updated_at TIMESTAMPTZ DEFAULT now());
 CREATE TEMP TABLE customers(login_user_id BIGINT,status TEXT,reseller_id bigint);
 CREATE TEMP TABLE reseller_accounts(id BIGINT,login_user_id BIGINT,status TEXT,panel_brand text,panel_theme text);
 CREATE TEMP TABLE reseller_subscriptions(reseller_id BIGINT,status TEXT);
 CREATE TEMP TABLE sessions(id BIGSERIAL PRIMARY KEY,user_id BIGINT,token_hash TEXT UNIQUE,ip_address TEXT,user_agent TEXT,created_at TIMESTAMPTZ DEFAULT now(),expires_at TIMESTAMPTZ,authenticated_at TIMESTAMPTZ DEFAULT now(),last_seen_at TIMESTAMPTZ DEFAULT now(),revoked_at TIMESTAMPTZ,revoked_reason TEXT);
 CREATE TEMP TABLE login_attempts(email TEXT,ip_address TEXT,stage TEXT CHECK(stage IN ('password','totp','recovery')),succeeded BOOLEAN,attempted_at TIMESTAMPTZ DEFAULT now());
 CREATE TEMP TABLE login_challenges(user_id BIGINT,token_hash TEXT,expires_at TIMESTAMPTZ DEFAULT now()+interval '5 minutes',attempts INT DEFAULT 0,ip_address TEXT,user_agent TEXT);
 CREATE TEMP TABLE audit_events(actor_label TEXT,action TEXT,target_type TEXT,target_id BIGINT,metadata JSONB);
 CREATE TEMP TABLE user_totp(user_id BIGINT PRIMARY KEY,secret_envelope JSONB,confirmed_at TIMESTAMPTZ,last_used_step BIGINT DEFAULT 0,updated_at TIMESTAMPTZ);
 CREATE TEMP TABLE user_recovery_codes(user_id BIGINT,used_at TIMESTAMPTZ);
 CREATE TEMP TABLE security_settings(id BOOLEAN, require_totp_admin BOOLEAN);
 CREATE TEMP TABLE notifications(id BIGSERIAL, recipient_user_id BIGINT,kind TEXT,severity TEXT,title TEXT,body TEXT,dedupe_key TEXT,resolved_at TIMESTAMPTZ,updated_at TIMESTAMPTZ);
 CREATE UNIQUE INDEX test_notification ON notifications(dedupe_key) WHERE resolved_at IS NULL;
 INSERT INTO users(id,email,role) VALUES(41,'client@example.test','client'),(42,'other@example.test','admin');
 INSERT INTO customers VALUES(41,'active');
 INSERT INTO sessions(user_id,token_hash,ip_address,user_agent,expires_at) VALUES
 (42,'foreign','127.0.0.1','Other',now()+interval '1 day'),(41,'second','127.0.0.1','Safari/',now()+interval '1 day');`)
	if err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../../../migrations/20261219000085_account_security.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, _, _ := strings.Cut(string(migration), "-- +goose Down")
	if _, err = db.Exec(up); err != nil {
		t.Fatal(err)
	}
	hash, err := auth.HashPassword("demo-passkey-test", auth.DefaultPasswordParams)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("UPDATE users SET password_hash=$1", hash); err != nil {
		t.Fatal(err)
	}
	users := store.NewAuthStore(store.New(db))
	ring, err := serveradmin.NewKeyring(1, map[int][]byte{1: make([]byte, 32)})
	if err != nil {
		t.Fatal(err)
	}
	return NewServer(users, auth.NewSessionManager(users, auth.SessionOptions{}), ServerOptions{SecurityDB: db, SecurityKeyring: ring, PasskeyOrigin: "https://panel.test"}), db
}

func TestPasskeyAccountIsolationPostgres(t *testing.T) {
	s, db := passkeyFixture(t)
	h := s.Handler()
	c := login(t, h, "client@example.test", "demo-passkey-test")
	post := func(path, body string, want int) {
		t.Helper()
		req := httptest.NewRequest("POST", "https://panel.test"+path, strings.NewReader(body))
		req.Header.Set("Origin", "https://panel.test")
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(c)
		req.Header.Set("X-Nakpanel-CSRF", csrfToken(req))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s status=%d want %d: %.200s", path, rec.Code, want, rec.Body.String())
		}
	}
	post("/account/passkeys/begin", "label=demo", 428)
	post("/account/sessions/revoke", "id=others", 428)
	post("/account/passkeys/remove", "id=1", 428)
	post("/account/passkeys/rename", "id=1&label=Phone", 428)
	post("/tools-settings/reauthenticate", "password=demo-passkey-test", 200)
	post("/account/passkeys/begin", "label=demo", 200)
	post("/account/passkeys/finish", "invalid", 400)
	post("/account/passkeys/finish", "invalid", 409)
	post("/account/passkeys/begin", "label=demo", 200)
	if _, err := db.Exec("UPDATE passkey_ceremonies SET expires_at=now()-interval '1 second'"); err != nil {
		t.Fatal(err)
	}
	post("/account/passkeys/finish", "invalid", 409)
	post("/account/sessions/revoke", "id=1", 404)
	post("/account/sessions/revoke", "id=3", 404)
	post("/account/sessions/revoke", "id=2", 303)
	_, err := db.Exec(`INSERT INTO passkey_accounts VALUES(42,decode(repeat('11',32),'hex'));
 INSERT INTO passkeys(user_id,credential_id,credential,label) VALUES(42,'k','{}','Other'),(41,'j','{}','My key');
 INSERT INTO login_challenges(user_id,token_hash) VALUES(41,'abc'),(42,'def');
 INSERT INTO user_totp(user_id,secret_envelope,confirmed_at) VALUES(41,'{}',now());`)
	if err != nil {
		t.Fatal(err)
	}
	post("/account/passkeys/rename", "id=1&label=Phone", 404)
	post("/account/passkeys/rename", "id=2&label=%20", 400)
	post("/account/passkeys/rename", "id=2&label=laptop%0Adevice", 400)
	post("/account/passkeys/rename", "id=2&label="+strings.Repeat("a", 65), 400)
	post("/account/passkeys/rename", "id=2&label=Work+phone", 303)
	var renamed string
	if err := db.QueryRow("SELECT label FROM passkeys WHERE id=2 AND user_id=41").Scan(&renamed); err != nil || renamed != "Work phone" {
		t.Fatalf("renamed label %q, err %v", renamed, err)
	}
	post("/account/passkeys/remove", "id=1", 404)
	post("/account/sessions/revoke", "id=others", 303)
	op, err := operator.New(db, operator.Options{ActorLabel: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if err = op.RemovePasskeys(context.Background(), "client@example.test"); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		"SELECT count(*) FROM passkeys WHERE user_id=42",
		"SELECT count(*) FROM login_challenges WHERE user_id=42",
		"SELECT count(*) FROM sessions WHERE user_id=42",
		"SELECT count(*) FROM user_totp WHERE user_id=41",
		"SELECT count(*) FROM users WHERE id=41 AND role='client'",
		"SELECT count(*) FROM audit_events WHERE action='user.passkeys_removed'",
		"SELECT count(*) FROM sessions",
		"SELECT count(*) FROM passkeys",
		"SELECT count(*) FROM login_challenges",
	} {
		var n int
		if err = db.QueryRow(query).Scan(&n); err != nil || n != 1 {
			t.Fatalf("%s = %d, %v", query, n, err)
		}
	}
}

func TestPasskeyThrottlePostgres(t *testing.T) {
	s, db := passkeyFixture(t)
	if _, err := db.Exec(`INSERT INTO login_attempts(email,ip_address,stage,succeeded)
 SELECT '', '192.0.2.1', 'passkey', false FROM generate_series(1,20)`); err != nil {
		t.Fatal(err)
	}
	if s.loginThrottled(context.Background(), "", "127.0.0.1") {
		t.Fatal("anonymous attempts affected unrelated addresses")
	}
	for _, path := range []string{"/login/passkey/begin", "/login/passkey/finish"} {
		req := httptest.NewRequest("POST", "https://panel.test"+path, nil)
		req.RemoteAddr = "192.0.2.1:443"
		req.AddCookie(&http.Cookie{Name: passkeyBrowserCookie, Value: "browser"})
		req.Header.Set("X-Nakpanel-CSRF", passkeyToken("browser"))
		req.Header.Set("Origin", "https://panel.test")
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != 429 {
			t.Errorf("passkey throttle status %d", rec.Code)
		}
	}
}

func TestPasskeyVirtualBrowserPostgres(t *testing.T) {
	for _, mode := range []string{"passwordless", "totp"} {
		t.Run(mode, func(t *testing.T) { runPasskeyBrowser(t, mode == "totp") })
	}
}

func runPasskeyBrowser(t *testing.T, withTOTP bool) {
	if os.Getenv("NAKPANEL_PASSKEY_BROWSER") != "1" {
		t.Skip("set NAKPANEL_PASSKEY_BROWSER=1 to run Playwright")
	}
	s, db := passkeyFixture(t)
	token, _, err := s.sessions.Create(context.Background(), 41, auth.SessionMeta{IPAddress: "127.0.0.1", UserAgent: "Chrome/"})
	if err != nil {
		t.Fatal(err)
	}
	secret, err := auth.GenerateTOTPSecret()
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := s.securityKeyring.Seal(secret, totpAAD(41))
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	if withTOTP {
		if _, err = db.Exec("INSERT INTO user_totp(user_id,secret_envelope,confirmed_at) VALUES(41,$1,now())", string(sealed)); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /dashboard", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/account/2fa", 303) })
	mux.Handle("/", s.Handler())
	server := httptest.NewUnstartedServer(mux)
	base := "https://localhost:" + strings.Split(server.Listener.Addr().String(), ":")[1]
	s.passkeys = newPasskeyService(base, db)
	if s.passkeys == nil {
		t.Fatal("localhost passkey origin rejected")
	}
	server.StartTLS()
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "passkeys_browser_acceptance.cjs")
	env := url.Values{"url": {base}, "session": {token}, "totp": {auth.TOTPCode(secret, auth.TOTPStep(time.Now()))}}
	if !withTOTP {
		env.Del("totp")
	}
	cmd.Stdin = strings.NewReader(env.Encode())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("browser: %v\n%s", err, out)
	} else {
		t.Log(string(out))
	}
	for _, action := range []string{"auth.passkey_added", "auth.passkey_renamed", "auth.passkey_verified", "auth.login_succeeded", "auth.passkey_removed", "auth.other_sessions_revoked", "auth.login_failed"} {
		var ok bool
		if err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM audit_events WHERE action=$1)", action).Scan(&ok); err != nil || !ok {
			t.Errorf("missing audit event %s: %v", action, err)
		}
	}
}

func TestPasskeyLoginTabsKeepBrowserToken(t *testing.T) {
	s := NewServer(nil, nil, ServerOptions{SecurityDB: loginSecurityDB(t, loginSecurityConnector{}), PasskeyOrigin: "https://panel.test"})
	r := httptest.NewRequest("GET", "https://panel.test/login", nil)
	w := httptest.NewRecorder()
	first := s.loginPasskeyToken(w, r)
	if first == "" {
		t.Fatal("missing first token")
	}
	r.AddCookie(w.Result().Cookies()[0])
	if second := s.loginPasskeyToken(httptest.NewRecorder(), r); second != first {
		t.Fatal("new tab rotated login token")
	}
}
