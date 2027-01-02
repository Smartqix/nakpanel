package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/a-h/templ"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestMailWorkspaceBrowserPreview(t *testing.T) {
	if os.Getenv("NAKPANEL_MAIL_UI_PREVIEW") != "1" {
		t.Skip("opt-in loopback mail preview")
	}
	data, actions := domainDesignFixture()
	data.VerifiedWebmail = "webmail.example.test"
	data.Sites[0].Status = "active"
	data.Subscriptions[0].Status = "active"
	data.Subscriptions[0].MaxMailboxes = 5
	policy := types.HostingPolicy{}
	policy.Permissions.Mail = true
	policy.Mail.Enabled = true
	policy.Mail.Webmail = true
	policy.Resources.MaxMailboxes = 5
	data.SubscriptionServices.Accounts = []types.SubscriptionSystemAccount{{SubscriptionID: 20, EffectivePolicy: policy}}
	data.SubscriptionServices.MailDomains = []dashboard.MailDomain{{ID: 41, SubscriptionID: 20, SiteID: 1, Domain: "example.test", Enabled: true, EffectiveEnabled: true, DKIM: true, DMARCPolicy: "none", Status: "in_sync"}}
	data.SubscriptionServices.Mailboxes = []dashboard.Mailbox{{ID: 51, SubscriptionID: 20, MailDomainID: 41, Address: "admin@example.test", QuotaMB: 1024, Enabled: true}, {ID: 52, SubscriptionID: 20, MailDomainID: 41, Address: "notifications@example.test", QuotaMB: 1024, Enabled: true}}
	data.SubscriptionServices.MailAliases = []dashboard.MailAlias{{ID: 61, SubscriptionID: 20, MailDomainID: 41, Address: "sales@example.test", Destinations: "admin@example.test"}}
	data.SubscriptionServices.WebmailHosts = []dashboard.WebmailHost{{ID: 71, SubscriptionID: 20, SiteID: 1, Hostname: "webmail.example.test", Status: "active"}}
	stop := make(chan struct{})
	var once sync.Once
	mux := http.NewServeMux()
	mux.Handle("/assets/", http.StripPrefix("/assets", StaticHandler()))
	mux.HandleFunc("POST /__stop", func(w http.ResponseWriter, r *http.Request) { once.Do(func() { close(stop) }); w.WriteHeader(204) })
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			http.Redirect(w, r, "/sites/1?tab=mail&fixture_validation_error=1", http.StatusSeeOther)
			return
		}
		// Navigation can cancel speculative requests. Keep template errors
		// separate from writing to a browser that has already left the page.
		render := func(component templ.Component) {
			var body bytes.Buffer
			if err := component.Render(r.Context(), &body); err != nil {
				if errors.Is(err, context.Canceled) && r.Context().Err() == context.Canceled {
					return
				}
				t.Error(err)
				http.Error(w, "Render failed", http.StatusInternalServerError)
				return
			}
			_, _ = w.Write(body.Bytes())
		}
		pageData := data
		if r.URL.Query().Get("fixture_validation_error") == "1" {
			pageData.Notice, pageData.NoticeKind = "This email address already exists.", "error"
		}
		view := WorkspaceView{Route: "site-detail", Tab: r.URL.Query().Get("tab"), DetailID: 1, CSRFToken: "fixture", MailView: r.URL.Query().Get("mail_view")}
		if view.Tab == "" {
			view.Tab = "overview"
		}
		if r.URL.Path == "/dashboard" {
			view.Route = "dashboard"
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Query().Get("support") == "1" {
			view.SupportCustomerID = 88
			view.SupportCustomerName = "Example Customer"
		}
		if view.MailView == "rules" {
			view.MailEditID = 51
			view.MailClientAddress = "admin@example.test"
			view.MailRules.AllowReply = true
			view.MailRules.Revision = 1
			view.MailRules.Reply = "Back on Monday."
		}
		if view.Tab == "ssl" && r.URL.Query().Get("verify") == "certificate" {
			view.ServedCertificates = []ServedCertificate{{Name: "example.test", Result: "Trusted here until 10 Jan 2027, 12:00 UTC"}}
		}
		if view.Tab == "dns" && r.URL.Query().Get("verify") == "public" {
			view.DNSAnswers = []DNSAnswer{{Name: "example.test", Resolver: "1.1.1.1", DNSSEC: "example.test · Resolver validated DS and DNSKEY. DS key tags: 2371."}}
		}
		if view.MailView == "connection" {
			view.MailClientAddress = "admin@example.test"
			if r.URL.Query().Get("mailbox_id") == "52" {
				view.MailClientAddress = "notifications@example.test"
			}
			view.MailClient = types.MailClientProfile{Hostname: "mail.example.test", IMAPTLS: true, SMTPTLS: true, SMTPSTARTTLS: true, CheckedAt: time.Now()}
			if r.Header.Get("X-Nakpanel-Mail") == "connection" {
				render(MailClientContent(view))
				return
			}
		}
		user := auth.SessionUser{Role: auth.RoleAdmin, Email: "admin@example.test"}
		if r.Header.Get("X-Nakpanel-Fragment") == "main" {
			render(RoutedFragment("Mail", user, pageData, actions, view))
			return
		}
		render(RoutedDashboardPage("Mail", user, pageData, actions, view))
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	fmt.Println("MAIL_PREVIEW_URL=" + server.URL)
	select {
	case <-stop:
	case <-time.After(30 * time.Minute):
		t.Fatal("mail preview timeout")
	}
}
