package panelhttp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/nakroteck/nakpanel/internal/control/operations"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/control/serveradmin"
	"github.com/nakroteck/nakpanel/internal/control/web"
	qrcode "github.com/skip2/go-qrcode"
)

// Production login hardening: a durable failure throttle, uniform timing for
// unknown accounts, TOTP second factor with single-use recovery codes, and
// journald-structured failure lines that fail2ban's nakpanel-login jail
// consumes.

const (
	loginChallengeCookieName  = "nakpanel_challenge"
	loginChallengeTTL         = 5 * time.Minute
	loginChallengeMaxAttempts = 5

	loginFailWindow     = 15 * time.Minute
	loginFailEmailLimit = 10
	loginFailIPLimit    = 20

	totpIssuer = "nakpanel"
)

var (
	dummyHashOnce  sync.Once
	dummyHashValue string
)

// dummyPasswordHash gives unknown-email logins the same argon2id cost as a
// real verification, closing the account-enumeration timing oracle.
func dummyPasswordHash() string {
	dummyHashOnce.Do(func() {
		var raw [24]byte
		_, _ = rand.Read(raw[:])
		hash, err := auth.HashPassword(base64.RawStdEncoding.EncodeToString(raw[:]), auth.DefaultPasswordParams)
		if err == nil {
			dummyHashValue = hash
		}
	})
	return dummyHashValue
}

func clientIP(r *http.Request) string {
	// Deliberately no X-Forwarded-For trust: the panel terminates TLS itself.
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return strings.TrimSpace(r.RemoteAddr)
	}
	return host
}

// logAuthFailure emits the exact line the fail2ban nakpanel-login filter
// matches; keep the format in sync with deploy/fail2ban/nakpanel-login.conf.
//
// The email is attacker-controlled, so it is sanitized rather than %q-quoted:
// %q escapes an embedded quote as \", which lets [^"]* in the filter stop
// early and makes the whole line unmatchable — a one-character jail bypass.
func logAuthFailure(email, ip string) {
	log.Printf("nakpanel-auth: login failed for %q from %s", sanitizeLogField(email), ip)
}

// sanitizeLogField reduces attacker-controlled text to a bounded set of
// characters that can never terminate or confuse the log line the fail2ban
// filter parses.
func sanitizeLogField(value string) string {
	const maxLen = 120
	var b strings.Builder
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '@' || r == '.' || r == '-' || r == '_' || r == '+':
			b.WriteRune(r)
		default:
			b.WriteByte('?')
		}
		if b.Len() >= maxLen {
			break
		}
	}
	return b.String()
}

func (s *Server) recordLoginAttempt(ctx context.Context, email, ip, stage string, succeeded bool) {
	if s.securityDB == nil {
		return
	}
	if _, err := s.securityDB.ExecContext(ctx,
		`INSERT INTO login_attempts(email, ip_address, stage, succeeded) VALUES ($1,$2,$3,$4)`,
		email, ip, stage, succeeded); err != nil {
		log.Printf("record login attempt: %v", err)
		return
	}
	// Opportunistic retention: the table is forensic, not archival.
	_, _ = s.securityDB.ExecContext(ctx,
		`DELETE FROM login_attempts WHERE attempted_at < now() - interval '24 hours'`)
}

