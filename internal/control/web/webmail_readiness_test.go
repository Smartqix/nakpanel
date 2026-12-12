package web

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestWebmailReadinessExplainsBlockedAccessAndOffersSetup(t *testing.T) {
	for _, tc := range []struct {
		name, status, error, want string
		allowed, configured       bool
	}{
		{name: "plan disabled", want: "Disabled by policy"},
		{name: "not configured", allowed: true, want: "Not configured"},
		{name: "queued", allowed: true, configured: true, status: "pending", want: "Setting up"},
		{name: "failed", allowed: true, configured: true, status: "failed", error: "HTTPS certificate is unavailable", want: "Setup failed"},
		{name: "ready", allowed: true, configured: true, status: "active", want: "Ready"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			site := dashboard.Site{ID: 1, SubscriptionID: 2, Domain: "example.test", Status: "active"}
			sub := types.SubscriptionSummary{ID: 2, Status: "active", MaxMailboxes: 5}
			sub.ServicePresets.Mail.WebmailEnabled = tc.allowed
			domain := dashboard.MailDomain{ID: 3, SiteID: 1, SubscriptionID: 2, Enabled: true, EffectiveEnabled: true, Status: "in_sync"}
			data := dashboard.Data{VerifiedWebmail: "webmail.example.test"}
			if tc.configured {
				data.SubscriptionServices.WebmailHosts = []dashboard.WebmailHost{{SiteID: 1, SubscriptionID: 2, Hostname: "webmail.example.test", Status: tc.status, LastError: tc.error}}
			}
			var out bytes.Buffer
			if err := mailDomainWorkspace(site, sub, domain, data, WorkspaceView{}).Render(context.Background(), &out); err != nil {
				t.Fatal(err)
			}
			body := out.String()
			if !strings.Contains(body, "<dd>"+tc.want+"</dd>") {
				t.Fatalf("missing readiness %q", tc.want)
			}
			if tc.allowed && !tc.configured && !strings.Contains(body, ">Enable webmail</a>") {
				t.Fatal("unconfigured webmail has no setup action")
			}
			if tc.error != "" && !strings.Contains(body, tc.error) {
				t.Fatal("setup failure has no explanation")
			}
			if tc.status != "active" && strings.Contains(body, `href="https://webmail.example.test/"`) {
				t.Fatal("unready webmail offered as working access")
			}
		})
	}
}

func TestWebmailReadinessPreservesMailAvailabilityWhenWebsiteIsSuspended(t *testing.T) {
	hostedSite := dashboard.Site{ID: 1, SubscriptionID: 2, Domain: "example.test", Status: "suspended"}
	sub := types.SubscriptionSummary{ID: 2, Status: "active", MaxMailboxes: 5}
	sub.ServicePresets.Mail.WebmailEnabled = true
	domain := dashboard.MailDomain{ID: 3, SiteID: 1, SubscriptionID: 2, Enabled: true, EffectiveEnabled: true, Status: "in_sync"}
	data := dashboard.Data{SubscriptionServices: dashboard.SubscriptionServicesData{WebmailHosts: []dashboard.WebmailHost{{SiteID: 1, SubscriptionID: 2, Hostname: "webmail.example.test", Status: "active"}}}}
	state := mailWebmailReadiness(hostedSite, sub, domain, data)
	if state.Label != "Webmail unavailable" || !strings.Contains(state.Message, "mail app") {
		t.Fatalf("website-only suspension must distinguish webmail access from available mail: %+v", state)
	}
	if mailDomainState(domain) != "active" {
		t.Fatal("website-only suspension must preserve effective mail availability")
	}
	if mailWebmailURL(hostedSite, sub, domain, data) != "" {
		t.Fatal("inactive website must retain the existing webmail access guard")
	}
}

func TestMailLinksToScopedDNSAndShowsReplicationWarning(t *testing.T) {
	data, _ := domainDesignFixture()
	site, sub := data.Sites[0], data.Subscriptions[0]
	sub.MaxMailboxes = 5
	domain := dashboard.MailDomain{ID: 55, SubscriptionID: sub.ID, SiteID: site.ID, Domain: site.Domain, Status: "in_sync", Enabled: true, EffectiveEnabled: true}
	data.Phase6.DNSZones = []dashboard.DNSZone{{ID: 4, SiteID: site.ID, Status: "active", Mode: "primary", DesiredRevision: 2, AppliedRevision: 2}}
	for _, allowed := range []bool{true, false} {
		sub.AllowDNS = allowed
		view := WorkspaceView{SupportCustomerID: 88, Tab: "mail"}
		if allowed {
			view.DNSReplication = "Secondary unavailable"
		}
		var buf bytes.Buffer
		if err := mailDomainWorkspace(site, sub, domain, data, view).Render(context.Background(), &buf); err != nil {
			t.Fatal(err)
		}
		for _, marker := range []string{"Secondary unavailable", "Check DNS replication", "Review DNS", "/support/customers/88/sites/1?tab=dns"} {
			if strings.Contains(buf.String(), marker) != allowed {
				t.Errorf("AllowDNS %t marker %q", allowed, marker)
			}
		}
	}
}
