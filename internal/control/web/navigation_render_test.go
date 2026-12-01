package web

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestRoutedMainMatchesFullDocument(t *testing.T) {
	for _, route := range []string{"dashboard", "sites", "subscriptions"} {
		view := WorkspaceView{Route: route}
		data := dashboard.Data{Notice: "Saved"}
		user := auth.SessionUser{Role: auth.RoleAdmin}
		render := func(c templ.Component) string {
			var b bytes.Buffer
			if err := c.Render(context.Background(), &b); err != nil {
				t.Fatal(err)
			}
			return b.String()
		}
		full := render(RoutedDashboardPage("Panel", user, data, DashboardActions{}, view))
		if !strings.Contains(full, `<div class="np-nav-progress" aria-hidden="true"></div>`) {
			t.Fatal("missing navigation progress bar")
		}
		start := strings.Index(full, `<main class="np-routed-content" id="main-content">`)
		if start < 0 {
			t.Fatal("missing main")
		}
		start += len(`<main class="np-routed-content" id="main-content">`)
		end := strings.Index(full[start:], "</main>")
		if got, want := render(routedMain(user, data, DashboardActions{}, view)), full[start:start+end]; got != want {
			t.Fatalf("%s main differs\ngot %s\nwant %s", route, got, want)
		}
	}
}

func TestFragmentDocumentRequirements(t *testing.T) {
	for _, tc := range []struct {
		view WorkspaceView
		full bool
	}{
		{WorkspaceView{Route: "site-new"}, false},
		{WorkspaceView{Route: "site-file-edit", FileEditor: &FileEditorView{}}, false},
		{WorkspaceView{Route: "site-setup", SiteSetup: &types.SiteSetupStatus{State: "pending"}}, false},
		{WorkspaceView{Route: "site-setup", SiteSetup: &types.SiteSetupStatus{State: "pending"}, SiteSetupTimedOut: true}, false},
		{WorkspaceView{Route: "site-setup", SiteSetup: &types.SiteSetupStatus{State: "ready"}}, false},
	} {
		var b bytes.Buffer
		if err := RoutedFragment("Panel", auth.SessionUser{}, dashboard.Data{}, DashboardActions{}, tc.view).Render(context.Background(), &b); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(b.String(), `data-full-document="true"`); got != tc.full {
			t.Fatalf("%+v fragment: %s", tc.view, b.String())
		}
		if got := strings.Contains(b.String(), `data-np-fragment`); got == tc.full {
			t.Fatalf("unexpected main: %s", b.String())
		}
	}
}

func TestSubscriptionNavigationScope(t *testing.T) {
	var b bytes.Buffer
	data := dashboard.Data{Subscriptions: []types.SubscriptionSummary{{ID: 20}}}
	if err := RoutedDashboardPage("Panel", auth.SessionUser{}, data, DashboardActions{}, WorkspaceView{Route: "subscription-detail", DetailID: 20}).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), `<div class="np-detail-split" data-np-nav-scope-body>`) {
		t.Fatal("subscription body has no navigation scope")
	}
}

