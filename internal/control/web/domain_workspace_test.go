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

func TestWebsiteOverviewShowsLastSuccessfulCheck(t *testing.T) {
	data, actions := domainDesignFixture()
	data.Sites[0].LastSuccessfulWebsiteCheck = dashboard.NullableTime{
		Time:  time.Date(2026, 11, 22, 23, 45, 16, 0, time.FixedZone("EST", -5*60*60)),
		Valid: true,
	}
	// A previous success is still historical evidence after suspension.
	data.Sites[0].Status = "suspended"
	user := auth.SessionUser{Role: auth.RoleAdmin}
	view := WorkspaceView{DetailID: 1, Tab: "overview"}
	body := renderDrawerComponent(t, routedSiteDetail(user, data, actions, view))
	// The overview lists it as a fact.
	if !strings.Contains(body, `<dt>Last successful check</dt><dd><time datetime="2026-11-23T04:45:16Z">23 Nov 2026, 04:45 UTC</time>`) {
		t.Fatal("missing labelled, machine-readable UTC time for the suspended website")
	}
}

func TestDomainDesignHeaderGroupsActionsAndUsesOneStatusStrip(t *testing.T) {
	data, actions := domainDesignFixture()
	var out bytes.Buffer
	err := routedSiteDetail(auth.SessionUser{Role: auth.RoleAdmin}, data, actions, WorkspaceView{DetailID: 1, Tab: "overview", CSRFToken: "csrf", ProviderView: true}).Render(context.Background(), &out)
	if err != nil {
		t.Fatal(err)
	}
	body := out.String()
	for _, want := range []string{"np-domain-header-actions", "data-np-domain-context", "np-domain-status-strip", "data-np-domain-tools", "Website settings", "Apps and code", "Shared by every website in this subscription", "data-np-domain-subdomains"} {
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
	for _, want := range []string{"Parent website:", "/support/customers/88/sites/1", "/support/customers/88/sites/7?tab=ssl", "np-domain-parent-context", "np-domain-facts", "/support/customers/88/sites/7/applications", "/support/customers/88/sites/7/redis", "data-np-domain-ssl-review", "SSL validation", "HTTP validation returned 403", "/support/customers/88/sites/7/setup/retry-ssl"} {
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
	if err := routedSites(data.Sites, data.Subscriptions, data.Capabilities, actions, WorkspaceView{}).Render(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Search websites", `data-np-list-filter="health"`, `data-subscription_id="20"`, "Subdomain of example.test", "data-np-list-row"} {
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
	for _, want := range []string{"np-domain-create-dialog", "np-domain-name-field", "data-np-subdomain-suffix", "np-domain-form-body", "Parent domain", "Separate website files", "np-dialog-actions"} {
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
	for _, asset := range []string{"/domains.css", "/domains.js", "/fonts/inter-latin.woff2"} {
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
	if err := domainNavigation(7, "blog.example.test", types.WebDelivery{}, "git", WorkspaceView{SupportCustomerID: 88}, true).Render(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"np-domain-drawer-group", "Everyday", "Website settings", "Apps and code", "Performance and API", "/support/customers/88/sites/7/git", "aria-current=\"page\""} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing drawer contract %q", want)
		}
	}
}

func TestDomainQuickSwitcher(t *testing.T) {
	data, actions := domainDesignFixture()
	var headerOut bytes.Buffer
	if err := routedSiteDetail(auth.SessionUser{Role: auth.RoleAdmin}, data, actions, WorkspaceView{Route: "site-detail", DetailID: 1, Tab: "overview"}).Render(context.Background(), &headerOut); err != nil {
		t.Fatal(err)
	}
	header := headerOut.String()
	for _, want := range []string{`class="np-domain-switcher"`, `data-np-domain-menu`, `Switch website`, `/sites/1`, `/sites/7`, `blog.example.test`} {
		if !strings.Contains(header, want) {
			t.Errorf("domain header switcher missing %q", want)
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
	if err := routedHome(auth.SessionUser{Role: auth.RoleAdmin}, data, actions, view).Render(context.Background(), &adminOut); err != nil {
		t.Fatal(err)
	}
	adminHTML := adminOut.String()
	for _, want := range []string{
		`href="/subscriptions/new?customer_mode=new"`, `Add customer</span>`, `Add website</span>`,
		`data-np-cockpit-pulse`, `0.42 (4 CPU)`, `25%`, `1d 1h`, `data-np-pulse-service="web"`, `data-np-pulse-service="php-8.5"`,
		`class="np-panel np-cockpit-attention"`, `data-np-op-detail="issues" data-np-op-id="44"`, `Backup overdue`,
		`Main hosting has used all its domains`, `5 of 5 on the Business plan`,
		`>Newest websites</h2>`, `/sites/1/files`, `/sites/1?tab=databases`, `/sites/1?tab=mail`, `/sites/1?tab=dns`,
		`<a href="/customers"><strong>0</strong><span>Customers</span></a>`, `<a href="/sites"><strong>2</strong><span>Websites</span></a>`,
	} {
		if !strings.Contains(adminHTML, want) {
			t.Errorf("admin Home missing %q", want)
		}
	}
	if primary := strings.Count(adminHTML[:strings.Index(adminHTML, "Needs attention")], `class="np-btn np-btn-primary"`); primary != 1 {
		t.Errorf("Home has %d main buttons, want one", primary)
	}
	assertInOrder(t, adminHTML, "Get started", "Needs attention", "Server health", "Running and failed work", "Newest websites")

	clientView := WorkspaceView{Route: "dashboard"}
	client := renderDrawerComponent(t, routedHome(auth.SessionUser{Role: auth.RoleClient}, data, actions, clientView))
	assertInOrder(t, client, "Needs attention", "Main hosting", "Running and failed work", "Your websites")
	for _, unwanted := range []string{"data-np-cockpit-pulse", "Server health", "how the server", "Add customer", "/tools-settings"} {
		if strings.Contains(client, unwanted) {
			t.Errorf("customer Home shows %q", unwanted)
		}
	}
	for i := range data.Sites {
		data.Sites[i].CustomerID = 88
	}
	support := renderDrawerComponent(t, routedHome(auth.SessionUser{Role: auth.RoleAdmin}, data, actions, WorkspaceView{Route: "dashboard", SupportCustomerID: 88}))
	if strings.Contains(support, "Server health") || strings.Contains(support, `href="/sites`) || !strings.Contains(support, `href="/support/customers/88/sites/1/files"`) {
		t.Error("Support View Home must match the customer's and keep its own links")
	}
}

func assertInOrder(t *testing.T, html string, parts ...string) {
	t.Helper()
	at := 0
	for _, part := range parts {
		next := strings.Index(html[at:], part)
		if next < 0 {
			t.Errorf("%q is missing or out of order", part)
			return
		}
		at += next
	}
}

func TestSetupChecklistFollowsRealAccountState(t *testing.T) {
	data, actions := domainDesignFixture()
	actions.CanManageQuotas = true
	admin := auth.SessionUser{Role: auth.RoleAdmin}
	setup := &ServerSetup{Nameservers: true, MailHostname: true, BackupDestination: true}

	fresh := setupSteps(admin, dashboard.Data{}, actions, WorkspaceView{Setup: &ServerSetup{}})
	if len(fresh) != 5 || setupLeft(fresh) != 5 {
		t.Fatalf("new server steps = %+v", fresh)
	}
	data.Plans, data.Customers = []controlquota.Plan{{ID: 1}}, []types.Customer{{ID: 88}}
	done := renderDrawerComponent(t, routedHome(admin, data, actions, WorkspaceView{Route: "dashboard", Setup: setup}))
	if strings.Contains(done, "Get started") {
		t.Error("a finished checklist must disappear")
	}

	// A customer never sees server steps, or steps their plan does not include.
	client := auth.SessionUser{Role: auth.RoleClient}
	data.Subscriptions[0].MaxMailboxes = 0
	steps := setupSteps(client, data, actions, WorkspaceView{})
	if setupLeft(steps) != 0 || len(steps) != 3 {
		t.Errorf("steps for a live website without mail = %+v", steps)
	}
	data.Subscriptions[0].MaxMailboxes = 5
	data.Sites[0].TLSStatus = "none"
	if left := setupLeft(setupSteps(client, data, actions, WorkspaceView{})); left != 3 {
		t.Errorf("steps left = %d, want DNS, SSL and mail", left)
	}
	// Only a certificate proves the DNS step, so without SSL it could never close.
	noSSL := data
	noSSL.Subscriptions = append([]types.SubscriptionSummary(nil), data.Subscriptions...)
	noSSL.Subscriptions[0].AllowTLS = false
	for _, step := range setupSteps(client, noSSL, actions, WorkspaceView{}) {
		if strings.HasPrefix(step.Title, "Point ") || step.Title == "Turn on SSL" {
			t.Errorf("a plan without SSL keeps the step %q open for ever", step.Title)
		}
	}
	noSite := data
	noSite.Sites = nil
	if steps := setupSteps(client, noSite, actions, WorkspaceView{}); len(steps) != 4 || steps[0].URL == "" || steps[1].URL != "" {
		t.Errorf("before the first website, later steps are listed without links: %+v", steps)
	}
	if steps := setupSteps(client, dashboard.Data{}, actions, WorkspaceView{}); steps != nil {
		t.Errorf("a customer without a subscription has nothing to start: %+v", steps)
	}
}

func TestResellerSeesWhatIsLeftToSell(t *testing.T) {
	data := dashboard.Data{
		Customers: []types.Customer{{ID: 1}, {ID: 2}},
		Subscriptions: []types.SubscriptionSummary{
			{ID: 1, Status: "active", MaxSites: 5, DomainsUsed: 2, DiskMB: 8192, MaxDatabases: -1},
			{ID: 2, Status: "active", MaxSites: 4, DomainsUsed: 1, DiskMB: 1024},
			{ID: 3, Status: "suspended", MaxSites: 50, DiskMB: 9999},
		},
	}
	plan := types.ResellerPlan{MaxCustomers: -1, MaxSites: 10, DiskMB: 10240, MaxDatabases: 20}
	rows := map[string]allowanceRow{}
	for _, row := range resellerAllowance(plan, data) {
		rows[row.Label] = row
	}
	if got := rows["Websites"]; got.Used != "3" || got.Committed != "9" || got.Left != "1" || got.Tone != limitToneFull {
		t.Errorf("websites = %+v", got)
	}
	if got := rows["Disk"]; got.Committed != "9 GB" || got.Left != "1 GB" {
		t.Errorf("disk = %+v", got)
	}
	if got := rows["Customers"]; got.Left != "Unlimited" || got.HasBar {
		t.Errorf("customers = %+v", got)
	}
	if got := rows["Databases"]; got.Committed != "Unlimited" || got.Left != "0" || got.Tone != limitToneOver {
		t.Errorf("databases = %+v", got)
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
		{"file manager drawer", routedFileManager(data, actions, WorkspaceView{Route: "site-files", DetailID: 1, FileManager: &FileManagerView{SiteID: 1, Domain: "example.test", Entries: []types.FileEntry{{Name: "index.php", Path: "index.php", Kind: types.FileKindFile, Editable: true}}}}), []string{`id="np-file-editor-drawer"`, `data-np-editor-drawer-body`, `data-file-name="index.php"`, `data-editable="true"`, `data-edit-url="/sites/1/files/edit?path=index.php"`}},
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
		`data-price="$19.00 a month"`,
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

	// 2. Slide-over drawer contract and visibility rules on /subscriptions and /customers/{id}
	for _, route := range []string{"subscriptions", "customer-detail"} {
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
		`type="submit" disabled>Create subscription</button>`,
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
	supportHTML := renderDrawerComponent(t, routedCustomerDetail(custData, admin, DashboardActions{}, WorkspaceView{Route: "customer-detail", DetailID: 88, SupportCustomerID: 88}))
	if strings.Contains(supportHTML, "Add subscription") || strings.Contains(supportHTML, "/subscriptions/new") {
		t.Fatalf("support view customer detail must not render Add subscription links")
	}
	normalCustHTML := renderDrawerComponent(t, routedCustomerDetail(custData, admin, DashboardActions{}, WorkspaceView{Route: "customer-detail", DetailID: 88}))
	if strings.Count(normalCustHTML, `data-np-dialog-open="subscription-onboarding-dialog"`) != 2 ||
		strings.Count(normalCustHTML, `data-np-dialog-prefill="{&#34;customer_id&#34;:88}"`) != 2 {
		t.Fatalf("customer detail header and empty state must both wire onboarding drawer + customer_id prefill")
	}
}

func TestWebsiteListIsQuietUntilSomethingIsWrong(t *testing.T) {
	data, actions := domainDesignFixture()
	data.Sites[0].TLSIssuer = "acme"
	data.Sites[0].TLSExpiresAt = dashboard.NullableTime{Time: time.Now().AddDate(0, 0, 80), Valid: true}
	html := renderDrawerComponent(t, routedSites(data.Sites, data.Subscriptions, data.Capabilities, actions, WorkspaceView{Route: "sites"}))
	rows := strings.Split(html, "<tr data-np-list-row")[1:]
	if len(rows) != 2 || strings.Count(html, "np-domain-card") != 0 || strings.Contains(html, "data-np-domain-view") {
		t.Fatalf("want one list with one row per website, got %d rows", len(rows))
	}
	healthy, broken := rows[0], rows[1]
	if strings.Contains(healthy, "np-status-pill") || !strings.Contains(healthy, `data-health="healthy"`) {
		t.Error("a website without problems must not carry a status pill")
	}
	if !strings.Contains(broken, "Certificate could not be issued") || !strings.Contains(broken, `data-health="attention"`) || !strings.Contains(broken, "Subdomain of example.test") {
		t.Error("the website with a problem does not name it")
	}
	for _, want := range []string{"Files of example.test", "Mail of example.test", "Databases of example.test", "More actions for example.test", "SSL certificate", "DNS records"} {
		if !strings.Contains(healthy, want) {
			t.Errorf("the row is missing %q", want)
		}
	}
	for _, want := range []string{`data-np-list-address`, `data-np-list-filter="health"`, `data-np-list-export="websites.csv"`, `action="/sites/bulk"`, `value="8.4"`} {
		if !strings.Contains(html, want) {
			t.Errorf("the website list is missing %q", want)
		}
	}
}

func TestDomainInventoryEmptyStateHasNoTable(t *testing.T) {
	data, actions := domainDesignFixture()
	html := renderDrawerComponent(t, routedSites(nil, nil, data.Capabilities, actions, WorkspaceView{Route: "sites"}))
	for _, want := range []string{`np-empty-state`, `No websites yet`, `Add website`} {
		if !strings.Contains(html, want) {
			t.Errorf("empty website list missing %q", want)
		}
	}
	if strings.Contains(html, "<table") || strings.Contains(html, "data-np-list-search") {
		t.Error("an empty website list must not render a table or its toolbar")
	}
}

func TestServiceToolsAcrossDomainEntryPoints(t *testing.T) {
	for _, mode := range []string{"static", "spa", "alias", "forward", "mail", "dns"} {
		t.Run(mode, func(t *testing.T) {
			data, actions := domainDesignFixture()
			data.Sites = data.Sites[:1]
			data.Sites[0].Delivery = types.WebDelivery{Mode: mode}
			item := data.Sites[0]
			view := WorkspaceView{DetailID: item.ID, Tab: "hosting"}
			for name, c := range map[string]templ.Component{
				"dashboard": siteRows(data.Sites, actions, view),
				"list":      websiteTable(data.Sites, data.Sites, data.Subscriptions, data, actions, view, true),
				"settings":  routedSiteDetail(auth.SessionUser{Role: auth.RoleAdmin}, data, actions, view),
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
		{"static", "dns", "dns"}, {"static", "php", "overview"}, {"static", "web-server", "overview"},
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

func TestDomainDesignAccessAndTasksRespectDisabledState(t *testing.T) {
	data, actions := domainDesignFixture()
	data.SubscriptionServices.SitePolicies = []dashboard.SitePolicy{{
		SiteID: 1, EffectivePolicy: types.HostingPolicy{
			Permissions: types.HostingPermissionPolicy{FTPS: true, ScheduledTasks: true},
			Access:      types.HostingAccessPolicy{FTPSEnabled: true},
		},
	}}
	data.SubscriptionServices.ProtectedDirectories = []types.ProtectedDirectory{{SiteID: 1, ID: 35, Path: "invoices", Realm: "Restricted", Username: "joe", Enabled: true}}
	data.SubscriptionServices.Tasks = []dashboard.ScheduledTask{{SiteID: 1, SubscriptionID: 20, ID: 36, Name: "Dispatch site jobs", Kind: "php", Status: "in_sync", Schedule: "5 4 * * *", Timezone: "UTC"}}
	tab := func(name string) string {
		return renderDrawerComponent(t, routedSiteDetail(auth.SessionUser{Role: auth.RoleAdmin}, data, actions, WorkspaceView{DetailID: 1, Tab: name}))
	}
	const unchecked = `type="hidden" name="enabled" value="false"`
	access := tab("access")
	if strings.Count(access, unchecked) != 2 || !strings.Contains(access, `data-np-confirm="Remove password protection for example.test/invoices?`) {
		t.Error("access forms must submit an explicit disabled state and name the protected path before removal")
	}
	const run = "/scheduled-tasks/36/run"
	tasks := tab("scheduled-tasks")
	if strings.Contains(tasks, run) || !strings.Contains(tasks, unchecked) || !strings.Contains(tasks, "Dispatch site jobs") || !strings.Contains(tasks, "data-np-site-task") {
		t.Error("disabled jobs should remain listed without a run action, and new jobs should support explicit opt-out")
	}
	data.SubscriptionServices.Tasks[0].Enabled = true
	if !strings.Contains(tab("scheduled-tasks"), run) {
		t.Error("enabled task should be runnable")
	}
	data.Sites[0].DesiredStatus = "suspended"
	if strings.Contains(tab("scheduled-tasks"), run) {
		t.Error("a site pending suspension should not offer Run now")
	}
}

func TestDomainDesignStagingOffersOnlyActiveTargets(t *testing.T) {
	data, _ := domainDesignFixture()
	source, target := data.Sites[0], data.Sites[1]
	suspended, pending, removing := target, target, target
	suspended.ID, suspended.Status = 8, "suspended"
	pending.ID, pending.DesiredStatus = 9, "suspended"
	removing.ID, removing.RemovalState = 10, "queued"
	got := stagingTargets([]dashboard.Site{source, target, suspended, pending, removing}, source)
	if len(got) != 1 || got[0].ID != target.ID {
		t.Error("staging should only offer another active website with no pending removal")
	}
}
