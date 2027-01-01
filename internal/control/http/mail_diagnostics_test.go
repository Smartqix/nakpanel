package panelhttp

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/types"
)

type mailResolverFixture struct {
	txtFixture
	addresses []string
	mx        []*net.MX
}

func (f mailResolverFixture) LookupHost(context.Context, string) ([]string, error) {
	return f.addresses, nil
}
func (f mailResolverFixture) LookupAddr(context.Context, string) ([]string, error) {
	return []string{"MAIL.example.test."}, nil
}
func (f mailResolverFixture) LookupMX(context.Context, string) ([]*net.MX, error) { return f.mx, nil }

func TestHostedMailDiagnostics(t *testing.T) {
	f := mailResolverFixture{
		txtFixture: txtFixture{"example.test.": {"v=spf1 mx ~all"}, "nak1._domainkey.example.test.": {"v=DKIM1; p=abc"}, "_dmarc.example.test.": {"v=DMARC1; p=reject; rua=mailto:postmaster@example.test"}},
		addresses:  []string{"192.0.2.1"},
		mx:         []*net.MX{{Pref: 10, Host: "mail.example.test."}},
	}
	domain := dashboard.MailDomain{Domain: "example.test", DKIM: true, DKIMPublicRecord: "v=DKIM1; p=abc", DMARCPolicy: "reject"}
	for _, check := range checkHostedMail(t.Context(), f, domain, "192.0.2.1") {
		if !check.OK {
			t.Errorf("unexpected warning %+v", check)
		}
	}
	if !checkMailPTR(t.Context(), f, "mail.example.test")[0].OK || checkMailPTR(t.Context(), f, "wrong.example.test")[0].OK {
		t.Fatal("PTR comparison failed")
	}
	f.addresses = []string{"10.0.0.1"}
	f.mx = append(f.mx, &net.MX{Host: "external.test."})
	f.txtFixture["example.test."] = []string{"v=spf1 a ~all", "v=spf1 mx ~all"}
	f.txtFixture["nak1._domainkey.example.test."] = []string{"v=DKIM1; p=stale"}
	delete(f.txtFixture, "_dmarc.example.test.")
	for _, check := range checkHostedMail(t.Context(), f, domain, "192.0.2.1") {
		if check.OK {
			t.Errorf("missed conflict %+v", check)
		}
	}
}

type sendingManagerFixture struct {
	fakeMailManager
	customerID int64
	paused     bool
}

func (*sendingManagerFixture) MailSending(context.Context, auth.SessionUser) ([]types.MailSendingStatus, error) {
	return []types.MailSendingStatus{{CustomerID: 12, Customer: "test@example.test", Limit: 5, Accepted: 4}}, nil
}
func (m *sendingManagerFixture) SetMailSendingPaused(_ context.Context, _ auth.SessionUser, id int64, pause bool) error {
	m.customerID, m.paused = id, pause
	return nil
}
func TestMailSendingAdminControls(t *testing.T) {
	m := &sendingManagerFixture{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{DashboardReader: &fakeDashboardReader{}, MailManager: m, ServerAdmin: &phase26ServerAdminFake{}})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
	get := httptest.NewRequest(http.MethodGet, "https://panel.test/tools-settings/mail-server", nil)
	addAuthenticatedCookie(get, cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, get)
	for _, want := range []string{"test@example.test", "4 of 5", "Pause sending", "Check reverse DNS"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("mail server page %d missing %s", rec.Code, want)
		}
	}
	for action, want := range map[string]int{"pause": 303, "resume": 303, "off": 400} {
		req := httptest.NewRequest(http.MethodPost, "https://panel.test/settings/mail/sending", strings.NewReader("customer_id=12&sending="+action))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		addAuthenticatedCookie(req, cookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != want || (want == 303 && (m.customerID != 12 || m.paused != (action == "pause"))) {
			t.Errorf("action %s status %d id %d pause %v", action, rec.Code, m.customerID, m.paused)
		}
	}
}
