package panelhttp

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/web"
)

func (s *Server) registerAccountSecurityRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /login/passkey/begin", s.handlePasskeyLogin)
	mux.HandleFunc("POST /login/passkey/finish", s.handlePasskeyLogin)
	mux.HandleFunc("POST /account/passkeys/begin", s.handlePasskeyEnrollment)
	mux.HandleFunc("POST /account/passkeys/finish", s.handlePasskeyEnrollment)
	mux.HandleFunc("POST /account/passkeys/rename", s.handleRenamePasskey)
	mux.HandleFunc("POST /account/passkeys/remove", s.handleRemovePasskey)
	mux.HandleFunc("POST /account/sessions/revoke", s.handleRevokeSessions)
}

func sessionBinding(r *http.Request) string {
	c, err := r.Cookie(SessionCookieName)
	if err != nil || c.Value == "" {
		return ""
	}
	return auth.TokenHash(c.Value)
}

// A freshly minted SSO or passkey session does not prove possession of the
// account password. Require an explicit reauthentication for these changes.
func (s *Server) securityConfirmed(r *http.Request, user auth.SessionUser) bool {
	if s.securityDB == nil || !s.sessions.RecentlyAuthenticated(user, 10*time.Minute) {
		return false
	}
	var confirmed bool
	err := s.securityDB.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM sessions WHERE token_hash=$1 AND user_id=$2 AND expires_at>now() AND revoked_at IS NULL AND password_confirmed_at>now()-interval '10 minutes')`, sessionBinding(r), user.ID).Scan(&confirmed)
	return err == nil && confirmed
}

func (s *Server) confirmedSecurityUser(w http.ResponseWriter, r *http.Request) (auth.SessionUser, bool) {
	user, ok := s.currentUser(w, r)
	if !ok {
		return auth.SessionUser{}, false
	}
	if !s.securityConfirmed(r, user) {
		http.Error(w, "Confirm your account password in Account security before making this change.", http.StatusPreconditionRequired)
		return auth.SessionUser{}, false
	}
	return user, true
}

func (s *Server) loadAccountSecurity(r *http.Request, user auth.SessionUser, tf *web.TwoFactorView) {
	tf.PasskeyLimit = maxAccountPasskeys
	tf.PasskeysAvailable = s.passkeyOrigin(r)
	tf.PasswordConfirmed = s.securityConfirmed(r, user)
	if s.securityDB == nil {
		return
	}
	tf.Passkeys, tf.PasskeysLoaded = s.listPasskeys(r.Context(), user.ID)
	tf.Sessions, tf.SessionsLoaded = s.listSessions(r, user.ID)
}

func (s *Server) listPasskeys(ctx context.Context, userID int64) ([]web.AccountPasskey, bool) {
	rows, err := s.securityDB.QueryContext(ctx, `SELECT id,label,created_at,used_at FROM passkeys WHERE user_id=$1 ORDER BY id DESC`, userID)
	if err != nil {
		return nil, false
	}
	defer rows.Close()
	var keys []web.AccountPasskey
	for rows.Next() {
		var k web.AccountPasskey
		var created time.Time
		var last sql.NullTime
		if err := rows.Scan(&k.ID, &k.Label, &created, &last); err != nil {
			return nil, false
		}
		k.Created = created.UTC().Format("02 Jan 2006")
		k.LastUsed = "Not used yet"
		if last.Valid {
			k.LastUsed = "Used " + last.Time.UTC().Format("02 Jan 2006, 15:04 UTC")
		}
		keys = append(keys, k)
	}
	return keys, rows.Err() == nil
}

func (s *Server) listSessions(r *http.Request, userID int64) ([]web.AccountSession, bool) {
	rows, err := s.securityDB.QueryContext(r.Context(), `SELECT id,ip_address,user_agent,created_at,last_seen_at,expires_at,token_hash=$2 AS current_session
 FROM sessions WHERE user_id=$1 AND revoked_at IS NULL AND expires_at>now()
 ORDER BY current_session DESC,created_at DESC`, userID, sessionBinding(r))
	if err != nil {
		return nil, false
	}
	defer rows.Close()
	var sessions []web.AccountSession
	for rows.Next() {
		var item web.AccountSession
		var created, lastActive, expires time.Time
		var agent string
		if err := rows.Scan(&item.ID, &item.IP, &agent, &created, &lastActive, &expires, &item.Current); err != nil {
			return nil, false
		}
		item.Browser = sessionBrowser(agent)
		if item.IP == "" {
			item.IP = "Address unavailable"
		}
		item.Started = created.UTC().Format("02 Jan 2006, 15:04 UTC")
		item.LastActive = lastActive.UTC().Format("02 Jan 2006, 15:04 UTC")
		item.Expires = expires.UTC().Format("02 Jan 2006, 15:04 UTC")
		sessions = append(sessions, item)
	}
	return sessions, rows.Err() == nil
}

// Keep untrusted User-Agent strings out of the account page.
func sessionBrowser(agent string) string {
	for _, entry := range [][2]string{{"Edg/", "Edge"}, {"Firefox/", "Firefox"}, {"FxiOS/", "Firefox"}, {"Chrome/", "Chrome"}, {"CriOS/", "Chrome"}, {"Safari/", "Safari"}} {
		if strings.Contains(agent, entry[0]) {
			return entry[1]
		}
	}
	return "Browser"
}

func (s *Server) handleRenamePasskey(w http.ResponseWriter, r *http.Request) {
	user, ok := s.confirmedSecurityUser(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PostFormValue("id"), 10, 64)
	label := strings.TrimSpace(r.PostFormValue("label"))
	if err != nil || id < 1 || !validPasskeyLabel(label) {
		http.Error(w, "Choose a passkey and enter a name of up to 64 characters.", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	result, err := s.securityDB.ExecContext(ctx, `UPDATE passkeys SET label=$3 WHERE id=$1 AND user_id=$2`, id, user.ID, label)
	if err != nil {
		http.Error(w, "Could not rename the passkey.", http.StatusServiceUnavailable)
		return
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		http.NotFound(w, r)
		return
	}
	s.auditAuth(ctx, "auth.passkey_renamed", user.ID, user.Email, map[string]any{"passkey_id": id})
	http.Redirect(w, r, "/account/2fa#passkeys", http.StatusSeeOther)
}

func (s *Server) handleRemovePasskey(w http.ResponseWriter, r *http.Request) {
	user, ok := s.confirmedSecurityUser(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PostFormValue("id"), 10, 64)
	if err != nil || id < 1 {
		http.Error(w, "Choose a passkey to remove.", 400)
		return
	}
	ctx := r.Context()
	tx, err := s.securityDB.BeginTx(ctx, nil)
	if err != nil {
		http.Error(w, "Could not remove the passkey.", 503)
		return
	}
	defer tx.Rollback()
	var removed int64
	err = tx.QueryRowContext(ctx, `DELETE FROM passkeys WHERE id=$1 AND user_id=$2 RETURNING id`, id, user.ID).Scan(&removed)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err == nil {
		err = revokeOtherAuth(ctx, tx, user.ID, sessionBinding(r))
	}
	if err != nil || tx.Commit() != nil {
		http.Error(w, "Could not remove the passkey.", 503)
		return
	}
	s.auditAuth(ctx, "auth.passkey_removed", user.ID, user.Email, map[string]any{"passkey_id": removed})
	http.Redirect(w, r, "/account/2fa#passkeys", http.StatusSeeOther)
}

func (s *Server) handleRevokeSessions(w http.ResponseWriter, r *http.Request) {
	user, ok := s.confirmedSecurityUser(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	binding := sessionBinding(r)
	if r.PostFormValue("id") == "others" {
		tx, err := s.securityDB.BeginTx(ctx, nil)
		if err != nil {
			http.Error(w, "Could not sign out other devices.", 503)
			return
		}
		defer tx.Rollback()
		if revokeOtherAuth(ctx, tx, user.ID, binding) != nil || tx.Commit() != nil {
			http.Error(w, "Could not sign out other devices.", 503)
			return
		}
		s.auditAuth(ctx, "auth.other_sessions_revoked", user.ID, user.Email, nil)
	} else {
		id, err := strconv.ParseInt(r.PostFormValue("id"), 10, 64)
		if err != nil || id < 1 {
			http.Error(w, "Choose a session to end.", 400)
			return
		}
		result, err := s.securityDB.ExecContext(ctx, `DELETE FROM sessions WHERE user_id=$1 AND id=$2 AND token_hash<>$3 AND revoked_at IS NULL AND expires_at>now()`, user.ID, id, binding)
		if err != nil {
			http.Error(w, "Could not end the session.", 503)
			return
		}
		if n, _ := result.RowsAffected(); n != 1 {
			http.NotFound(w, r)
			return
		}
		s.auditAuth(ctx, "auth.session_revoked", user.ID, user.Email, map[string]any{"session_id": id})
	}
	http.Redirect(w, r, "/account/2fa#sessions", http.StatusSeeOther)
}
