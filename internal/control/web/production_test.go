package web

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/control/quota"
	"github.com/nakroteck/nakpanel/internal/control/readiness"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestProductionReadinessCheckTime(t *testing.T) {
	at := time.Date(2027, 1, 2, 2, 3, 4, 0, time.UTC)
	var buf bytes.Buffer
	if err := productionReadiness(dashboard.Data{}, readiness.Report{At: at}).Render(t.Context(), &buf); err != nil {
		t.Fatal(err)
	}
	if html := buf.String(); strings.Contains(html, "@exactTime") || !strings.Contains(html, `Checked <time datetime="2027-01-02T02:03:04Z">`+formatTime(at)+"</time>") {
		t.Fatal("service checks must render the report time, even without any dated rows")
	}
}

func TestReadinessSubscriptionLimits(t *testing.T) {
	caps := types.RuntimeCapabilities{WPCLIAvailable: true, PHPVersions: []string{"8.3", "8.4", "8.5"}}
	plan := planForCreate(nil, WorkspaceView{Route: "plan-new", WordPressPlan: true}, caps)
	plan.ID, plan.IsActive = 5, true
	base := &plan.HostingPolicy
	base.Permissions.Mail, base.Mail.Enabled = true, true
	base.Mail.ExternalRecipientsPerHour = 130
	base.Resources.MaxBackups, base.Resources.BackupStorageMB = 8, 4096
	effective := *base
	effective.Resources.MaxBackups = 24
	effective.Permissions.Staging = true
	sub := types.SubscriptionSummary{ID: 3, SubscriptionName: "Website", PlanID: 5, CustomerID: 10, PlanName: plan.Name, Status: "active", SetupPolicy: &effective, AddonIDs: []int64{42}}
	data := dashboard.Data{Capabilities: caps, Plans: []quota.Plan{plan}, Subscriptions: []types.SubscriptionSummary{sub,
		{Status: "active", ID: 4, SubscriptionName: "Unknown"},
		{Status: "active", Deleting: true, SubscriptionName: "Removing"},
		{Status: "suspended", SubscriptionName: "Inactive"}}}
	report := readiness.Report{At: time.Now(), MailByCustomer: map[int64]types.MailSendingStatus{10: {Limit: 60}}}
	html := renderDrawerComponent(t, productionReadiness(data, report))
	for _, want := range []string{"8 slots · 4 GB", "24 slots · 4 GB", "130 shared", "60 shared", "Manual updates · Staging", "Add-ons (1)", "Unavailable", "/subscriptions/3?tab=resources", "plan-check-5"} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(html, "Removing") || strings.Contains(html, "Inactive") || strings.Count(html, "8 slots") != 1 || effective.Mail.ExternalRecipientsPerHour != 130 {
		t.Fatal("incorrect scope or mutated subscription")
	}
	report.MailByCustomer[10] = types.MailSendingStatus{Paused: true}
	data.Capabilities.WPCLIAvailable = false
	html = renderDrawerComponent(t, productionReadiness(data, report))
	if !strings.Contains(html, "Sending paused") || !strings.Contains(html, "WP-CLI is unavailable") {
		t.Error("blocked services must be visible")
	}
	data.CapabilityLoadError = "unavailable"
	if !strings.Contains(renderDrawerComponent(t, productionReadiness(data, report)), "Runtime checks unavailable") {
		t.Error("missing runtime checks")
	}
}

func TestReadinessEmptyRows(t *testing.T) {
	report := readiness.Report{At: time.Now()}
	data := dashboard.Data{Plans: []quota.Plan{{IsActive: false}}}
	html := renderDrawerComponent(t, productionReadiness(data, report))
	if !strings.Contains(html, "No service checks were reported") || !strings.Contains(html, "No active hosting plans") {
		t.Error("empty readiness tables need a next step")
	}
	data.PlanLoadError = "failed"
	html = renderDrawerComponent(t, productionReadiness(data, report))
	if strings.Contains(html, "No active hosting plans") || !strings.Contains(html, "Plan settings could not be read") {
		t.Error("a failed plan lookup must not appear to be empty")
	}
}

func TestReadinessNavigation(t *testing.T) {
	for _, admin := range []bool{true, false} {
		view := WorkspaceView{ShowHostingControls: admin}
		plan := quota.Plan{ID: 55, IsActive: true}
		html := renderDrawerComponent(t, routedPlanEditor(plan, dashboard.Data{}, view, false))
		if strings.Contains(html, "/tools-settings/readiness#plan-check-55") != admin {
			t.Fatalf("unexpected plan navigation for admin=%t", admin)
		}
	}
}