func TestSiteNavigationScopeAndKeepShellFragments(t *testing.T) {
	data := dashboard.Data{
		Sites:         []dashboard.Site{{ID: 7, Domain: "owned.test", SubscriptionID: 20, Status: "active", DesiredStatus: "active", PHPVersion: "8.4"}},
		Subscriptions: []types.SubscriptionSummary{{ID: 20, PrimarySiteID: 7, SubscriptionName: "Main", Status: "active", MaxSites: 5, DomainsUsed: 1}},
	}
	actions := DashboardActions{CanCreateSite: true, CanUseFileManager: true}

	t.Run("site detail wraps body in nav scope", func(t *testing.T) {
		var b bytes.Buffer
		if err := RoutedDashboardPage("Panel", auth.SessionUser{Role: auth.RoleAdmin}, data, actions, WorkspaceView{Route: "site-detail", DetailID: 7, Tab: "overview"}).Render(context.Background(), &b); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(b.String(), `<div data-np-nav-scope-body data-np-site-scope="7">`) {
			t.Fatal("site detail missing explicit data-np-nav-scope-body with data-np-site-scope")
		}
	})

	t.Run("keep shell omits shell templates", func(t *testing.T) {
		for _, view := range []WorkspaceView{
			{Route: "sites", KeepShell: true},
			{Route: "site-detail", DetailID: 7, Tab: "php", Target: "domain-body"},
			{Route: "subscription-detail", DetailID: 20, Tab: "resources", Target: "subscription-body"},
		} {
			var b bytes.Buffer
			if err := RoutedFragment("Panel", auth.SessionUser{Role: auth.RoleAdmin}, data, actions, view).Render(context.Background(), &b); err != nil {
				t.Fatal(err)
			}
			body := b.String()
			if !strings.Contains(body, `data-keep-shell="true"`) || !strings.Contains(body, `data-np-fragment="main"`) {
				t.Fatalf("%+v missing keep-shell main fragment: %s", view, body)
			}
			for _, omitted := range []string{`data-np-shell="sidebar"`, `data-np-shell="topbar"`, `data-np-shell="support"`, `data-np-shell="site-dialog"`, `data-np-shell="customer-dialog"`} {
				if strings.Contains(body, omitted) {
					t.Fatalf("%+v should omit %s", view, omitted)
				}
			}
		}
	})

	t.Run("domain-card-tools target renders card tools fragment", func(t *testing.T) {
		var b bytes.Buffer
		view := WorkspaceView{Route: "sites", DetailID: 7, Target: "domain-card-tools"}
		if err := RoutedFragment("Panel", auth.SessionUser{Role: auth.RoleAdmin}, data, actions, view).Render(context.Background(), &b); err != nil {
			t.Fatal(err)
		}
		body := b.String()
		for _, want := range []string{`data-keep-shell="true"`, `data-target="domain-card-tools"`, `data-np-fragment="domain-card-tools"`, `class="np-domain-card-tools"`, `data-site-id="7"`} {
			if !strings.Contains(body, want) {
				t.Fatalf("domain-card-tools fragment missing %q: %s", want, body)
			}
		}
		if strings.Contains(body, `data-np-fragment="main"`) || strings.Contains(body, `data-np-shell="sidebar"`) {
			t.Fatalf("domain-card-tools fragment leaked shell/main: %s", body)
		}
	})

	t.Run("dashboard shell includes Wave 2 scripts and controls", func(t *testing.T) {
		var b bytes.Buffer
		if err := RoutedDashboardPage("Panel", auth.SessionUser{Role: auth.RoleAdmin}, data, actions, WorkspaceView{Route: "dashboard"}).Render(context.Background(), &b); err != nil {
			t.Fatal(err)
		}
		body := b.String()
		for _, want := range []string{
			`<script src="/assets/shell-init.js"></script>`,
			`<script defer src="/assets/morph.js"></script>`,
			`<script defer src="/assets/toast.js"></script>`,
			`<script defer src="/assets/command-palette.js"></script>`,
			`id="np-command-palette"`,
			`data-np-sidebar-toggle`,
			`data-np-palette-open`,
			`data-np-theme-toggle`,
		} {
			if !strings.Contains(body, want) {
				t.Fatalf("RoutedDashboardPage missing %q", want)
			}
		}
	})
}

func TestDocumentOnlyFormsMarker(t *testing.T) {
	for _, tc := range []struct {
		view WorkspaceView
		want bool
	}{
		{WorkspaceView{Route: "site-new"}, false},
		{WorkspaceView{Route: "site-file-edit", FileEditor: &FileEditorView{}}, false},
		{WorkspaceView{Route: "sites"}, false},
	} {
		var b bytes.Buffer
		if err := RoutedDashboardPage("Panel", auth.SessionUser{}, dashboard.Data{}, DashboardActions{}, tc.view).Render(context.Background(), &b); err != nil {
			t.Fatal(err)
		}
		body := b.String()
		start := strings.Index(body, "<body")
		end := start + strings.Index(body[start:], ">")
		if got := strings.Contains(body[start:end], "data-np-document-only"); got != tc.want {
			t.Errorf("%s document-only = %v, want %v", tc.view.Route, got, tc.want)
		}
	}
}

func TestFragmentSiteDialogShell(t *testing.T) {
	for _, tc := range []struct {
		route                 string
		canCreate, wantDialog bool
	}{
		{"sites", true, true},
		{"subscriptions", true, true},
		{"sites", false, false},
		{"site-new", true, false},
	} {
		var b bytes.Buffer
		data := dashboard.Data{Subscriptions: []types.SubscriptionSummary{{ID: 99, SubscriptionName: "New hosting"}}}
		if err := RoutedFragment("Panel", auth.SessionUser{Role: auth.RoleAdmin}, data, DashboardActions{CanCreateSite: tc.canCreate}, WorkspaceView{Route: tc.route}).Render(context.Background(), &b); err != nil {
			t.Fatal(err)
		}
		body := b.String()
		start := strings.Index(body, `<template data-np-shell="site-dialog">`)
		if start < 0 {
			t.Fatalf("%s canCreate=%v: missing site-dialog template", tc.route, tc.canCreate)
		}
		dialog := body[start : start+strings.Index(body[start:], "</template>")]
		if got := strings.Contains(dialog, `id="site-dialog"`); got != tc.wantDialog {
			t.Errorf("dialog=%v want %v", got, tc.wantDialog)
		}
		if tc.wantDialog && !strings.Contains(dialog, `value="99"`) {
			t.Error("dialog did not receive the current subscriptions")
		}
	}
}

