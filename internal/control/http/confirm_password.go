package panelhttp

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/auth"
)

// passwordConfirmationWindow is how long one confirmation covers later
// protected changes in the same session.
const passwordConfirmationWindow = 10 * time.Minute

// confirmPassword guards a protected change. A recent confirmation is enough;
// otherwise the same request must carry the account password, so nobody has to
// find a separate authorization step first.
func (s *Server) confirmPassword(w http.ResponseWriter, r *http.Request, user auth.SessionUser) bool {
	if s.sessions.RecentlyAuthenticated(user, passwordConfirmationWindow) {
		return true
	}
	password := r.PostFormValue("current_password")
	if password == "" {
		fieldFailure(w, r, http.StatusPreconditionRequired, "current_password", "Enter your panel password to continue. Nothing was changed.")
		return false
	}
	if status, message := s.verifySessionPassword(w, r, user, password); status != http.StatusOK {
		fieldFailure(w, r, status, "current_password", message+" Nothing was changed.")
		return false
	}
	return true
}

// verifySessionPassword checks the password, applies the shared failure limit
// and marks the session as recently confirmed.
func (s *Server) verifySessionPassword(w http.ResponseWriter, r *http.Request, user auth.SessionUser, password string) (int, string) {
	cookie, err := r.Cookie(SessionCookieName)
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		return http.StatusUnauthorized, "Your session has ended. Sign in again."
	}
	sessionKey := auth.TokenHash(cookie.Value)
	tooMany := func(wait time.Duration) (int, string) {
		w.Header().Set("Retry-After", strconv.Itoa(max(1, int(wait.Round(time.Second)/time.Second))))
		return http.StatusTooManyRequests, "Too many wrong passwords. Wait " + strconv.Itoa(max(1, int((wait+time.Minute-1)/time.Minute))) + " minutes, then try again."
	}
	if wait := s.reauthLimiter.allowed(sessionKey, time.Now()); wait > 0 {
		return tooMany(wait)
	}
	account, err := s.users.FindUserByEmail(r.Context(), user.Email)
	if err != nil || account.ID != user.ID {
		return http.StatusForbidden, "That password is not correct."
	}
	valid, err := auth.VerifyPassword(password, account.PasswordHash)
	if err != nil || !valid {
		attempt, wait := s.reauthLimiter.failed(sessionKey, time.Now())
		s.recordAudit(r.Context(), user, 0, 0, "server.reauthentication_failed", "session", 0, map[string]any{
			"attempt": attempt,
			"locked":  wait > 0,
		})
		if wait > 0 {
			return tooMany(wait)
		}
		return http.StatusForbidden, "That password is not correct."
	}
	if s.sessions.MarkReauthenticated(r.Context(), cookie.Value) != nil {
		return http.StatusUnauthorized, "Your session has ended. Sign in again."
	}
	s.reauthLimiter.reset(sessionKey)
	s.recordAudit(r.Context(), user, 0, 0, "server.reauthenticated", "session", 0, nil)
	return http.StatusOK, ""
}
