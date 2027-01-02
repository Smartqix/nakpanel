package web

import (
	"strings"
	"testing"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	controlpolicy "github.com/nakroteck/nakpanel/internal/control/policy"
	controlquota "github.com/nakroteck/nakpanel/internal/control/quota"
	controlwordpress "github.com/nakroteck/nakpanel/internal/control/wordpress"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestWordPressPlanPresetIsAnIndependentDraft(t *testing.T) {
	caps := types.RuntimeCapabilities{WPCLIAvailable: true, DiskQuota: true, PHPVersions: []string{"8.3", "8.4", "8.5"}}
	view := WorkspaceView{Route: "plan-new", WordPressPlan: true}
	plan := planForCreate(nil, view, caps)
	p := plan.HostingPolicy
	if plan.ID != 0 || plan.IsActive || plan.LifecycleStatus != types.PlanLifecycleDraft || p.PHP.DefaultVersion != "8.4" ||
		!p.Permissions.WordPressToolkit || !p.Permissions.Backups || !p.Permissions.DNS || !p.Permissions.TLS ||
		p.Permissions.WordPressMultisite || p.Permissions.WordPressAutoUpdates || p.Resources.MaxWordPressSites != 1 ||
		p.Resources.MaxDatabaseUsers != 1 || p.Resources.MaxDatabases != 1 || p.Resources.MaxSites != 1 {
		t.Fatalf("unexpected draft: %+v", plan)
	}
	if issues := controlpolicy.ValidatePlanCapabilities(p, caps); len(issues) != 0 {
		t.Fatal(issues)
	}
	if reason := WebsiteBlock("wordpress", p, caps); reason != "" {
		t.Fatal(reason)
	}
	html := renderDrawerComponent(t, routedPlanEditor(plan, dashboard.Data{Capabilities: caps}, view, false))
	for _, want := range []string{"WordPress Starter", "preset=wordpress&amp;tab=services", `name="allow_wordpress_toolkit" value="true" checked`, `name="max_wordpress_sites"`, `name="max_database_users"`} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q", want)
		}
	}
	plain := planForCreate(nil, WorkspaceView{}, caps)
	plain.ID = 7
	view.CloneFrom = 7
	clone := planForCreate([]controlquota.Plan{plain}, view, caps)
	if plain.HostingPolicy.Permissions.WordPressToolkit || clone.HostingPolicy.Permissions.WordPressToolkit || clone.ID != 0 {
		t.Fatal("the preset must not change regular plans or clones")
	}
}

func TestWordPressPlanAdviceOnlyLinksToProviderControlsAsAdmin(t *testing.T) {
	data, _ := domainDesignFixture()
	sub := data.Subscriptions[0]
	sub.PlanID = 31
	wp := controlwordpress.Workspace{Reason: controlwordpress.ErrDisabled.Error()}
	for _, v := range []WorkspaceView{{ShowHostingControls: true}, {}, {ShowHostingControls: true, SupportCustomerID: 88}} {
		html := renderDrawerComponent(t, domainWordPress(data.Sites[0], sub, wp, v, nil))
		admin := v.ShowHostingControls && v.SupportCustomerID == 0
		for _, link := range []string{"/service-plans/31?tab=services#plan-wordpress", "/service-plans/new?preset=wordpress", "/subscriptions/20?tab=resources"} {
			if strings.Contains(html, link) != admin {
				t.Errorf("provider link %s for admin=%v", link, admin)
			}
		}
		if strings.Contains(html, "wordpress-install-dialog") {
			t.Fatal("disabled Toolkit offered installation")
		}
	}
}