func TestFragmentCustomerDialogShell(t *testing.T) {
	for _, tc := range []struct {
		name       string
		role       auth.Role
		canManage  bool
		route      string
		wantDialog bool
	}{
		{"admin", auth.RoleAdmin, true, "customers", true},
		{"reseller", auth.RoleReseller, true, "customers", true},
		{"admin_without_quota_management", auth.RoleAdmin, false, "customers", false},
		{"reseller_without_quota_management", auth.RoleReseller, false, "customers", false},
		{"client_with_quota_management", auth.RoleClient, true, "dashboard", false},
		{"client_without_quota_management", auth.RoleClient, false, "dashboard", false},
		{"document_only_route", auth.RoleAdmin, true, "site-new", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var b bytes.Buffer
			view := WorkspaceView{Route: tc.route, CSRFToken: "current-customer-token", SupportCustomerID: 42}
			if err := RoutedFragment("Panel", auth.SessionUser{Role: tc.role}, dashboard.Data{}, DashboardActions{CanManageQuotas: tc.canManage}, view).Render(context.Background(), &b); err != nil {
				t.Fatal(err)
			}
			body := b.String()
			marker := `<template data-np-shell="customer-dialog">`
			start := strings.Index(body, marker)
			if start < 0 {
				t.Fatal("missing customer-dialog template")
			}
			start += len(marker)
			end := strings.Index(body[start:], "</template>")
			if end < 0 {
				t.Fatal("unterminated customer-dialog template")
			}
			dialog := body[start : start+end]
			if !tc.wantDialog {
				if strings.TrimSpace(dialog) != "" {
					t.Fatal("customer-dialog template must be empty without customer management permission")
				}
				return
			}
			for _, want := range []string{`id="customer-dialog"`, `action="/customers"`, `name="csrf_token" value="current-customer-token"`, `name="support_customer_id" value="42"`} {
				if !strings.Contains(dialog, want) {
					t.Errorf("customer-dialog template missing current form value %s", want)
				}
			}
		})
	}
}

func TestSubscriptionInventoryProviderControlsRespectSupportScope(t *testing.T) {
	data := dashboard.Data{Subscriptions: []types.SubscriptionSummary{{ID: 20, SubscriptionName: "Customer hosting"}}}
	for _, tc := range []struct {
		name      string
		role      auth.Role
		supportID int64
		provider  bool
		wantHref  string
	}{
		{"admin", auth.RoleAdmin, 0, true, "/subscriptions/20"},
		{"reseller", auth.RoleReseller, 0, true, "/subscriptions/20"},
		{"client", auth.RoleClient, 0, false, "/subscriptions/20"},
		{"admin in customer support", auth.RoleAdmin, 42, false, "/support/customers/42/subscriptions/20"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			view := WorkspaceView{Route: "subscriptions", SupportCustomerID: tc.supportID}
			if err := routedSubscriptions(auth.SessionUser{Role: tc.role}, data, view).Render(context.Background(), &out); err != nil {
				t.Fatal(err)
			}
			body := out.String()
			for _, marker := range []string{"Add subscription", `href="/service-plans"`, "data-np-subscription-check", "data-np-bulk-menu", `action="/subscriptions/bulk-status"`, `formaction="/subscriptions/bulk-plan"`, `formaction="/subscriptions/bulk-subscriber"`} {
				if strings.Contains(body, marker) != tc.provider {
					t.Errorf("provider control %q present = %t, want %t", marker, !tc.provider, tc.provider)
				}
			}
			if !strings.Contains(body, "Search subscriptions") || !strings.Contains(body, "Customer hosting") || strings.Count(body, `href="`+tc.wantHref+`"`) != 2 {
				t.Error("missing subscription search, name or scoped name and Manage links")
			}
		})
	}
}

func TestRoutedFileEditorReadOnly(t *testing.T) {
	for _, readOnly := range []bool{false, true} {
		var out bytes.Buffer
		view := WorkspaceView{FileEditor: &FileEditorView{SiteID: 1, Path: "index.php", Name: "index.php", Content: "fixture content", ReadOnly: readOnly}}
		if err := routedFileEditor(view).Render(context.Background(), &out); err != nil {
			t.Fatal(err)
		}
		body := out.String()
		for _, marker := range []string{`data-np-read-only="true"`, `type="submit" disabled`, `readonly`, ">Read-only<"} {
			if strings.Contains(body, marker) != readOnly {
				t.Errorf("readOnly=%v: incorrect presence of %s", readOnly, marker)
			}
		}
		if !strings.Contains(body, "fixture content</textarea>") || !strings.Contains(body, ">Download<") {
			t.Error("file contents and download must be available in both modes")
		}
	}
}