func (s *Server) loginThrottled(ctx context.Context, email, ip string) bool {
	if s.securityDB == nil {
		return false
	}
	var emailFails, ipFails int
	err := s.securityDB.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM login_attempts WHERE $1 <> '' AND email=$1 AND NOT succeeded AND attempted_at > now() - $3::interval),
		(SELECT count(*) FROM login_attempts WHERE ip_address=$2 AND NOT succeeded AND attempted_at > now() - $3::interval)`,
		email, ip, loginFailWindow.String()).Scan(&emailFails, &ipFails)
	if err != nil {
		log.Printf("login throttle query: %v", err)
		return false
	}
	return emailFails >= loginFailEmailLimit || ipFails >= loginFailIPLimit
}

// auditAuth writes authentication audit events attributed by email label.
// Deliberately not by actor_user_id: login events exist for every account,
// and an FK reference would make user rows undeletable.
func (s *Server) auditAuth(ctx context.Context, action string, userID int64, email string, metadata map[string]any) {
	if s.securityDB == nil {
		return
	}
	if metadata == nil {
		metadata = map[string]any{}
	}
	if userID > 0 {
		metadata["user_id"] = userID
	}
	data, err := json.Marshal(metadata)
	if err != nil {
		data = []byte(`{}`)
	}
	label := strings.TrimSpace(email)
	if label == "" {
		label = "unknown"
	}
	if _, err := s.securityDB.ExecContext(ctx,
		`INSERT INTO audit_events(actor_label, action, target_type, target_id, metadata)
		 VALUES ($1, $2, 'auth', NULL, $3::jsonb)`,
		label, action, string(data)); err != nil {
		log.Printf("write auth audit event: %v", err)
	}
}

// --- security settings ----------------------------------------------------

func (s *Server) securitySettings(ctx context.Context) (requireTOTPAdmin bool) {
	if s.securityDB == nil {
		return false
	}
	_ = s.securityDB.QueryRowContext(ctx,
		`SELECT require_totp_admin FROM security_settings WHERE id`).Scan(&requireTOTPAdmin)
	return requireTOTPAdmin
}

// --- TOTP persistence ------------------------------------------------------

var errTOTPStateChanged = errors.New("two-factor state has changed")
var errTOTPProofRequired = errors.New("a current authenticator or recovery code is required")

type userTOTPRecord struct {
	envelopeJSON string
	Envelope     serveradmin.Envelope
	Confirmed    bool
	LastUsedStep int64
}

func totpAAD(userID int64) []byte {
	return []byte(fmt.Sprintf("user-totp:%d", userID))
}

func (s *Server) getUserTOTP(ctx context.Context, userID int64) (userTOTPRecord, bool, error) {
	var record userTOTPRecord
	if s.securityDB == nil {
		return record, false, errors.New("TOTP storage is unavailable")
	}
	var envelope []byte
	var confirmedAt sql.NullTime
	err := s.securityDB.QueryRowContext(ctx,
		`SELECT secret_envelope, confirmed_at, last_used_step FROM user_totp WHERE user_id=$1`,
		userID).Scan(&envelope, &confirmedAt, &record.LastUsedStep)
	if errors.Is(err, sql.ErrNoRows) {
		return record, false, nil
	}
	if err != nil {
		return record, false, err
	}
	if err := json.Unmarshal(envelope, &record.Envelope); err != nil {
		return record, false, fmt.Errorf("decode totp envelope: %w", err)
	}
	record.envelopeJSON = string(envelope)
	record.Confirmed = confirmedAt.Valid
	return record, true, nil
}

func (s *Server) openTOTPSecret(record userTOTPRecord, userID int64) ([]byte, error) {
	if s.securityKeyring == nil {
		return nil, errors.New("the secret keyring is not configured")
	}
	return s.securityKeyring.Open(record.Envelope, totpAAD(userID))
}

func (s *Server) upsertProvisionalTOTP(ctx context.Context, userID int64, secret []byte) error {
	if s.securityDB == nil || s.securityKeyring == nil {
		return errors.New("two-factor authentication requires the secret keyring")
	}
	envelope, err := s.securityKeyring.Seal(secret, totpAAD(userID))
	if err != nil {
		return err
	}
	payload, err := json.Marshal(envelope)
	if err != nil {
		return err
	}
	result, err := s.securityDB.ExecContext(ctx, `INSERT INTO user_totp(user_id, secret_envelope)
		VALUES ($1, $2::jsonb)
		ON CONFLICT (user_id) DO UPDATE SET secret_envelope=EXCLUDED.secret_envelope,
			last_used_step=0, updated_at=now() WHERE user_totp.confirmed_at IS NULL`, userID, string(payload))
	return checkTOTPChange(result, err)
}

func checkTOTPChange(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errTOTPStateChanged
	}
	return nil
}

func (s *Server) deleteTOTP(ctx context.Context, userID int64, record userTOTPRecord, sessionHash string, step int64, recoveryCode string) error {
	tx, err := s.securityDB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := checkTOTPChange(tx.ExecContext(ctx, `DELETE FROM user_totp WHERE user_id=$1 AND confirmed_at IS NOT NULL AND secret_envelope=$2::jsonb AND ($3::bigint=0 OR last_used_step<$3)`, userID, record.envelopeJSON, step)); err != nil {
		return err
	}
	if step == 0 {
		_, ok, err := consumeRecoveryCode(ctx, tx, userID, recoveryCode)
		if err != nil {
			return err
		}
		if !ok {
			return errTOTPProofRequired
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_recovery_codes WHERE user_id=$1`, userID); err != nil {
		return err
	}
	if err := revokeOtherAuth(ctx, tx, userID, sessionHash); err != nil {
		return err
	}
	return tx.Commit()
}

func revokeOtherAuth(ctx context.Context, tx *sql.Tx, userID int64, sessionHash string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id=$1 AND token_hash <> $2`, userID, sessionHash); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM login_challenges WHERE user_id=$1`, userID)
	return err
}

