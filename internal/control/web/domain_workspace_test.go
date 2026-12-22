package web

import (
	"bytes"
	"context"
	"database/sql"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/control/operations"
	controlquota "github.com/nakroteck/nakpanel/internal/control/quota"
	"github.com/nakroteck/nakpanel/internal/types"
)

func domainDesignFixture() (dashboard.Data, DashboardActions) {
	return dashboard.Data{
		Sites: []dashboard.Site{
			{ID: 1, Domain: "example.test", SubscriptionID: 20, Status: "active", DesiredStatus: "active", PHPVersion: "8.4", TLSStatus: "active"},
			{ID: 7, Domain: "blog.example.test", ParentSiteID: 1, SubscriptionID: 20, Status: "active", DesiredStatus: "active", PHPVersion: "8.4", TLSStatus: "failed", TLSLastError: "HTTP validation returned 403"},
		},
		Subscriptions: []types.SubscriptionSummary{{ID: 20, PrimarySiteID: 1, CustomerID: 88, CustomerName: "Example customer", Status: "active", PlanName: "Business", SubscriptionName: "Main hosting", MaxSites: 5, DomainsUsed: 1, MaxSubdomains: 5, PHPAllowlist: "8.4", DefaultPHPVersion: "8.4", AllowTLS: true, AllowDNS: true, AllowBackups: true}},
		Capabilities:  types.RuntimeCapabilities{PHPVersions: []string{"8.4"}, ACMEAvailable: true},
	}, DashboardActions{CanCreateSite: true, CanUseWordPress: true, CanUseFileManager: true}
}

func TestHostingViewsShowLastSuccessfulWebsiteCheck(t *testing.T) {
	data, actions := domainDesignFixture()
	data.Sites[0].LastSuccessfulWebsiteCheck = dashboard.NullableTime{
		Time:  time.Date(2026, 11, 22, 23, 45, 16, 0, time.FixedZone("EST", -5*60*60)),
		Valid: true,
	}
	// A previous success is still historical evidence after suspension.
	data.Sites[0].Status = "suspended"
	user := auth.SessionUser{Role: auth.RoleAdmin}
	view := WorkspaceView{DetailID: 1, Tab: "overview"}
	for _, tc := range []struct {
		name      string
		page      templ.Component
		wantEmpty bool
	}{
		{"domain inventory", routedSites(user, data.Sites, data.Subscriptions, actions, view), true},
		{"domain header and child list", routedSiteDetail(user, data, actions, view), true},
		{"recent websites", siteRows(data.Sites, view), true},
		{"subscription domain", subscriptionDomainBlock(data.Sites[0], data, view), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var html bytes.Buffer
			if err := tc.page.Render(context.Background(), &html); err != nil {
				t.Fatal(err)
			}
			body := html.String()
			want := 1
			if tc.name == "domain inventory" {
				want = 2 // Cards and table each show this site.
			}
			if strings.Count(body, `Last successful website check: <time datetime="2026-11-23T04:45:16Z">23 Nov 2026 04:45:16 UTC</time>`) != want {
				t.Fatal("missing labelled, machine-readable UTC time for the suspended website")
			}
			if got := strings.Contains(body, "Last successful website check: <span>None recorded</span>"); got != tc.wantEmpty {
				t.Errorf("missing-check label present = %t, want %t", got, tc.wantEmpty)
			}
		})
	}
}

func TestDomainDesignHeaderGroupsActionsAndUsesOneStatusStrip(t *testing.T) {
	data, actions := domainDesignFixture()
	var out bytes.Buffer
	err := routedSiteDetail(auth.SessionUser{Role: auth.RoleAdmin}, data, actions, WorkspaceView{DetailID: 1, Tab: "overview", CSRFToken: "csrf"}).Render(context.Background(), &out)
	if err != nil {
		t.Fatal(err)
	}
	body := out.String()
	for _, want := range []string{"np-domain-header-actions", "data-np-domain-context", "np-domain-status-strip", "Files &amp; access", "Hosting &amp; security", "Applications &amp; data", "Domain services", "Resource usage", "Shared across this subscription", "data-np-domain-subdomains"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing design contract %q", want)
		}
	}
	for _, unwanted := range []string{"np-v2-domain-primary", "np-domain-commandbar"} {
		if strings.Contains(body, unwanted) {
			t.Errorf("duplicated legacy status/actions: %s", unwanted)
		}
	}
	if strings.Count(body, "np-domain-status-strip") != 1 {
		t.Fatal("status strip must appear exactly once")
	}
	if !strings.Contains(body, "Example customer") {
		t.Fatal("customer context is missing")
	}
}

