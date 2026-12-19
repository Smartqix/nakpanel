package web

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestComponentsRequirePositiveChecks(t *testing.T) {
	data := dashboard.Data{Capabilities: types.RuntimeCapabilities{PHPVersions: []string{"8.5"}, PHPRuntimes: []types.PHPRuntimeCapability{{Version: "8.5", Ready: false, MissingExtensions: []string{"intl"}}}}}
	view := WorkspaceView{ServerPulse: &types.ServerInventory{Services: []types.ManagedService{{ID: "web", Available: true, ActiveState: "active"}}}}
	checks := componentChecks(data, view)
	for _, check := range checks {
		if check.State == "ready" || check.State == "active" {
			t.Errorf("false positive %s", check.Name)
		}
		if check.ID == "runtime-8.5" && !strings.Contains(check.Guidance, "intl") {
			t.Error("missing extension not described")
		}
	}
	view.ManagerReady = true
	if componentChecks(data, view)[0].State != "ready" {
		t.Error("working bridge unavailable")
	}
	for _, admin := range []bool{true, false} {
		var b bytes.Buffer
		err := databaseRowActions(dashboard.Database{ID: 1, Status: "active"}, DashboardActions{CanCreateDatabase: true}, WorkspaceView{ManagerAdmin: admin}).Render(context.Background(), &b)
		if err != nil || strings.Contains(b.String(), "/1/manager") || strings.Contains(b.String(), "/tools-settings/components") != admin {
			t.Fatal("manager fallback does not respect role", err)
		}
	}
}

func TestDeploymentScopeAndPrerequisites(t *testing.T) {
	item := dashboard.Site{ID: 8, Status: "active", SubscriptionID: 4}
	policy := dashboard.SitePolicy{SiteID: 8, EffectivePolicy: types.HostingPolicy{Permissions: types.HostingPermissionPolicy{Git: true, ManagedPHPDeployments: true, Valkey: true}}}
	data := dashboard.Data{SubscriptionServices: dashboard.SubscriptionServicesData{SitePolicies: []dashboard.SitePolicy{policy}, Git: []types.GitRepository{{SiteID: 9, Branch: "private", FetchedRevision: "other"}}}}
	v := WorkspaceView{DeploymentGuide: "laravel", SupportCustomerID: 3}
	steps := launchSteps(item, data, DashboardActions{}, v)
	if len(steps) < 5 || steps[1].State != "pending" || steps[2].State != "waiting" {
		t.Fatalf("cross-site source %#v", steps)
	}
	data.SubscriptionServices.Git[0].SiteID = 8
	if launchSteps(item, data, DashboardActions{}, v)[1].State != "blocked" {
		t.Fatal("public Laravel deployment")
	}
	data.SubscriptionServices.Git[0].DeploymentMode = "disabled"
	if launchSteps(item, data, DashboardActions{}, v)[1].State != "ready" {
		t.Fatal("private source unavailable")
	}
	p := &data.SubscriptionServices.SitePolicies[0]
	p.ManagedProfile = "laravel"
	p.ManagedPHPVersion = "8.5"
	p.ActiveReleaseID = 1
	p.LatestReleaseID = 2
	p.ReleaseStatus = "failed"
	steps = launchSteps(item, data, DashboardActions{}, v)
	if steps[3].State != "failed" || !strings.Contains(steps[3].Detail, "#1") {
		t.Fatal("failed release obscured active release")
	}
	if guideURL(8, "files", v) != "/support/customers/3/sites/8/files?guide=laravel" || DeploymentGuide("../admin") != "" {
		t.Error("unexpected guide scope")
	}
	for _, guide := range []string{"blank", "zip", "git", "laravel", "wordpress"} {
		v.DeploymentGuide = guide
		var b bytes.Buffer
		if err := domainLaunch(item, types.SubscriptionSummary{}, data, DashboardActions{CanUseFileManager: true, CanUseWordPress: true}, v).Render(context.Background(), &b); err != nil || strings.Contains(b.String(), "@icon(") || !strings.Contains(b.String(), "Check progress") || strings.Contains(b.String(), `href="/sites/`) {
			t.Fatalf("bad support guide %s: %v", guide, err)
		}
	}
}
func TestSiteBackupSelection(t *testing.T) {
	now := time.Now()
	b, ok := newestSiteBackup([]dashboard.Backup{{ID: 1, SiteID: 2, CreatedAt: now}, {ID: 2, SiteID: 3, CreatedAt: now.Add(time.Hour)}, {ID: 3, SiteID: 2, CreatedAt: now.Add(-time.Hour)}}, 2)
	if !ok || b.ID != 1 {
		t.Fatal("backup from different site or older run")
	}
}
