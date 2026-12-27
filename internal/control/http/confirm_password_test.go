package panelhttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/auth"
)

type countingMail struct {
	fakeMailManager
	reconfigured int
}

func (m *countingMail) ReconfigureMail(context.Context, auth.SessionUser) error {
	m.reconfigured++
	return nil
}

func TestProtectedFormCarriesItsOwnPasswordCheck(t *testing.T) {
	mail := &countingMail{}
	handler, sessions := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{MailManager: mail})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
	// The test session manager runs at noon on this day.
	sessions.user.AuthenticatedAt = time.Date(2026, 7, 7, 11, 0, 0, 0, time.UTC)

	post := func(password string, fragment bool) *httptest.ResponseRecorder {
		t.Helper()
		form := url.Values{"current_password": {password}}
		req := httptest.NewRequest(http.MethodPost, "https://panel.test/settings/mail/reconfigure", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Referer", "https://panel.test/tools-settings/mail-server")
		if fragment {
			req.Header.Set("X-Nakpanel-Fragment", "main")
			req.Header.Set("Accept", "text/html")
		}
		addAuthenticatedCookie(req, cookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	field := func(rec *httptest.ResponseRecorder) (string, string) {
		t.Helper()
		var body struct{ Error, Field string }
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("refusal is not readable by the form: %v\n%s", err, rec.Body.String())
		}
		return body.Field, body.Error
	}

	missing := post("", true)
	if name, message := field(missing); missing.Code != http.StatusPreconditionRequired || name != "current_password" || !strings.Contains(message, "Nothing was changed") {
		t.Fatalf("missing password = %d %q %q", missing.Code, name, message)
	}
	wrong := post("not-the-password", true)
	if name, _ := field(wrong); wrong.Code != http.StatusForbidden || name != "current_password" {
		t.Fatalf("wrong password = %d, field %q", wrong.Code, name)
	}
	plain := post("", false)
	if plain.Code != http.StatusSeeOther || plain.Header().Get("Location") != "/tools-settings/mail-server" {
		t.Fatalf("without scripts the person must return to the form: %d %q", plain.Code, plain.Header().Get("Location"))
	}
	if mail.reconfigured != 0 {
		t.Fatalf("a refused request still ran %d times", mail.reconfigured)
	}

	if right := post("NakpanelAdmin!2026", true); right.Code != http.StatusSeeOther || mail.reconfigured != 1 {
		t.Fatalf("correct password = %d, runs %d: %s", right.Code, mail.reconfigured, right.Body.String())
	}
	if !sessions.RecentlyAuthenticated(sessions.user, passwordConfirmationWindow) {
		t.Fatal("the confirmation was not remembered")
	}
}

func TestProtectedFormLocksAfterRepeatedWrongPasswords(t *testing.T) {
	mail := &countingMail{}
	handler, sessions := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{MailManager: mail})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
	sessions.user.AuthenticatedAt = time.Date(2026, 7, 7, 11, 0, 0, 0, time.UTC)
	send := func(password string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "https://panel.test/settings/mail/reconfigure", strings.NewReader(url.Values{"current_password": {password}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-Nakpanel-Fragment", "main")
		addAuthenticatedCookie(req, cookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	var last *httptest.ResponseRecorder
	for range reauthenticationFailureLimit {
		last = send("wrong")
	}
	if last.Code != http.StatusTooManyRequests || last.Header().Get("Retry-After") == "" {
		t.Fatalf("no lock after %d failures: %d", reauthenticationFailureLimit, last.Code)
	}
	if locked := send("NakpanelAdmin!2026"); locked.Code != http.StatusTooManyRequests || mail.reconfigured != 0 {
		t.Fatalf("lock did not hold: %d, runs %d", locked.Code, mail.reconfigured)
	}
}

func TestFailedSignInKeepsTheEmailAndExplains(t *testing.T) {
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{})
	attempt := func(email string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "https://panel.test/login", strings.NewReader(url.Values{"email": {email}, "password": {"wrong-secret"}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	known, unknown := attempt("admin@nakpanel.test"), attempt("nobody@nakpanel.test")
	for _, rec := range []*httptest.ResponseRecorder{known, unknown} {
		body := rec.Body.String()
		if rec.Code != http.StatusUnauthorized || !strings.Contains(body, signInFailedMessage) || !strings.Contains(body, `action="/login"`) || !strings.Contains(body, `role="alert"`) {
			t.Fatalf("failed sign-in = %d:\n%s", rec.Code, body)
		}
		if strings.Contains(body, "wrong-secret") {
			t.Fatal("the password was sent back to the page")
		}
	}
	if !strings.Contains(known.Body.String(), `value="admin@nakpanel.test"`) {
		t.Error("the email address was lost")
	}
	if strings.ReplaceAll(known.Body.String(), "admin@", "x@") != strings.ReplaceAll(unknown.Body.String(), "nobody@", "x@") {
		t.Error("the page reveals whether an account exists")
	}
}
