package web

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestCertificateLifecycleAndRenewalWindows(t *testing.T) {
	now := time.Now().UTC()
	for _, tc := range []struct {
		state, issuer string
		days          int
		want          string
	}{
		{"pending", "acme", 90, "Request in progress"}, {"failed", "custom", 60, "Installation failed"},
		{"active", "acme", 0, "Expired"}, {"active", "acme", 14, "Expires soon"}, {"active", "acme", 29, "Renewal window"}, {"active", "acme", 30, "Secured"},
		{"active", "custom", 30, "Replacement due"}, {"active", "local-self-signed", 90, "Self-signed"},
		{"active", "", 90, "Check issuer"}, {"none", "", 0, "Not secured"},
	} {
		site := dashboard.Site{TLSStatus: tc.state, TLSIssuer: tc.issuer, TLSExpiresAt: dashboard.NullableTime{Valid: true, Time: now.AddDate(0, 0, tc.days)}}
		if v := reviewCertificate(site, now); v.Label != tc.want {
			t.Errorf("%+v got %q", tc, v.Label)
		}
	}
	if v := reviewCertificate(dashboard.Site{TLSStatus: "active", TLSIssuer: "acme"}, now); v.Label != "Expiry unknown" {
		t.Errorf("unknown expiry: %+v", v)
	}
}

func TestCertificateRecoveryScopeAndBlockers(t *testing.T) {
	data, actions := domainDesignFixture()
	actions.CanIssueCertificate = true
	actor := auth.SessionUser{Role: auth.RoleClient}
	sub := data.Subscriptions[0]
	site := data.Sites[1]
	view := WorkspaceView{SupportCustomerID: 88, CSRFToken: "fixture"}
	render := func() string {
		var out bytes.Buffer
		if err := domainSSL(actor, site, nil, sub, actions, view).Render(context.Background(), &out); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	body := render()
	for _, want := range []string{"/support/customers/88/sites/7?tab=dns&amp;verify=public", "/support/customers/88/sites/7?tab=hosting", "Technical details", "data-np-no-prefetch", "value=\"fixture\""} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s", want)
		}
	}
	sub.AllowDNS = false
	if strings.Contains(render(), "verify=public") {
		t.Error("DNS entitlement bypass")
	}
	site.TLSIssuer = "custom"
	if strings.Contains(render(), "tls-auto-renew") {
		t.Error("custom certificate shows renewal control")
	}
	site.RemovalState = "queued"
	if strings.Contains(render(), "<form") {
		t.Error("removing site offered actions")
	}
	site.RemovalState = "none"
	sub.AllowTLS = false
	if strings.Contains(render(), "<form") {
		t.Error("disabled TLS offered actions")
	}
	sub.AllowTLS = true
	site.Status = "suspended"
	if strings.Contains(render(), "<form") {
		t.Error("suspended site offered actions")
	}
}

func TestCertificateListOrdersAttentionAndEnforcesEntitlements(t *testing.T) {
	data, _ := domainDesignFixture()
	now := time.Now()
	data.Sites[0].TLSExpiresAt = dashboard.NullableTime{Time: now.Add(90 * 24 * time.Hour), Valid: true}
	data.Sites[0].TLSIssuer = "acme"
	actor := auth.SessionUser{Role: auth.RoleClient}
	rows := certificateRows(data.Sites, data.Subscriptions, actor, now)
	if len(rows) != 2 || rows[0].Site.ID != 7 || !rows[0].CanIssue || rows[1].Review.Label != "Secured" {
		t.Fatalf("priority = %+v", rows)
	}
	data.Subscriptions[0].AllowTLS = false
	var out bytes.Buffer
	if err := routedCertificates(actor, data.Sites, data.Subscriptions, DashboardActions{CanIssueCertificate: true}, WorkspaceView{}).Render(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "action=\"/certificates\"") {
		t.Fatal("form offered without entitlement")
	}
}

func TestComponentMaintenanceFreshnessAndFailures(t *testing.T) {
	now := time.Now()
	state := types.UpdateState{CheckedAt: now, LastRefreshAt: now}
	if m := NewComponentMaintenance(state, now, nil); m.Tone != "ok" {
		t.Fatal(m)
	}
	for _, stamp := range []time.Time{{}, now.Add(time.Hour), now.Add(-25 * time.Hour)} {
		state.LastRefreshAt = stamp
		if m := NewComponentMaintenance(state, now, nil); m.Tone != "pend" {
			t.Error("missing, future or stale data shown as current")
		}
	}
	state.LastRefreshAt = now
	state.Packages = []types.UpdatePackage{{Held: true}}
	if m := NewComponentMaintenance(state, now, nil); m.Held != 1 || m.Tone != "pend" {
		t.Error("held package missing")
	}
	if m := NewComponentMaintenance(state, now, errors.New("private host output")); m.Tone != "fail" || strings.Contains(m.Guidance, "private") {
		t.Error("inspection errors must surface safely")
	}
}

func TestServiceTLSStatusOnlyOnProviderCertificatePage(t *testing.T) {
	view := WorkspaceView{ServiceTLS: types.ServiceTLSStatus{Mail: "mail.provider.test", Webmail: "webmail.provider.test", Automatic: true, CheckedAt: time.Now(), IMAP: true, Submission: true, Login: false}}
	for _, role := range []auth.Role{auth.RoleAdmin, auth.RoleClient, auth.RoleReseller} {
		var out bytes.Buffer
		if err := routedCertificates(auth.SessionUser{Role: role}, nil, nil, DashboardActions{}, view).Render(context.Background(), &out); err != nil {
			t.Fatal(err)
		}
		for _, part := range []string{"webmail.provider.test", "Automatic ACME", "SMTP STARTTLS", "Check failed", "Verified"} {
			if strings.Contains(out.String(), part) != (role == auth.RoleAdmin) {
				t.Fatalf("%s: %s", role, part)
			}
		}
	}
}

func TestSuspendedCertificatesRemainVisibleButNeverOffered(t *testing.T) {
	data, _ := domainDesignFixture()
	actor := auth.SessionUser{Role: auth.RoleAdmin}
	for _, scope := range []string{"site", "desired", "subscription"} {
		suspended := data.Sites[1]
		suspended.SubscriptionID = 51
		sub := types.SubscriptionSummary{ID: 51, Status: "active"}
		switch scope {
		case "site":
			suspended.Status = "suspended"
		case "desired":
			suspended.DesiredStatus = "suspended"
		case "subscription":
			sub.Status = "suspended"
		}
		rows := certificateRows([]dashboard.Site{suspended, data.Sites[0]}, append(data.Subscriptions, sub), actor, time.Now())
		if len(rows) != 2 || rows[1].Site.ID != suspended.ID || rows[1].filterStatus() != "Suspended" || rows[1].CanIssue || rows[1].Review.Label != "Request failed" {
			t.Fatalf("%s suspension not reflected in inventory", scope)
		}
	}
}
