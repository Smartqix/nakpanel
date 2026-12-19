package panelhttp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/mailrules"
)

type mailboxRulesFake struct {
	fakeMailManager
	calls int
	last  mailrules.Settings
}

func (m *mailboxRulesFake) ReadMailboxRules(_ context.Context, _ auth.SessionUser, sub, site, box int64) (mailrules.Record, error) {
	if sub != 20 || site != 31 || box != 51 {
		return mailrules.Record{}, mailrules.ErrUnavailable
	}
	return mailrules.Record{Revision: 8, AllowReply: true, Settings: mailrules.Settings{Reply: "Away <script>mailtest()</script>"}}, nil
}
func (m *mailboxRulesFake) UpdateMailboxRules(_ context.Context, _ auth.SessionUser, sub, site, box, revision int64, pw string, s mailrules.Settings) error {
	if sub != 20 || site != 31 || box != 51 || revision != 8 || pw != "private-test-marker" {
		return mailrules.ErrUnavailable
	}
	m.calls++
	m.last = s
	return nil
}
func TestMailboxRulesForms(t *testing.T) {
	m := &mailboxRulesFake{}
	h, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{DashboardReader: &fakeDashboardReader{data: mailWorkspaceData(true)}, MailManager: m, Phase6Manager: &fakePhase6Manager{}})
	cookie := login(t, h, "client@nakpanel.test", "NakpanelClient!2026")
	request := func(method, path string, form url.Values) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "https://panel.test"+path, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		addAuthenticatedCookie(r, cookie)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if strings.Contains(w.Body.String(), "private-test-marker") {
			t.Fatal("password in response")
		}
		return w
	}
	base := "/sites/31?tab=mail&mail_view=rules&mailbox_id="
	w := request(http.MethodGet, base+"51", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Automatic reply") || strings.Contains(w.Body.String(), "<script>mailtest") || !strings.Contains(w.Body.String(), "name=\"revision\" value=\"8\"") {
		t.Fatalf("editor: %d", w.Code)
	}
	if w = request(http.MethodGet, base+"52", nil); w.Code != 404 {
		t.Fatalf("foreign mailbox %d", w.Code)
	}
	form := url.Values{"action": {"save"}, "site_id": {"31"}, "mailbox_id": {"51"}, "revision": {"8"}, "password": {"private-test-marker"}, "forward": {"test@remote.test"}}
	path := "/subscriptions/20/mail-rules"
	request(http.MethodPost, path, form)
	if m.calls != 0 {
		t.Fatal("missing forwarding approval")
	}
	form.Set("confirm_forward", "yes")
	w = request(http.MethodPost, path, form)
	if m.calls != 1 || m.last.Forward != "test@remote.test" || w.Code != 303 || !strings.HasPrefix(w.Header().Get("Location"), base+"51") {
		t.Fatalf("save status %d calls %d", w.Code, m.calls)
	}
	form.Set("action", "clear")
	request(http.MethodPost, path, form)
	if m.calls != 2 || !m.last.Empty() {
		t.Fatal("clear must discard form fields")
	}
}
