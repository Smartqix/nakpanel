package panelhttp

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/nakroteck/nakpanel/internal/control/auth"
	"golang.org/x/net/publicsuffix"
)

const (
	passkeyBrowserCookie = "__Host-nakpanel-passkey"
	maxAccountPasskeys   = 10
)

type passkeyService struct {
	*webauthn.WebAuthn
	origin string
}

func newPasskeyService(origin string, db *sql.DB) *passkeyService {
	if db == nil || origin == "" {
		return nil
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(origin, "#") {
		return nil
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || strings.HasSuffix(host, ".") || net.ParseIP(host) != nil || strings.HasSuffix(u.Host, ":") {
		return nil
	}
	if host != "localhost" {
		if _, err = publicsuffix.EffectiveTLDPlusOne(host); err != nil {
			return nil
		}
	}
	canonical := "https://" + host
	if port := u.Port(); port != "" {
		p, err := strconv.ParseUint(port, 10, 16)
		if err != nil || p == 0 {
			return nil
		}
		if p != 443 {
			canonical += ":" + strconv.Itoa(int(p))
		}
	}
	wa, err := webauthn.New(&webauthn.Config{
		RPDisplayName: "Nakpanel", RPID: host, RPOrigins: []string{canonical},
		AuthenticatorSelection: protocol.AuthenticatorSelection{UserVerification: protocol.VerificationRequired},
	})
	if err != nil {
		return nil
	}
	return &passkeyService{wa, canonical}
}

func (s *Server) passkeyOrigin(r *http.Request) bool {
	return s.passkeys != nil && r.TLS != nil && strings.EqualFold("https://"+r.Host, s.passkeys.origin) &&
		(r.Method == http.MethodGet || r.Header.Get("Origin") == s.passkeys.origin)
}

func passkeyToken(browser string) string { return auth.TokenHash("nakpanel-passkey-csrf:" + browser) }

func (s *Server) loginPasskeyToken(w http.ResponseWriter, r *http.Request) string {
	if !s.passkeyOrigin(r) {
		return ""
	}
	// Opening a second login tab must not invalidate the first tab's CSRF token.
	var token string
	if c, err := r.Cookie(passkeyBrowserCookie); err == nil {
		if decoded, err := base64.RawURLEncoding.Strict().DecodeString(c.Value); err == nil && len(decoded) == 32 {
			token = c.Value
		}
	}
	if token == "" {
		var raw [32]byte
		rand.Read(raw[:])
		token = base64.RawURLEncoding.EncodeToString(raw[:])
	}
	http.SetCookie(w, &http.Cookie{Name: passkeyBrowserCookie, Value: token, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: 900})
	return passkeyToken(token)
}

// Use an opaque, stable handle independent of account names and numeric IDs.
type passkeyUser struct {
	id          int64
	email       string
	handle      []byte
	credentials webauthn.Credentials
}

func (u *passkeyUser) WebAuthnID() []byte                         { return u.handle }
func (u *passkeyUser) WebAuthnName() string                       { return u.email }
func (u *passkeyUser) WebAuthnDisplayName() string                { return u.email }
func (u *passkeyUser) WebAuthnCredentials() []webauthn.Credential { return u.credentials }

func (s *Server) registrationUser(ctx context.Context, user auth.SessionUser, create bool) (*passkeyUser, error) {
	u := &passkeyUser{id: user.ID, email: user.Email}
	if create {
		var handle [32]byte
		rand.Read(handle[:])
		if _, err := s.securityDB.ExecContext(ctx, `INSERT INTO passkey_accounts(user_id,handle) VALUES ($1,$2) ON CONFLICT(user_id) DO NOTHING`, user.ID, handle[:]); err != nil {
			return nil, err
		}
	}
	if err := s.securityDB.QueryRowContext(ctx, `SELECT handle FROM passkey_accounts WHERE user_id=$1`, user.ID).Scan(&u.handle); err != nil {
		return nil, err
	}
	rows, err := s.securityDB.QueryContext(ctx, `SELECT credential FROM passkeys WHERE user_id=$1`, user.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var cred webauthn.Credential
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &cred); err != nil {
			return nil, err
		}
		u.credentials = append(u.credentials, cred)
	}
	return u, rows.Err()
}

// Registration binds to the signed-in session. Discoverable login binds to a
// distinct, short-lived host cookie, even if an expired session still exists.
func ceremonyBinding(r *http.Request, userID int64) string {
	if userID > 0 {
		return auth.TokenHash("enroll:" + csrfToken(r))
	}
	cookie, err := r.Cookie(passkeyBrowserCookie)
	if err != nil {
		return ""
	}
	return auth.TokenHash("login:" + cookie.Value)
}

func (s *Server) beginCeremony(w http.ResponseWriter, r *http.Request, userID int64, label string, options any, data *webauthn.SessionData) {
	payload, err := json.Marshal(data)
	if err != nil {
		writeSPAError(w, 500, "Could not prepare the passkey request.")
		return
	}
	ctx := r.Context()
	_, _ = s.securityDB.ExecContext(ctx, `DELETE FROM passkey_ceremonies WHERE expires_at<=now()`)
	result, err := s.securityDB.ExecContext(ctx, `INSERT INTO passkey_ceremonies(binding,user_id,label,data,address)
 SELECT $1,NULLIF($2::bigint,0),$3,$4::jsonb,$5
 WHERE $2::bigint<>0 OR (SELECT count(*) FROM passkey_ceremonies WHERE address=$5 AND user_id IS NULL)<40
 ON CONFLICT(binding) DO UPDATE SET expires_at=EXCLUDED.expires_at,label=EXCLUDED.label,data=EXCLUDED.data,address=EXCLUDED.address`, ceremonyBinding(r, userID), userID, label, string(payload), clientIP(r))
	if err != nil {
		writeSPAError(w, 503, "Could not start passkey verification.")
		return
	}
	if n, _ := result.RowsAffected(); n != 1 {
		writeSPAError(w, 429, "Too many pending passkey requests. Wait two minutes and try again.")
		return
	}
	writeSPAJSON(w, http.StatusOK, options)
}

func (s *Server) takeCeremony(r *http.Request, userID int64) (data webauthn.SessionData, label string, err error) {
	var payload []byte
	err = s.securityDB.QueryRowContext(r.Context(), `DELETE FROM passkey_ceremonies
 WHERE binding=$1 AND user_id IS NOT DISTINCT FROM NULLIF($2::bigint,0) AND expires_at>now()
 RETURNING data,label`, ceremonyBinding(r, userID), userID).Scan(&payload, &label)
	if err == nil {
		err = json.Unmarshal(payload, &data)
	}
	return
}

func validPasskeyLabel(label string) bool {
	return label != "" && len([]rune(label)) <= 64 && strings.IndexFunc(label, unicode.IsControl) < 0
}

func (s *Server) handlePasskeyEnrollment(w http.ResponseWriter, r *http.Request) {
	if !s.passkeyOrigin(r) {
		writeSPAError(w, 403, "Use the configured HTTPS panel address.")
		return
	}
	user, ok := s.confirmedSecurityUser(w, r)
	if !ok {
		return
	}
	begin := r.URL.Path == "/account/passkeys/begin"
	u, err := s.registrationUser(r.Context(), user, begin)
	if err != nil {
		writeSPAError(w, 503, "Could not load your passkeys.")
		return
	}
	if len(u.credentials) >= maxAccountPasskeys {
		writeSPAError(w, 409, "Remove an existing passkey before adding another.")
		return
	}
	if begin {
		label := strings.TrimSpace(r.PostFormValue("label"))
		if !validPasskeyLabel(label) {
			writeSPAError(w, 400, "Enter a passkey name of up to 64 characters.")
			return
		}
		options, data, err := s.passkeys.BeginRegistration(u, webauthn.WithRegistrationOrigin(s.passkeys.origin), webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired), webauthn.WithExclusions(u.credentials.CredentialDescriptors()))
		if err != nil {
			writeSPAError(w, 500, "Could not prepare passkey registration.")
			return
		}
		s.beginCeremony(w, r, user.ID, label, options, data)
		return
	}
	data, label, err := s.takeCeremony(r, user.ID)
	if err != nil {
		writeSPAError(w, 409, "This request expired. Add the passkey again.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	credential, err := s.passkeys.FinishRegistration(u, data, r)
	if err != nil || credential.Authenticator.CloneWarning {
		s.auditAuth(r.Context(), "auth.passkey_registration_failed", user.ID, user.Email, nil)
		writeSPAError(w, 400, "Could not verify this passkey. Try another authenticator.")
		return
	}
	if err = s.savePasskey(r, u, credential, label); err != nil {
		writeSPAError(w, 409, "Could not save this passkey. Refresh and check your registered devices.")
		return
	}
	s.auditAuth(r.Context(), "auth.passkey_added", user.ID, user.Email, nil)
	writeSPAJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) savePasskey(r *http.Request, u *passkeyUser, credential *webauthn.Credential, label string) error {
	raw, err := json.Marshal(credential)
	if err != nil {
		return err
	}
	ctx := r.Context()
	tx, err := s.securityDB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var handle []byte
	if err := tx.QueryRowContext(ctx, `SELECT handle FROM passkey_accounts WHERE user_id=$1 FOR UPDATE`, u.id).Scan(&handle); err != nil || !bytes.Equal(handle, u.handle) {
		return errors.New("account changed")
	}
	cookie, _ := r.Cookie(SessionCookieName)
	result, err := tx.ExecContext(ctx, `INSERT INTO passkeys(user_id,credential_id,credential,label)
 SELECT $1,$2,$3::jsonb,$4 WHERE (SELECT count(*) FROM passkeys WHERE user_id=$1)<$5
 AND EXISTS (SELECT 1 FROM sessions WHERE user_id=$1 AND token_hash=$6 AND expires_at>now() AND revoked_at IS NULL AND password_confirmed_at>now()-interval '10 minutes')`, u.id, credential.ID, string(raw), label, maxAccountPasskeys, auth.TokenHash(cookie.Value))
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return errors.New("registration expired")
	}
	return tx.Commit()
}

func (s *Server) handlePasskeyLogin(w http.ResponseWriter, r *http.Request) {
	if !s.passkeyOrigin(r) {
		writeSPAError(w, 403, "Use the configured HTTPS panel address.")
		return
	}
	ctx, ip := r.Context(), clientIP(r)
	if s.loginThrottled(ctx, "", ip) {
		s.auditAuth(ctx, "auth.login_locked", 0, "", map[string]any{"ip": ip, "stage": "passkey"})
		writeSPAError(w, 429, "Too many sign-in attempts. Try again later.")
		return
	}
	if r.URL.Path == "/login/passkey/begin" {
		options, data, err := s.passkeys.BeginDiscoverableLogin(webauthn.WithLoginOrigin(s.passkeys.origin), webauthn.WithUserVerification(protocol.VerificationRequired))
		if err != nil {
			writeSPAError(w, 500, "Could not prepare passkey sign-in.")
			return
		}
		s.beginCeremony(w, r, 0, "", options, data)
		return
	}
	data, _, err := s.takeCeremony(r, 0)
	if err != nil {
		s.passkeyFailure(w, r)
		return
	}
	var u passkeyUser
	var original []byte
	identify := func(id, handle []byte) (webauthn.User, error) {
		var c webauthn.Credential
		if len(handle) != 32 || len(id) == 0 || len(id) > 1023 {
			return nil, errors.New("invalid passkey")
		}
		err := s.securityDB.QueryRowContext(ctx, `SELECT a.user_id,a.handle,u.email,k.credential FROM passkeys k
  JOIN passkey_accounts a ON a.user_id=k.user_id JOIN users u ON u.id=a.user_id
  WHERE k.credential_id=$1 AND a.handle=$2`, id, handle).Scan(&u.id, &u.handle, &u.email, &original)
		if err != nil {
			return nil, err
		}
		if err = json.Unmarshal(original, &c); err != nil {
			return nil, err
		}
		u.credentials = webauthn.Credentials{c}
		return &u, nil
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	_, credential, err := s.passkeys.FinishPasskeyLogin(identify, data, r)
	if err != nil || credential.Authenticator.CloneWarning {
		s.passkeyFailure(w, r)
		return
	}
	// Attribute a request to a real account only after verifying its signature.
	email := strings.ToLower(u.email)
	user, err := s.users.FindUserByEmail(ctx, email)
	if err != nil || user.ID != u.id || !user.Role.Valid() {
		s.passkeyFailure(w, r)
		return
	}
	if s.loginThrottled(ctx, email, ip) {
		s.auditAuth(ctx, "auth.login_locked", user.ID, email, map[string]any{"ip": ip, "stage": "passkey"})
		s.alertFailedBurst(ctx, email, ip)
		writeSPAError(w, 429, "Too many sign-in attempts. Try again later.")
		return
	}
	raw, err := json.Marshal(credential)
	if err != nil {
		writeSPAError(w, 503, "Verification is unavailable.")
		return
	}
	// A removed or concurrently updated credential must not authorize a session.
	result, err := s.securityDB.ExecContext(ctx, `UPDATE passkeys SET credential=$1::jsonb, used_at=now() WHERE user_id=$2 AND credential_id=$3 AND credential=$4::jsonb`, string(raw), user.ID, credential.ID, string(original))
	if err != nil {
		writeSPAError(w, 503, "Verification is unavailable.")
		return
	}
	if n, _ := result.RowsAffected(); n != 1 {
		s.passkeyFailure(w, r)
		return
	}
	s.auditAuth(ctx, "auth.passkey_verified", user.ID, email, map[string]any{"ip": ip})
	s.completeFirstFactor(w, r, user, email, ip, r.UserAgent(), "passkey")
}

func (s *Server) passkeyFailure(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	s.recordLoginAttempt(r.Context(), "", ip, "passkey", false)
	logAuthFailure("passkey", ip)
	s.auditAuth(r.Context(), "auth.login_failed", 0, "", map[string]any{"ip": ip, "stage": "passkey"})
	writeSPAError(w, 401, "Could not verify this passkey. Try again or sign in with your password.")
}