func (s *Server) replaceRecoveryCodes(ctx context.Context, userID, step int64, record userTOTPRecord, sessionHash string) ([]string, error) {
	codes, err := auth.GenerateRecoveryCodes(auth.RecoveryCodeCount)
	if err != nil {
		return nil, err
	}
	tx, err := s.securityDB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// Only the secret verified by this request may transition. Activation,
	// recovery codes and session revocation must succeed together.
	if err := checkTOTPChange(tx.ExecContext(ctx, `UPDATE user_totp SET confirmed_at=COALESCE(confirmed_at,now()), last_used_step=$2, updated_at=now()
		WHERE user_id=$1 AND last_used_step<$2 AND secret_envelope=$3::jsonb AND (confirmed_at IS NOT NULL)=$4`, userID, step, record.envelopeJSON, record.Confirmed)); err != nil {
		return nil, err
	}
	if !record.Confirmed {
		if err := revokeOtherAuth(ctx, tx, userID, sessionHash); err != nil {
			return nil, err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_recovery_codes WHERE user_id=$1`, userID); err != nil {
		return nil, err
	}
	for _, code := range codes {
		hash, err := auth.HashPassword(auth.NormalizeRecoveryCode(code), auth.DefaultPasswordParams)
		if err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO user_recovery_codes(user_id, code_hash) VALUES ($1,$2)`, userID, hash); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return codes, nil
}

func consumeRecoveryCode(ctx context.Context, tx *sql.Tx, userID int64, code string) (remaining int, ok bool, err error) {
	normalized := auth.NormalizeRecoveryCode(code)
	if normalized == "" {
		return 0, false, nil
	}
	rows, err := tx.QueryContext(ctx,
		`SELECT id, code_hash FROM user_recovery_codes WHERE user_id=$1 AND used_at IS NULL`, userID)
	if err != nil {
		return 0, false, err
	}
	type candidate struct {
		id   int64
		hash string
	}
	var candidates []candidate
	for rows.Next() {
		var c candidate
		if err := rows.Scan(&c.id, &c.hash); err != nil {
			rows.Close()
			return 0, false, err
		}
		candidates = append(candidates, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, false, err
	}
	for _, c := range candidates {
		match, verifyErr := auth.VerifyPassword(normalized, c.hash)
		if verifyErr != nil || !match {
			continue
		}
		result, err := tx.ExecContext(ctx,
			`UPDATE user_recovery_codes SET used_at=now() WHERE id=$1 AND used_at IS NULL`, c.id)
		if err != nil {
			return 0, false, err
		}
		if affected, _ := result.RowsAffected(); affected != 1 {
			continue // raced another consumer; the code counts as used
		}
		return len(candidates) - 1, true, nil
	}
	return len(candidates), false, nil
}

func (s *Server) countRecoveryCodes(ctx context.Context, userID int64) int {
	if s.securityDB == nil {
		return 0
	}
	var count int
	_ = s.securityDB.QueryRowContext(ctx,
		`SELECT count(*) FROM user_recovery_codes WHERE user_id=$1 AND used_at IS NULL`, userID).Scan(&count)
	return count
}

// --- login challenges ------------------------------------------------------

func challengeCSRFToken(cookieValue string) string {
	// A distinct derivation prefix so a challenge token can never forge a
	// session CSRF token or vice versa.
	sum := sha256.Sum256([]byte("nakpanel-csrf-2fa-v1:" + cookieValue))
	return hex.EncodeToString(sum[:])
}

func (s *Server) createLoginChallenge(ctx context.Context, userID int64, ip, userAgent string) (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw[:])
	if len(userAgent) > 256 {
		userAgent = userAgent[:256]
	}
	if _, err := s.securityDB.ExecContext(ctx,
		`INSERT INTO login_challenges(token_hash, user_id, expires_at, ip_address, user_agent)
		 VALUES ($1,$2,now() + $3::interval,$4,$5)`,
		auth.TokenHash(token), userID, loginChallengeTTL.String(), ip, userAgent); err != nil {
		return "", err
	}
	_, _ = s.securityDB.ExecContext(ctx, `DELETE FROM login_challenges WHERE expires_at < now()`)
	return token, nil
}

type loginChallenge struct {
	TokenHash string
	UserID    int64
	Attempts  int
	IPAddress string
	UserAgent string
}

func (s *Server) readLoginChallenge(w http.ResponseWriter, r *http.Request, increment bool) (loginChallenge, bool) {
	var challenge loginChallenge
	cookie, err := r.Cookie(loginChallengeCookieName)
	if err != nil || cookie.Value == "" {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return challenge, false
	}
	if s.securityDB == nil {
		http.Error(w, "Verification is unavailable", http.StatusServiceUnavailable)
		return challenge, false
	}
	challenge.TokenHash = auth.TokenHash(cookie.Value)
	query := `SELECT user_id,attempts,ip_address,user_agent FROM login_challenges WHERE token_hash=$1 AND expires_at>now()`
	if increment {
		query = `UPDATE login_challenges SET attempts=attempts+1 WHERE token_hash=$1 AND expires_at>now() RETURNING user_id,attempts,ip_address,user_agent`
	}
	err = s.securityDB.QueryRowContext(r.Context(), query, challenge.TokenHash).Scan(&challenge.UserID, &challenge.Attempts, &challenge.IPAddress, &challenge.UserAgent)
	if errors.Is(err, sql.ErrNoRows) {
		restartSignIn(w, r, "Your verification step expired. Sign in again.")
		return challenge, false
	}
	if err != nil {
		http.Error(w, "Verification is unavailable", http.StatusServiceUnavailable)
		return challenge, false
	}
	return challenge, true
}

func setChallengeCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     loginChallengeCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(loginChallengeTTL.Seconds()),
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func clearChallengeCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     loginChallengeCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

// --- login alerts ----------------------------------------------------------

func (s *Server) insertLoginNotification(ctx context.Context, kind, severity, title, body, dedupeKey string, recipientUserID int64) {
	tx, err := s.securityDB.BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer func() { _ = tx.Rollback() }()
	var notificationID int64
	if err := tx.QueryRowContext(ctx, `INSERT INTO notifications(recipient_user_id,kind,severity,title,body,dedupe_key)
		VALUES (NULLIF($1,0),$2,$3,$4,$5,$6)
		ON CONFLICT (dedupe_key) WHERE resolved_at IS NULL
		DO UPDATE SET body=EXCLUDED.body, updated_at=now()
		RETURNING id`, recipientUserID, kind, severity, title, body, dedupeKey).Scan(&notificationID); err != nil {
		log.Printf("insert %s notification: %v", kind, err)
		return
	}
	if err := operations.EnqueueNotificationTx(ctx, tx, notificationID); err != nil {
		log.Printf("queue login notification failed")
		return
	}
	_ = tx.Commit()
}

// alertNewDevice notifies the account owner when
// a session is minted from an IP the account has not used in 90 days.
func (s *Server) alertNewDevice(ctx context.Context, userID int64, email, ip, tokenHash string) {
	if s.securityDB == nil || ip == "" {
		return
	}
	var known bool
	err := s.securityDB.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM sessions WHERE user_id=$1 AND ip_address=$2 AND token_hash <> $3
		AND created_at > now() - interval '90 days')`, userID, ip, tokenHash).Scan(&known)
	if err != nil || known {
		return
	}
	title := "New sign-in address"
	body := fmt.Sprintf("Account %s signed in from %s, an address it has not used in the last 90 days.", email, ip)
	dedupe := fmt.Sprintf("login_new_device:%d:%s", userID, ip)
	s.insertLoginNotification(ctx, "login_new_device", "info", title, body, dedupe, userID)
}

// alertFailedBurst notifies ops once per hour bucket when the throttle trips.
func (s *Server) alertFailedBurst(ctx context.Context, email, ip string) {
	if s.securityDB == nil {
		return
	}
	title := "Login failure burst"
	body := fmt.Sprintf("Repeated failed logins for %s (latest from %s); further attempts are being throttled.", email, ip)
	dedupe := fmt.Sprintf("login_failed_burst:%s:%s", email, time.Now().UTC().Format("2006-01-02-15"))
	s.insertLoginNotification(ctx, "login_failed_burst", "warning", title, body, dedupe, 0)
}

// --- login flow ------------------------------------------------------------

func (s *Server) loginFailure(w http.ResponseWriter, r *http.Request, email, ip, stage string) {
	s.recordLoginAttempt(r.Context(), email, ip, stage, false)
	logAuthFailure(email, ip)
	s.auditAuth(r.Context(), "auth.login_failed", 0, email, map[string]any{"ip": ip, "stage": stage})
	s.renderSignInError(w, r, http.StatusUnauthorized, email, signInFailedMessage)
}

// The same words cover an unknown address, a wrong password and a suspended
// account, so the page never reveals which accounts exist.
const signInFailedMessage = "That email and password do not match an active account. Check both and try again."

// renderSignInError answers a failed sign-in with the form itself, keeping the
// email address so only the password has to be typed again.
func (s *Server) renderSignInError(w http.ResponseWriter, r *http.Request, status int, email, message string) {
	if wantsJSONError(r) {
		writeSPAError(w, status, message)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	renderErrorPage(w, r, status, web.LoginPage(web.SignInView{PasskeyToken: s.loginPasskeyToken(w, r), Email: email, Error: message}))
}

// restartSignIn returns to the sign-in page and says why the second step ended.
func restartSignIn(w http.ResponseWriter, r *http.Request, message string) {
	clearChallengeCookie(w)
	setFormError(w, message)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid login form", http.StatusBadRequest)
		return
	}

	email := strings.ToLower(strings.TrimSpace(r.Form.Get("email")))
	password := r.Form.Get("password")
	ip := clientIP(r)
	userAgent := r.UserAgent()

	if s.loginThrottled(r.Context(), email, ip) {
		// Deliberately no recordLoginAttempt here: writing another failure row
		// for a request that was never evaluated would keep sliding the
		// window forward, so one request per minute could hold an account
		// locked out forever. The lockout must be able to expire.
		logAuthFailure(email, ip)
		s.auditAuth(r.Context(), "auth.login_locked", 0, email, map[string]any{"ip": ip})
		s.alertFailedBurst(r.Context(), email, ip)
		minutes := int(loginFailWindow / time.Minute)
		w.Header().Set("Retry-After", strconv.Itoa(int(loginFailWindow/time.Second)))
		s.renderSignInError(w, r, http.StatusTooManyRequests, email,
			fmt.Sprintf("Too many failed sign-ins. Wait %d minutes, then try again. The wait applies even with the right password.", minutes))
		return
	}

	user, err := s.users.FindUserByEmail(r.Context(), email)
	if err != nil {
		// Same argon2id cost as a real verification.
		if dummy := dummyPasswordHash(); dummy != "" {
			_, _ = auth.VerifyPassword(password, dummy)
		}
		s.loginFailure(w, r, email, ip, "password")
		return
	}
	if !user.Role.Valid() {
		http.Error(w, "Invalid account role", http.StatusInternalServerError)
		return
	}

	ok, err := auth.VerifyPassword(password, user.PasswordHash)
	if err != nil || !ok {
		s.loginFailure(w, r, email, ip, "password")
		return
	}
	s.completeFirstFactor(w, r, user, email, ip, userAgent, "password")
}

func (s *Server) completeFirstFactor(w http.ResponseWriter, r *http.Request, user auth.User, email, ip, userAgent, stage string) {
	s.recordLoginAttempt(r.Context(), email, ip, stage, true)

	record, exists, err := s.getUserTOTP(r.Context(), user.ID)
	if err != nil {
		log.Printf("load totp state: %v", err)
		http.Error(w, "Verification is unavailable", http.StatusServiceUnavailable)
		return
	}
	if exists && record.Confirmed {
		token, err := s.createLoginChallenge(r.Context(), user.ID, ip, userAgent)
		if err != nil {
			http.Error(w, "Could not start the verification step", http.StatusInternalServerError)
			return
		}
		setChallengeCookie(w, token)
		loginRedirect(w, r, "/login/2fa")
		return
	}

	s.finishLogin(w, r, user.ID, email, string(user.Role), ip, userAgent, false)
}

// finishLogin mints the session, audits, alerts, and redirects.
func (s *Server) finishLogin(w http.ResponseWriter, r *http.Request, userID int64, email, role, ip, userAgent string, usedTOTP bool) {
	token, expiresAt, err := s.sessions.Create(r.Context(), userID, auth.SessionMeta{IPAddress: ip, UserAgent: userAgent})
	if err != nil {
		http.Error(w, "Could not create session", http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  expiresAt,
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	s.auditAuth(r.Context(), "auth.login_succeeded", userID, email, map[string]any{"ip": ip, "totp": usedTOTP})
	s.alertNewDevice(r.Context(), userID, email, ip, auth.TokenHash(token))

	target := "/dashboard"
	if role == "admin" && !usedTOTP {
		if requireTOTP := s.securitySettings(r.Context()); requireTOTP {
			// Soft enforcement: the session exists, but administrators are
			// steered into enrollment until a confirmed authenticator exists.
			target = "/account/2fa"
		}
	}
	loginRedirect(w, r, target)
}

func loginRedirect(w http.ResponseWriter, r *http.Request, target string) {
	if r.URL.Path == "/login/passkey/finish" {
		writeSPAJSON(w, http.StatusOK, map[string]string{"redirect": target})
		return
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func (s *Server) handleTOTPChallengeForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.readLoginChallenge(w, r, false); !ok {
		return
	}
	cookie, _ := r.Cookie(loginChallengeCookieName)
	w.Header().Set("Cache-Control", "private, no-store")
	renderPage(w, r, web.TOTPChallengePage(challengeCSRFToken(cookie.Value), "", false))
}

func (s *Server) handleTOTPChallenge(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return
	}
	challenge, ok := s.readLoginChallenge(w, r, true)
	if !ok {
		return
	}
	cookie, _ := r.Cookie(loginChallengeCookieName)
	w.Header().Set("Cache-Control", "private, no-store")
	ip := clientIP(r)

	var email string
	var role string
	if err := s.securityDB.QueryRowContext(r.Context(),
		`SELECT email, role FROM users WHERE id=$1`, challenge.UserID).Scan(&email, &role); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "Verification is unavailable", http.StatusServiceUnavailable)
			return
		}
		clearChallengeCookie(w)
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	if challenge.Attempts > loginChallengeMaxAttempts {
		_, _ = s.securityDB.ExecContext(r.Context(), `DELETE FROM login_challenges WHERE token_hash=$1`, challenge.TokenHash)
		s.recordLoginAttempt(r.Context(), email, ip, "totp", false)
		logAuthFailure(email, ip)
		s.auditAuth(r.Context(), "auth.totp_challenge_failed", challenge.UserID, email, map[string]any{"ip": ip, "reason": "attempts"})
		restartSignIn(w, r, "Too many wrong verification codes. Sign in again to get another try.")
		return
	}

	code := strings.TrimSpace(r.Form.Get("code"))
	recoveryCode := strings.TrimSpace(r.Form.Get("recovery_code"))

	stage := "totp"
	if recoveryCode != "" {
		stage = "recovery"
	}
	remaining, err := s.verifyLoginChallenge(r.Context(), challenge, code, recoveryCode)
	if errors.Is(err, errTOTPProofRequired) {
		s.recordLoginAttempt(r.Context(), email, ip, stage, false)
		logAuthFailure(email, ip)
		reason, message := "code", "That code is not valid. Codes are single-use and expire quickly."
		if recoveryCode != "" {
			reason, message = "recovery_code", "That recovery code is not valid."
		}
		s.auditAuth(r.Context(), "auth.totp_challenge_failed", challenge.UserID, email, map[string]any{"ip": ip, "reason": reason})
		renderPage(w, r, web.TOTPChallengePage(challengeCSRFToken(cookie.Value), message, recoveryCode != ""))
		return
	}
	if errors.Is(err, errTOTPStateChanged) {
		clearChallengeCookie(w)
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if err != nil {
		http.Error(w, "Verification is unavailable", http.StatusServiceUnavailable)
		return
	}
	s.recordLoginAttempt(r.Context(), email, ip, stage, true)
	if recoveryCode != "" {
		s.auditAuth(r.Context(), "auth.recovery_code_used", challenge.UserID, email, map[string]any{"ip": ip, "remaining": remaining})
		if remaining <= 2 {
			s.insertLoginNotification(r.Context(), "login_new_device", "warning", "Recovery codes running low",
				fmt.Sprintf("Account %s has %d unused two-factor recovery codes left. Generate a fresh set from Account Security.", email, remaining),
				fmt.Sprintf("login_new_device:recovery-low:%d", challenge.UserID), challenge.UserID)
		}
	}
	clearChallengeCookie(w)
	s.finishLogin(w, r, challenge.UserID, email, role, ip, challenge.UserAgent, true)
}

// Consume the proof and its still-valid challenge in one transaction.
func (s *Server) verifyLoginChallenge(ctx context.Context, challenge loginChallenge, code, recovery string) (int, error) {
	record, exists, err := s.getUserTOTP(ctx, challenge.UserID)
	if err != nil {
		return 0, err
	}
	if !exists || !record.Confirmed {
		return 0, errTOTPStateChanged
	}
	var step int64
	if recovery == "" {
		secret, err := s.openTOTPSecret(record, challenge.UserID)
		if err != nil {
			return 0, err
		}
		var valid bool
		step, valid = auth.VerifyTOTP(secret, code, time.Now(), record.LastUsedStep)
		if !valid {
			return 0, errTOTPProofRequired
		}
	}
	tx, err := s.securityDB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	remaining := 0
	if recovery != "" {
		var ok bool
		remaining, ok, err = consumeRecoveryCode(ctx, tx, challenge.UserID, recovery)
		if err != nil {
			return 0, err
		}
		if !ok {
			return 0, errTOTPProofRequired
		}
	} else {
		err := checkTOTPChange(tx.ExecContext(ctx, `UPDATE user_totp SET last_used_step=$2,updated_at=now() WHERE user_id=$1 AND confirmed_at IS NOT NULL AND last_used_step<$2 AND secret_envelope=$3::jsonb`, challenge.UserID, step, record.envelopeJSON))
		if errors.Is(err, errTOTPStateChanged) {
			return 0, errTOTPProofRequired
		}
		if err != nil {
			return 0, err
		}
	}
	if err := checkTOTPChange(tx.ExecContext(ctx, `DELETE FROM login_challenges WHERE token_hash=$1 AND user_id=$2 AND expires_at>now() AND attempts<=$3`, challenge.TokenHash, challenge.UserID, loginChallengeMaxAttempts)); err != nil {
		return 0, err
	}
	return remaining, tx.Commit()
}

// --- enrollment ------------------------------------------------------------

func (s *Server) requireRecentAuth(w http.ResponseWriter, r *http.Request) (auth.SessionUser, bool) {
	user, ok := s.currentUser(w, r)
	if !ok {
		return auth.SessionUser{}, false
	}
	if !s.confirmPassword(w, r, user) {
		return auth.SessionUser{}, false
	}
	return user, true
}

func (s *Server) renderTwoFactorPage(w http.ResponseWriter, r *http.Request, user auth.SessionUser, tf web.TwoFactorView) {
	w.Header().Set("Cache-Control", "private, no-store")
	s.loadAccountSecurity(r, user, &tf)
	_, keepShell := workspaceFragmentTarget(r)
	data := dashboard.Data{}
	if s.dashboard != nil && !keepShell {
		loaded, err := s.loadDashboardSections(r.Context(), user, sectionsForRoute("account-2fa", "", 0, true))
		if err == nil {
			data = loaded
		}
	}
	view := web.WorkspaceView{
		Route:     "account-2fa",
		Title:     dashboardTitle(user.Role),
		CSRFToken: tf.CSRFToken,
		TwoFactor: &tf,
	}
	s.renderRoutedPage(w, r, "Account security", user, data, s.dashboardActions(user), view)
}

func (s *Server) handleTwoFactorPage(w http.ResponseWriter, r *http.Request) {
	user, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	record, exists, err := s.getUserTOTP(r.Context(), user.ID)
	if err != nil {
		http.Error(w, "Two-factor state is unavailable", http.StatusInternalServerError)
		return
	}
	view := web.TwoFactorView{
		CSRFToken:      csrfToken(r),
		Enrolled:       exists && record.Confirmed,
		Pending:        exists && !record.Confirmed,
		RecoveryCodes:  nil,
		RecoveryUnused: s.countRecoveryCodes(r.Context(), user.ID),
		RecentAuth:     s.sessions.RecentlyAuthenticated(user, 10*time.Minute),
	}
	s.renderTwoFactorPage(w, r, user, view)
}

func (s *Server) handleTwoFactorSetup(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireRecentAuth(w, r)
	if !ok {
		return
	}
	// Re-enrolling would clear confirmed_at and drop the account back to
	// password-only immediately, bypassing the second-factor proof that
	// handleTwoFactorDisable requires. Disable explicitly first.
	record, exists, err := s.getUserTOTP(r.Context(), user.ID)
	if err != nil {
		http.Error(w, "Two-factor state is unavailable", http.StatusServiceUnavailable)
		return
	}
	if exists && record.Confirmed {
		http.Error(w, "Two-factor authentication is already enabled; disable it first (which requires a current code or a recovery code) before enrolling a new authenticator.", http.StatusConflict)
		return
	}
	secret, err := auth.GenerateTOTPSecret()
	if err != nil {
		http.Error(w, "Could not generate a secret", http.StatusInternalServerError)
		return
	}
	if err := s.upsertProvisionalTOTP(r.Context(), user.ID, secret); err != nil {
		if errors.Is(err, errTOTPStateChanged) {
			http.Error(w, "Two-factor enrollment has changed. Reopen account security.", http.StatusConflict)
		} else {
			http.Error(w, "Could not start two-factor enrollment", http.StatusInternalServerError)
		}
		return
	}
	uri := auth.OTPAuthURI(totpIssuer, user.Email, secret)
	view := web.TwoFactorView{
		CSRFToken:  csrfToken(r),
		Pending:    true,
		Secret:     auth.FormatTOTPSecret(secret),
		OTPAuthURI: uri,
		QRDataURI:  totpQRDataURI(uri),
		RecentAuth: true,
	}
	s.renderTwoFactorPage(w, r, user, view)
}

func totpQRDataURI(uri string) string {
	png, err := qrcode.Encode(uri, qrcode.Medium, 220)
	if err != nil {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
}

func (s *Server) handleTwoFactorActivate(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireRecentAuth(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return
	}
	record, exists, err := s.getUserTOTP(r.Context(), user.ID)
	if err != nil {
		http.Error(w, "Two-factor state is unavailable", http.StatusServiceUnavailable)
		return
	}
	if exists && record.Confirmed {
		http.Error(w, "Two-factor authentication is already enabled.", http.StatusConflict)
		return
	}
	if !exists {
		http.Error(w, "Start enrollment first", http.StatusBadRequest)
		return
	}
	secret, err := s.openTOTPSecret(record, user.ID)
	if err != nil {
		http.Error(w, "Two-factor state is unavailable", http.StatusInternalServerError)
		return
	}
	acceptedStep, valid := auth.VerifyTOTP(secret, r.Form.Get("code"), time.Now(), record.LastUsedStep)
	if !valid {
		uri := auth.OTPAuthURI(totpIssuer, user.Email, secret)
		view := web.TwoFactorView{
			CSRFToken: csrfToken(r), Pending: true,
			Secret: auth.FormatTOTPSecret(secret), OTPAuthURI: uri, QRDataURI: totpQRDataURI(uri),
			Error: "That code did not match. Scan the QR code again and enter the current code.", RecentAuth: true,
		}
		s.renderTwoFactorPage(w, r, user, view)
		return
	}
	cookie, _ := r.Cookie(SessionCookieName)
	codes, err := s.replaceRecoveryCodes(r.Context(), user.ID, acceptedStep, record, auth.TokenHash(cookie.Value))
	if err != nil {
		if errors.Is(err, errTOTPStateChanged) {
			http.Error(w, "Enrollment has changed. Reopen account security.", http.StatusConflict)
		} else {
			http.Error(w, "Could not activate two-factor authentication", http.StatusInternalServerError)
		}
		return
	}
	s.auditAuth(r.Context(), "auth.totp_enrolled", user.ID, user.Email, nil)
	view := web.TwoFactorView{
		CSRFToken: csrfToken(r), Enrolled: true, RecoveryCodes: codes,
		RecoveryUnused: len(codes), RecentAuth: true,
	}
	s.renderTwoFactorPage(w, r, user, view)
}

func (s *Server) handleTwoFactorDisable(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireRecentAuth(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return
	}
	record, exists, err := s.getUserTOTP(r.Context(), user.ID)
	if err != nil {
		http.Error(w, "Two-factor state is unavailable", http.StatusServiceUnavailable)
		return
	}
	if !exists || !record.Confirmed {
		http.Error(w, "Two-factor authentication is not enabled", http.StatusBadRequest)
		return
	}
	var step int64
	recoveryCode := strings.TrimSpace(r.Form.Get("recovery_code"))
	if code := strings.TrimSpace(r.Form.Get("code")); code != "" {
		secret, err := s.openTOTPSecret(record, user.ID)
		if err != nil && recoveryCode == "" {
			http.Error(w, "Two-factor state is unavailable", http.StatusServiceUnavailable)
			return
		}
		if err == nil {
			if verifiedStep, valid := auth.VerifyTOTP(secret, code, time.Now(), record.LastUsedStep); valid {
				step = verifiedStep
			}
		}
	}
	if step == 0 && recoveryCode == "" {
		http.Error(w, "A current authenticator code or recovery code is required", http.StatusForbidden)
		return
	}
	cookie, _ := r.Cookie(SessionCookieName)
	if err := s.deleteTOTP(r.Context(), user.ID, record, auth.TokenHash(cookie.Value), step, recoveryCode); err != nil {
		switch {
		case errors.Is(err, errTOTPProofRequired):
			http.Error(w, "A current authenticator code or recovery code is required", http.StatusForbidden)
		case errors.Is(err, errTOTPStateChanged):
			http.Error(w, "Two-factor state changed. Reopen account security.", http.StatusConflict)
		default:
			http.Error(w, "Could not disable two-factor authentication", http.StatusInternalServerError)
		}
		return
	}
	s.auditAuth(r.Context(), "auth.totp_disabled", user.ID, user.Email, nil)
	http.Redirect(w, r, "/account/2fa", http.StatusSeeOther)
}

func (s *Server) handleTwoFactorRecoveryCodes(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireRecentAuth(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return
	}
	record, exists, err := s.getUserTOTP(r.Context(), user.ID)
	if err != nil {
		http.Error(w, "Two-factor state is unavailable", http.StatusServiceUnavailable)
		return
	}
	if !exists || !record.Confirmed {
		http.Error(w, "Two-factor authentication is not enabled", http.StatusBadRequest)
		return
	}
	secret, err := s.openTOTPSecret(record, user.ID)
	if err != nil {
		http.Error(w, "Two-factor state is unavailable", http.StatusInternalServerError)
		return
	}
	acceptedStep, valid := auth.VerifyTOTP(secret, r.Form.Get("code"), time.Now(), record.LastUsedStep)
	if !valid {
		http.Error(w, "A current authenticator code is required to regenerate recovery codes", http.StatusForbidden)
		return
	}
	codes, err := s.replaceRecoveryCodes(r.Context(), user.ID, acceptedStep, record, "")
	if err != nil {
		if errors.Is(err, errTOTPStateChanged) {
			http.Error(w, "The authenticator changed or the code was already used.", http.StatusConflict)
		} else {
			http.Error(w, "Could not regenerate recovery codes", http.StatusInternalServerError)
		}
		return
	}
	s.auditAuth(r.Context(), "auth.recovery_codes_regenerated", user.ID, user.Email, nil)
	view := web.TwoFactorView{
		CSRFToken: csrfToken(r), Enrolled: true, RecoveryCodes: codes,
		RecoveryUnused: len(codes), RecentAuth: true,
	}
	s.renderTwoFactorPage(w, r, user, view)
}