func TestDomainReadinessKeepsLocalAndPublicEvidenceSeparate(t *testing.T) {
	data, actions := domainDesignFixture()
	site, sub := data.Sites[1], data.Subscriptions[0]
	site.DNSZoneMode = "parent"
	sub.MaxMailboxes = 2
	data.SubscriptionServices.MailDomains = []dashboard.MailDomain{{SiteID: 7, SubscriptionID: 20, Enabled: true, EffectiveEnabled: true, Status: "in_sync"}}
	data.Phase6.DNSZones = []dashboard.DNSZone{{ID: 17, SiteID: 1, Domain: "example.test", Mode: "primary", Status: "active", Address: "192.0.2.15", IPv6Address: "2001:db8::7", DesiredRevision: 3, AppliedRevision: 3}}
	data.Phase6.DNSRecords = []types.DNSRecord{
		{ZoneID: 17, Host: "@", Type: "A", Value: "192.0.2.50"},
		{ZoneID: 17, OwnerSiteID: 7, Host: "blog", Type: "A", Value: "192.0.2.15"},
		{ZoneID: 17, OwnerSiteID: 7, Host: "blog", Type: "AAAA", Value: "2001:0db8::7"},
	}
	data.Phase6.Backups = []dashboard.Backup{{SiteID: 7, SubscriptionID: 8, Status: "active", CreatedAt: time.Now()}}
	v := WorkspaceView{SupportCustomerID: 88, WordPress: &controlwordpress.Workspace{Available: true, Instance: &controlwordpress.Instance{SiteID: 7, InstalledVersion: "6.9", ObservedState: "healthy"}}}
	body := renderDrawerComponent(t, domainReadiness(site, sub, data, actions, v))
	for _, want := range []string{"Addresses match locally", "192.0.2.15", "2001:db8::7", "Request failed", "DNS applied locally", "None recorded", "PHP 8.4", "Runtime ready", "Installed", "6.9"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q in %s", want, body)
		}
	}
	for _, path := range []string{"?tab=dns", "?tab=ssl", "?tab=mail", "?tab=backups", "?tab=php", "/wordpress"} {
		if !strings.Contains(body, "/support/customers/88/sites/7"+path) {
			t.Errorf("missing scoped %q", path)
		}
	}
	if strings.Contains(body, "192.0.2.50") || strings.Contains(body, "verify=public") {
		t.Fatal("parent IP or unsolicited probe")
	}
	data.Phase6.DNSRecords[2].Value = "2001:db8::8"
	if label, _ := domainAddressReadiness(site, data); label != "Review hosting IPs" {
		t.Error(label)
	}
	data.Phase6.DNSZones[0].AppliedRevision = 2
	if label, _ := domainAddressReadiness(site, data); label != "Zone update pending" {
		t.Error(label)
	}
	data.ServiceLoadError, data.CapabilityLoadError, data.Phase6Error = "private", "private", "private"
	body = renderDrawerComponent(t, domainReadiness(site, sub, data, actions, WorkspaceView{}))
	if strings.Count(body, "Status unavailable") < 4 || strings.Contains(body, "private") || strings.Contains(body, "Runtime ready") {
		t.Error(body)
	}
}

func TestDomainReadinessFollowsDeliveryMode(t *testing.T) {
	data, actions := domainDesignFixture()
	site := data.Sites[0]
	for _, mode := range []string{"alias", "forward", "static", "spa", "mail", "dns"} {
		site.Delivery.Mode = mode
		html := renderDrawerComponent(t, domainReadiness(site, data.Subscriptions[0], data, actions, WorkspaceView{}))
		if strings.Contains(html, "WordPress") || strings.Contains(html, "?tab=php") || !strings.Contains(html, "?tab=dns") ||
			strings.Contains(html, "?tab=ssl") == site.Delivery.NoWebsite() || strings.Contains(html, "?tab=mail") != (mode == "mail" || mode == "static" || mode == "spa") {
			t.Errorf("incorrect tools for %s: %s", mode, html)
		}
	}
}

func TestWordPressInstallRequiresDatabaseCapacityButDiscoveryRemainsAvailable(t *testing.T) {
	data := wordpressRenderData()
	wp := controlwordpress.Workspace{Available: true, Policy: wordpressPolicy()}
	wp.Policy.Resources.MaxDatabaseUsers = 0
	v := WorkspaceView{Route: "site-detail", DetailID: 7, Tab: "wordpress", WordPress: &wp}
	body := renderPhase30Page(t, data, v)
	if strings.Contains(body, "wordpress-install-dialog") || !strings.Contains(body, "database user") || !strings.Contains(body, "Discover installation") {
		t.Fatal("missing database user must block install only")
	}
	wp.Instance = &controlwordpress.Instance{ObservedState: "removed", DesiredState: "absent"}
	if strings.Contains(renderPhase30Page(t, data, v), "wordpress-install-dialog") {
		t.Fatal("reinstall can bypass limits")
	}
}