func TestDomainDesignChildContextAndSupportRoutes(t *testing.T) {
	data, actions := domainDesignFixture()
	var out bytes.Buffer
	err := routedSiteDetail(auth.SessionUser{Role: auth.RoleAdmin}, data, actions, WorkspaceView{DetailID: 7, Tab: "overview", SupportCustomerID: 88}).Render(context.Background(), &out)
	if err != nil {
		t.Fatal(err)
	}
	body := out.String()
	for _, want := range []string{"Parent domain:", "/support/customers/88/sites/1", "/support/customers/88/sites/7?tab=ssl", "np-domain-parent-context", "np-domain-overview-tools", "/support/customers/88/sites/7/applications", "/support/customers/88/sites/7/redis", "data-np-domain-ssl-review", "SSL validation", "HTTP validation returned 403", "/support/customers/88/sites/7/setup/retry-ssl"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(body, "Add subdomain") || strings.Contains(body, "subdomain-dialog-7") {
		t.Fatal("nested child creation is exposed")
	}
	if strings.Contains(body, "Public DNS does not yet resolve") {
		t.Fatal("SSL cause must not be guessed")
	}
}

func TestDomainDesignSuspensionAndMissingUsageRemainHonest(t *testing.T) {
	data, actions := domainDesignFixture()
	data.Subscriptions[0].Status = "suspended"
	var out bytes.Buffer
	if err := routedSiteDetail(auth.SessionUser{Role: auth.RoleClient}, data, actions, WorkspaceView{DetailID: 1, Tab: "overview"}).Render(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "Add subdomain") {
		t.Fatal("inactive subscription offers creation")
	}
	if !strings.Contains(out.String(), "Not measured") {
		t.Fatal("unknown disk use must not be invented as zero")
	}
}

func TestDomainDesignCompactListPreservesFiltersAndHierarchy(t *testing.T) {
	data, actions := domainDesignFixture()
	var out bytes.Buffer
	if err := routedSites(auth.SessionUser{Role: auth.RoleAdmin}, data.Sites, data.Subscriptions, actions, WorkspaceView{}).Render(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"np-domain-inventory", "Service status", "Find a domain", `data-np-list-filter="subscription"`, `data-subscription="20"`, "Subdomain of example.test", "data-np-list-row"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestDomainDesignCreationFieldsHaveFixedSuffixAndNoBrowserOwnership(t *testing.T) {
	data, _ := domainDesignFixture()
	var out bytes.Buffer
	if err := routedSubdomainDialog(data.Sites[0], data.Subscriptions[0], data.Capabilities, WorkspaceView{}).Render(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"np-domain-create-dialog", "np-domain-name-field", "data-np-subdomain-suffix", "np-domain-form-body", "Parent domain", "np-domain-dialog-notice", "np-dialog-actions"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, forbidden := range []string{`name="subscription_id"`, `name="domain"`, `name="php_version"`} {
		if strings.Contains(out.String(), forbidden) {
			t.Errorf("ownership/runtime must remain derived: %s", forbidden)
		}
	}
}

func TestDomainDesignAssetsAreEmbeddedAndNeverListDirectories(t *testing.T) {
	for _, asset := range []string{"/domains.css", "/domains.js", "/fonts/inter-variable.woff2"} {
		out := httptest.NewRecorder()
		StaticHandler().ServeHTTP(out, httptest.NewRequest("GET", asset, nil))
		if out.Code != 200 {
			t.Errorf("%s: status %d", asset, out.Code)
		}
	}
	for _, asset := range []string{"/", "/fonts/", "/fonts/../domains.css"} {
		out := httptest.NewRecorder()
		StaticHandler().ServeHTTP(out, httptest.NewRequest("GET", asset, nil))
		if out.Code != 404 {
			t.Errorf("%s must not expose files: %d", asset, out.Code)
		}
	}
}

func TestDomainDesignDrawerGroupsScopedToolsWithIcons(t *testing.T) {
	var out bytes.Buffer
	if err := domainNavigation(7, "git", WorkspaceView{SupportCustomerID: 88}, true, "blog.example.test").Render(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"np-domain-drawer-group", "Hosting &amp; security", "Files &amp; access", "Applications &amp; data", "Developer tools", "/support/customers/88/sites/7/git", "aria-current=\"page\""} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing drawer contract %q", want)
		}
	}
}

func TestDomainInventoryDynamicCardsAndViewSwitcher(t *testing.T) {
	data, actions := domainDesignFixture()
	var out bytes.Buffer
	if err := routedSites(auth.SessionUser{Role: auth.RoleAdmin}, data.Sites, data.Subscriptions, actions, WorkspaceView{Route: "sites"}).Render(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	body := out.String()
	for _, want := range []string{
		`data-np-domain-filters`,
		`data-np-domain-clear`,
		`aria-controls="domain-filters"`,
		`id="domain-filters"`,
		`>DNS</a>`,
		`data-np-domain-view="cards"`,
		`data-np-domain-view="table"`,
		`class="np-domain-dynamic-list"`,
		`data-np-domain-cards-panel`,
		`<details class="np-domain-card" data-np-domain-card`,
		`<tr data-np-list-row data-site-id="1" data-site-url="/sites/1"`,
		`data-site-id="1"`,
		`data-site-url="/sites/1"`,
		`data-np-domain-card-body`,
		`Loading domain tools...`,
		`data-np-domain-table-panel`,
		`>Open</a>`,
		`>Files</a>`,
		`>PHP</a>`,
		`>SSL</a>`,
		`>Mail</a>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("domain inventory missing %q", want)
		}
	}
	if got := strings.Count(body, `data-np-list-row`); got != len(data.Sites) {
		t.Errorf("data-np-list-row count = %d, want %d (cards must not double-count)", got, len(data.Sites))
	}
}

func TestDomainQuickSwitcherAndCardToolsFragment(t *testing.T) {
	data, actions := domainDesignFixture()
	data.SubscriptionUsage = []types.SubscriptionUsage{{SubscriptionID: 20, DiskBytes: 256 * 1024 * 1024, Complete: true}}
	data.Subscriptions[0].DiskMB = 1024

	var headerOut bytes.Buffer
	if err := routedSiteDetail(auth.SessionUser{Role: auth.RoleAdmin}, data, actions, WorkspaceView{Route: "site-detail", DetailID: 1, Tab: "overview"}).Render(context.Background(), &headerOut); err != nil {
		t.Fatal(err)
	}
	header := headerOut.String()
	for _, want := range []string{`class="np-domain-switcher"`, `data-np-domain-menu`, `Switch domain`, `/sites/1`, `/sites/7`, `blog.example.test`} {
		if !strings.Contains(header, want) {
			t.Errorf("domain header switcher missing %q", want)
		}
	}

	var toolsOut bytes.Buffer
	if err := domainCardToolsFragment(data.Sites[0], data.Subscriptions[0], data, actions, WorkspaceView{Route: "sites"}).Render(context.Background(), &toolsOut); err != nil {
		t.Fatal(err)
	}
	tools := toolsOut.String()
	for _, want := range []string{`class="np-domain-card-tools"`, `href="/sites/1/applications"`, `href="/sites/1/redis"`, `Files &amp; access`, `Hosting &amp; security`, `Applications &amp; data`, `Domain services`, `256 MB / 1 GB`, `1/5`} {
		if !strings.Contains(tools, want) {
			t.Errorf("domainCardToolsFragment missing %q", want)
		}
	}
}

func TestHomeCockpitSectionsForAdminAndClient(t *testing.T) {
	data, actions := domainDesignFixture()
	actions.CanManageQuotas = true
	data.Subscriptions[0].DomainsUsed = 5
	data.Subscriptions[0].MaxSites = 5
	view := WorkspaceView{
		Route:            "dashboard",
		ServerPulseFresh: true,
		ServerPulse: &types.ServerInventory{
			Hostname:      "host.example.test",
			UptimeSeconds: 90061,
			CPUCount:      4,
			LoadAverage:   []float64{0.42},
			Memory:        types.MemoryInventory{TotalBytes: 8 * 1024 * 1024 * 1024, AvailableBytes: 6 * 1024 * 1024 * 1024},
			Filesystems:   []types.FilesystemState{{Mountpoint: "/", TotalBytes: 100 * 1024 * 1024 * 1024, AvailableBytes: 75 * 1024 * 1024 * 1024}},
			Services: []types.ManagedService{
				{ID: "web", Available: true, ActiveState: "active"},
				{ID: "mariadb", Available: true, ActiveState: "active"},
				{ID: "dns", Available: true, ActiveState: "active"},
				{ID: "mail", Available: true, ActiveState: "inactive"},
				{ID: "php-8.4", Available: true, ActiveState: "active"},
			},
		},
		Operations: operations.Page{
			Counts: operations.Counts{OpenIssues: 1},
			Issues: []operations.Issue{{ID: 44, Title: "Backup overdue", Target: "example.test", Summary: "Missed schedule", State: "open", Severity: "critical"}},
		},
	}

	var adminOut bytes.Buffer
	if err := routedDashboard(auth.SessionUser{Role: auth.RoleAdmin}, data, actions, view).Render(context.Background(), &adminOut); err != nil {
		t.Fatal(err)
	}
	adminHTML := adminOut.String()
	for _, want := range []string{
		`class="np-quick-actions"`,
		`Add website`, `Add subscription`, `Add customer`, `Tools &amp; Settings`,
		`data-np-cockpit-pulse`, `0.42 (4 CPU)`, `25%`, `1d 1h`, `data-np-pulse-service="web"`, `data-np-pulse-service="php-8.5"`,
		`class="np-panel np-cockpit-attention"`, `data-np-op-detail="issues" data-np-op-id="44"`, `Backup overdue`,
		`<h2>Recent websites</h2>`, `/sites/1/files`, `/sites/1?tab=php`, `/sites/1?tab=ssl`, `/sites/1?tab=databases`, `/sites/1?tab=mail`,
	} {
		if !strings.Contains(adminHTML, want) {
			t.Errorf("admin cockpit missing %q", want)
		}
	}

	var clientOut bytes.Buffer
	if err := routedDashboard(auth.SessionUser{Role: auth.RoleClient}, data, actions, WorkspaceView{Route: "dashboard"}).Render(context.Background(), &clientOut); err != nil {
		t.Fatal(err)
	}
	clientHTML := clientOut.String()
	if strings.Contains(clientHTML, `data-np-cockpit-pulse`) {
		t.Fatal("client dashboard must not render admin system pulse")
	}
	for _, want := range []string{`class="np-quick-actions"`, `Account &amp; Usage`, `<h2>Recent websites</h2>`} {
		if !strings.Contains(clientHTML, want) {
			t.Errorf("client cockpit missing %q", want)
		}
	}
}

func TestDirtyBarInlineTogglesAndFileEditorDrawer(t *testing.T) {
	data, actions := domainDesignFixture()
	actions.CanIssueCertificate = true
	data.SubscriptionServices.SitePolicies = []dashboard.SitePolicy{{SiteID: 1, EffectivePolicy: types.HostingPolicy{}}}
	view := WorkspaceView{Route: "site-detail", DetailID: 1, CSRFToken: "csrf"}

	for _, tc := range []struct {
		name string
		comp templ.Component
		want []string
	}{
		{"web-server dirty bar", domainWebServer(data.Sites[0], data, view), []string{`data-np-dirty-bar`, `data-np-dirty-reset`, `Unsaved changes`}},
		{"php dirty bar", domainPHPSettings(auth.SessionUser{Role: auth.RoleAdmin}, data.Sites[0], data.Subscriptions[0], data, view), []string{`data-np-dirty-bar`, `data-np-dirty-reset`, `Unsaved changes`}},
		{"plan dirty bar", routedPlanEditor(controlquota.Plan{ID: 10, Name: "Business"}, data, WorkspaceView{Route: "plan-detail", DetailID: 10}, false), []string{`data-np-dirty-bar`, `data-np-dirty-reset`, `Unsaved changes`}},
		{"ssl inline toggle", domainSSL(auth.SessionUser{Role: auth.RoleAdmin}, data.Sites[0], nil, data.Subscriptions[0], actions, view), []string{`data-np-inline-toggle`, `action="/sites/1/tls-auto-renew"`, `name="tls_auto_renew" value="true"`, `data-np-inline-status`, `np-inline-fallback-submit`}},
		{"hosting inline toggle", routedSiteDetail(auth.SessionUser{Role: auth.RoleAdmin}, data, actions, WorkspaceView{Route: "site-detail", DetailID: 1, Tab: "hosting"}), []string{`data-np-inline-toggle`, `name="inline_toggle" value="https_redirect"`, `name="desired_https_redirect"`}},
		{"file manager drawer", routedFileManager(WorkspaceView{Route: "site-files", FileManager: &FileManagerView{SiteID: 1, Domain: "example.test", Entries: []types.FileEntry{{Name: "index.php", Path: "index.php", Kind: types.FileKindFile, Editable: true}}}}), []string{`id="np-file-editor-drawer"`, `data-np-editor-drawer-body`, `data-file-name="index.php"`, `data-editable="true"`, `data-edit-url="/sites/1/files/edit?path=index.php"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := tc.comp.Render(context.Background(), &out); err != nil {
				t.Fatal(err)
			}
			for _, w := range tc.want {
				if !strings.Contains(out.String(), w) {
					t.Errorf("%s missing %q", tc.name, w)
				}
			}
		})
	}
}

func TestPleskSubscriptionOnboardingRenderAndDrawer(t *testing.T) {
	data := dashboard.Data{
		Customers: []types.Customer{
			{ID: 88, Email: "owner@example.test", DisplayName: "Alice Owner", Company: "Acme Corp", Status: "active"},
		},
		Plans: []controlquota.Plan{
			{
				ID: 10, Name: "Starter", IsActive: true,
				PriceCents: sql.NullInt64{Int64: 1900, Valid: true},
				DiskMB:     10240, MaxSites: 3, MaxDatabases: 5, MaxMailboxes: 10, MaxBackups: 7, BandwidthMB: 102400,
				AllowTLS: true, AllowDNS: true, AllowSSH: false, AllowBackups: true,
				PHPAllowlist: "8.4,8.3", DefaultPHPVersion: "8.4",
			},
			{
				ID: 11, Name: "Basic No-TLS", IsActive: true,
				DiskMB: 2048, MaxSites: 1, MaxDatabases: 1, MaxMailboxes: 0, MaxBackups: 1, BandwidthMB: 20480,
				AllowTLS: false, AllowDNS: false, AllowSSH: false, AllowBackups: false,
				PHPAllowlist: "8.3", DefaultPHPVersion: "8.3",
			},
		},
		Capabilities: types.RuntimeCapabilities{PHPVersions: []string{"8.3", "8.4"}, ACMEAvailable: true},
	}
	actions := DashboardActions{CanManageQuotas: true, CanCreateSite: true}
	admin := auth.SessionUser{Role: auth.RoleAdmin}

	// 1. Full /subscriptions/new onboarding page
	pageHTML := renderDrawerComponent(t, routedSubscriptionOnboarding(data, WorkspaceView{Route: "subscription-new", DetailID: 88, CSRFToken: "fresh-csrf"}))
	if strings.Contains(pageHTML, "system_username") {
		t.Fatal("onboarding must not render dead system_username field")
	}
	for _, want := range []string{
		`class="np-onboarding-layout"`,
		`action="/subscriptions/onboard"`,
		`data-np-onboarding`,
		`data-np-onboarding-error`,
		`name="create_site" value="true" checked data-np-create-first-site`,
		`name="domain"`,
		`data-np-onboarding-domain`,
		`name="secure_with_ssl" value="true" checked data-np-onboarding-ssl`,
		`data-np-onboarding-ssl-note`,
		`name="subscription_name"`,
		`data-np-onboarding-name`,
		`data-np-onboarding-plan`,
		`data-plan-name="Starter"`,
		`data-price="$19.00 / mo"`,
		`data-disk="10 GB"`,
		`data-sites="3"`,
		`data-databases="5"`,
		`data-mailboxes="10"`,
		`data-backups="7"`,
		`data-bandwidth="100 GB"`,
		`data-allow-tls="true"`,
		`data-default-php="8.4"`,
		`data-php-versions="8.3,8.4"`,
		`class="np-onboarding-advanced"`,
		`name="php_version" data-np-onboarding-php`,
		`data-np-customer-filter`,
		`data-np-customer-select`,
		`data-search="#88 alice owner acme corp owner@example.test"`,
		`data-np-onboarding-login-toggle`,
		`data-np-onboarding-password-wrap>Password`,
		`data-np-toggle-password`,
		`data-np-generate-password`,
		`data-np-copy-password`,
		`data-np-onboarding-summary`,
		`data-np-summary-domain`,
		`data-np-summary-ssl`,
		`data-np-summary-name`,
		`data-np-summary-owner`,
		`data-np-summary-plan`,
		`data-np-summary-price`,
		`data-np-summary-disk`,
		`data-np-summary-sites`,
		`data-np-summary-databases`,
		`data-np-summary-mailboxes`,
		`data-np-summary-backups`,
		`data-np-summary-bandwidth`,
		`data-np-summary-php`,
		`data-np-summary-caps`,
		`System account: Auto-assigned isolated Linux user`,
	} {
		if !strings.Contains(pageHTML, want) {
			t.Errorf("/subscriptions/new missing %q", want)
		}
	}

	// 2. Slide-over drawer contract and visibility rules on /dashboard, /subscriptions, and /customers/{id}
	for _, route := range []string{"dashboard", "subscriptions", "customer-detail"} {
		t.Run("drawer-"+route, func(t *testing.T) {
			view := WorkspaceView{Route: route, DetailID: 88, CSRFToken: "fresh-csrf"}
			fullHTML := renderDrawerComponent(t, RoutedDashboardPage("Panel", admin, data, actions, view))
			requireDrawer(t, fullHTML, "subscription-onboarding-dialog", "/subscriptions/onboard",
				`class="np-dialog np-drawer np-dialog-wide np-onboarding-drawer"`,
				`aria-labelledby="subscription-onboarding-dialog-title"`,
				`value="fresh-csrf"`,
				`data-np-onboarding-summary`,
			)
			if strings.Contains(fullHTML, "system_username") {
				t.Fatal("onboarding drawer must not render system_username")
			}
			if !strings.Contains(fullHTML, `data-np-dialog-open="subscription-onboarding-dialog"`) {
				t.Errorf("route %s missing Add subscription drawer trigger", route)
			}
			if route == "customer-detail" && !strings.Contains(fullHTML, `data-np-dialog-prefill="{&#34;customer_id&#34;:88}"`) {
				t.Errorf("customer-detail missing customer_id prefill on Add subscription trigger")
			}
			fragHTML := renderDrawerComponent(t, RoutedFragment("Panel", admin, data, actions, view))
			if !strings.Contains(fragHTML, `<template data-np-shell="subscription-onboarding-dialog">`) {
				t.Errorf("fragment for %s missing subscription-onboarding-dialog shell template", route)
			}
		})
	}

	// 3. Drawer omitted for non-provider, support view, missing permission, or unrelated route
	for _, tc := range []struct {
		name    string
		user    auth.SessionUser
		actions DashboardActions
		view    WorkspaceView
	}{
		{"client", auth.SessionUser{Role: auth.RoleClient}, actions, WorkspaceView{Route: "subscriptions"}},
		{"support view", admin, actions, WorkspaceView{Route: "subscriptions", SupportCustomerID: 88}},
		{"without manage quotas", admin, DashboardActions{}, WorkspaceView{Route: "subscriptions"}},
		{"sites route", admin, actions, WorkspaceView{Route: "sites"}},
	} {
		t.Run("no-drawer-"+tc.name, func(t *testing.T) {
			html := renderDrawerComponent(t, RoutedDashboardPage("Panel", tc.user, data, tc.actions, tc.view))
			if strings.Contains(html, `id="subscription-onboarding-dialog"`) {
				t.Errorf("%s must not render subscription-onboarding-dialog", tc.name)
			}
		})
	}
}

func TestSubscriptionOnboardingEdgeCasesAndSupportViewLinks(t *testing.T) {
	if got := onboardingInitialSSLLabel(controlquota.Plan{}, false, false); got != "—" {
		t.Fatalf("onboardingInitialSSLLabel(!hasPlan) = %q, want %q", got, "—")
	}

	admin := auth.SessionUser{Role: auth.RoleAdmin}

	// 1. Zero active plans renders blocking gate, link to /service-plans/new, disabled submit, and "—" SSL summary
	noPlanData := dashboard.Data{
		Customers: []types.Customer{{ID: 88, Email: "owner@example.test", DisplayName: "Alice Owner"}},
	}
	noPlanHTML := renderDrawerComponent(t, routedSubscriptionOnboarding(noPlanData, WorkspaceView{Route: "subscription-new"}))
	for _, want := range []string{
		`data-np-onboarding-no-plans`,
		`No active service plans are available.`,
		`href="/service-plans/new"`,
		`<button type="submit" disabled>Create subscription</button>`,
		`data-np-summary-ssl>—</dd>`,
		`<option value="">Plan default</option>`,
	} {
		if !strings.Contains(noPlanHTML, want) {
			t.Errorf("zero-plans onboarding missing %q", want)
		}
	}

	// 2. Zero customers defaults to new mode without SSR required/disabled traps
	zeroCustomerData := dashboard.Data{
		Resellers: []types.Reseller{{ID: 91, DisplayName: "Partner Co", Company: "Partner Hosting"}},
		Plans: []controlquota.Plan{
			{ID: 10, Name: "NoTLS", IsActive: true, ResellerID: 91, AllowTLS: false, PHPAllowlist: "8.4", DefaultPHPVersion: "8.4"},
		},
		Capabilities: types.RuntimeCapabilities{PHPVersions: []string{"8.4"}},
	}
	zeroCustHTML := renderDrawerComponent(t, routedSubscriptionOnboarding(zeroCustomerData, WorkspaceView{Route: "subscription-new"}))
	for _, want := range []string{
		`value="new" checked`,
		`data-np-customer-mode="existing" hidden`,
		`<div class="np-onboarding-fields" data-np-customer-mode="new">`,
		`data-reseller-id="91"`,
		`NoTLS (Partner Hosting)`,
		`data-np-onboarding-plan-gate`,
		`name="secure_with_ssl" value="true" disabled data-np-onboarding-ssl`,
		`<small class="np-form-help" data-np-onboarding-ssl-note>This service plan does not include SSL/TLS management.</small>`,
		`<select name="customer_id" data-np-customer-select>`,
		`data-np-onboarding-domain>`,
		`data-np-onboarding-name>`,
		`data-np-generated-password>`,
	} {
		if !strings.Contains(zeroCustHTML, want) {
			t.Errorf("zero-customer / no-TLS onboarding missing %q", want)
		}
	}
	for _, forbidden := range []string{
		`name="customer_mode" value="existing" checked`,
		`data-np-customer-mode="new" hidden`,
		`data-np-onboarding-domain required`,
		`data-np-onboarding-name required`,
		`data-np-customer-select required`,
		`data-np-generated-password disabled`,
	} {
		if strings.Contains(zeroCustHTML, forbidden) {
			t.Errorf("zero-customer onboarding must not emit %q", forbidden)
		}
	}

	// 3. Support view customer detail omits Add subscription & /support/.../subscriptions/new 404 link;
	// non-support customer detail attaches drawer opener + prefill to empty state
	custData := dashboard.Data{
		Customers: []types.Customer{{ID: 88, Email: "owner@example.test", DisplayName: "Alice Owner", Status: "active"}},
	}
	supportHTML := renderDrawerComponent(t, routedCustomerDetail(custData, admin, WorkspaceView{Route: "customer-detail", DetailID: 88, SupportCustomerID: 88}))
	if strings.Contains(supportHTML, "Add subscription") || strings.Contains(supportHTML, "/subscriptions/new") {
		t.Fatalf("support view customer detail must not render Add subscription links")
	}
	normalCustHTML := renderDrawerComponent(t, routedCustomerDetail(custData, admin, WorkspaceView{Route: "customer-detail", DetailID: 88}))
	if strings.Count(normalCustHTML, `data-np-dialog-open="subscription-onboarding-dialog"`) != 2 ||
		strings.Count(normalCustHTML, `data-np-dialog-prefill="{&#34;customer_id&#34;:88}"`) != 2 {
		t.Fatalf("customer detail header and empty state must both wire onboarding drawer + customer_id prefill")
	}
}

func TestDomainInventoryEmptyStateShowsSingleCardWithoutOrphanTable(t *testing.T) {
	_, actions := domainDesignFixture()
	var out bytes.Buffer
	if err := routedSites(auth.SessionUser{Role: auth.RoleAdmin}, nil, nil, actions, WorkspaceView{Route: "sites"}).Render(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	html := out.String()
	for _, want := range []string{
		`np-domain-empty-card`,
		`np-empty-state`,
		`No domains yet`,
		`Add domain`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("empty domain inventory missing %q", want)
		}
	}
	for _, forbidden := range []string{
		`np-domain-inventory-table`,
		`No domains match these filters.`,
	} {
		if strings.Contains(html, forbidden) {
			t.Errorf("empty domain inventory must not render %q", forbidden)
		}
	}
}

func TestServiceToolsAcrossDomainEntryPoints(t *testing.T) {
	for _, mode := range []string{"static", "spa", "alias", "forward", "mail", "dns"} {
		t.Run(mode, func(t *testing.T) {
			data, actions := domainDesignFixture()
			data.Sites = data.Sites[:1]
			data.Sites[0].Delivery = types.WebDelivery{Mode: mode}
			item, sub := data.Sites[0], data.Subscriptions[0]
			view := WorkspaceView{DetailID: item.ID, Tab: "hosting"}
			for name, c := range map[string]templ.Component{
				"dashboard":    siteRows(data.Sites, view),
				"subscription": subscriptionDomainBlock(item, data, view),
				"expanded":     domainCardToolsFragment(item, sub, data, actions, view),
				"settings":     routedSiteDetail(auth.SessionUser{Role: auth.RoleAdmin}, data, actions, view),
			} {
				var out bytes.Buffer
				if err := c.Render(context.Background(), &out); err != nil {
					t.Fatal(err)
				}
				html := out.String()
				if strings.Contains(html, "?tab=php") || strings.Contains(html, "?tab=databases") || strings.Contains(html, "PHP 8.4") || !strings.Contains(html, "?tab=dns") {
					t.Errorf("%s has incorrect tools for %s", name, mode)
				}
				if item.Delivery.NoWebsite() && (strings.Contains(html, "?tab=ssl") || strings.Contains(html, "Issue certificate") || strings.Contains(html, "Save HTTPS redirect")) {
					t.Errorf("%s offers SSL for %s", name, mode)
				}
			}
			var out bytes.Buffer
			if err := routedCertificates(auth.SessionUser{Role: auth.RoleAdmin}, data.Sites, data.Subscriptions, DashboardActions{CanIssueCertificate: true}, view).Render(context.Background(), &out); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(out.String(), item.Domain) == item.Delivery.NoWebsite() {
				t.Errorf("wrong SSL eligibility for %s", mode)
			}
		})
	}
}

func TestDomainSwitchStaysInSupportedTool(t *testing.T) {
	for _, tt := range []struct{ mode, from, want string }{
		{"static", "dns", "dns"}, {"static", "php", "overview"}, {"static", "web-server", "hosting"},
		{"mail", "mail-imports", "mail"}, {"dns", "ssl", "overview"}, {"forward", "mail", "overview"},
		{"", "databases", "databases"}, {"", "../../files", "overview"}, {"", "files", "overview"},
		{"", "wordpress", "overview"}, {"", "redis", "redis"},
	} {
		site := dashboard.Site{ID: 42, Delivery: types.WebDelivery{Mode: tt.mode}}
		view := WorkspaceView{Tab: tt.from, SupportCustomerID: 88}
		if got := domainSwitchTool(site, view, DashboardActions{}); got != tt.want {
			t.Errorf("switch from %q to mode %q = %s, want %s", tt.from, tt.mode, got, tt.want)
		}
	}
	view := WorkspaceView{Tab: "files", SupportCustomerID: 88}
	tool := domainSwitchTool(dashboard.Site{}, view, DashboardActions{CanUseFileManager: true})
	if got := domainToolURL(42, tool, view); got != "/support/customers/88/sites/42/files" {
		t.Fatalf("switch lost support context: %s", got)
	}
}

func TestSetupLinksAndServerAvailability(t *testing.T) {
	data := dashboard.Data{Plans: []controlquota.Plan{{ID: 7, Name: "Team", IsActive: true, AllowTLS: true}}}
	for _, admin := range []bool{true, false} {
		view := WorkspaceView{ShowHostingControls: admin}
		body := renderDrawerComponent(t, routedSubscriptionOnboarding(data, view))
		if !strings.Contains(body, "Free SSL is unavailable on this server.") || !strings.Contains(body, "disabled data-np-onboarding-ssl") ||
			!strings.Contains(body, "data-np-summary-ssl>Free SSL unavailable") {
			t.Error("onboarding did not account for unavailable ACME")
		}
		for _, html := range []string{body, renderDrawerComponent(t, applicationHelp(view))} {
			for _, link := range []string{"data-np-setup-plan", "data-np-setup-limits", "/tools-settings/components", "/tools-settings/hosting-controls"} {
				if strings.Contains(html, link) != admin {
					t.Errorf("unexpected link %q with hosting controls %v", link, admin)
				}
			}
		}
	}
	for _, subscriptions := range [][]types.SubscriptionSummary{{{ID: 1, PlanID: 7}}, {{ID: 1, PlanID: 7}, {ID: 2, PlanID: 8}}} {
		body := renderDrawerComponent(t, siteCreateSubscription(subscriptions, WorkspaceView{ShowHostingControls: true}, data.Capabilities, data.SubscriptionServices))
		if !strings.Contains(body, "data-plan-id=\"7\"") || strings.Count(body, "data-plan-id=") != len(subscriptions) {
			t.Error("subscription choices must identify their plan")
		}
	}
}
