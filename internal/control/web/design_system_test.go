package web

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestDesignSystemAppCSSUsesTailwindV4AndNakroteckTokens(t *testing.T) {
	inputBytes, err := os.ReadFile("assets/input.css")
	if err != nil {
		t.Fatal(err)
	}
	inputCSS := string(inputBytes)
	if !strings.Contains(inputCSS, "@layer theme, base, components, features, utilities;") {
		t.Error("assets/input.css must declare canonical @layer theme, base, components, features, utilities; order")
	}

	cssBytes, err := os.ReadFile("static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(cssBytes)

	if !strings.Contains(css, "tailwindcss v4.3.5") {
		t.Error("static/app.css must be built with tailwindcss v4.3.5")
	}

	themeIdx := strings.Index(css, "@layer theme")
	baseIdx := strings.Index(css, "@layer base")
	componentsIdx := strings.Index(css, "@layer components")
	utilitiesIdx := strings.Index(css, "@layer utilities")
	if themeIdx < 0 || baseIdx < 0 || componentsIdx < 0 || utilitiesIdx < 0 || !(themeIdx < baseIdx && baseIdx < componentsIdx && componentsIdx < utilitiesIdx) {
		t.Errorf("static/app.css cascade layers out of order: theme=%d base=%d components=%d utilities=%d", themeIdx, baseIdx, componentsIdx, utilitiesIdx)
	}

	for _, want := range []string{"color-scheme:light", "#a6389e", "#6503a6", "#1a1a2e", "#261b31", "#110c1a", "#1a1326"} {
		if !strings.Contains(strings.ToLower(css), want) {
			t.Errorf("static/app.css missing required Nakroteck token/rule %q", want)
		}
	}

	retiredPatterns := []string{
		"#2563eb", "#1d4ed8", "#3b82f6", "#4f8cff", "#172033",
		"#d97706", "#b45309", "#e09a27", "#d99322", "#1f2733",
		"rgba(15,23,42", "rgba(15,24,40", "rgba(20,32,52", "rgba(15,112,184",
	}
	lowerCSS := strings.ToLower(css)
	lowerInput := strings.ToLower(inputCSS)
	for _, retired := range retiredPatterns {
		if strings.Contains(lowerCSS, retired) {
			t.Errorf("static/app.css still contains retired color/pattern %s", retired)
		}
		if strings.Contains(lowerInput, retired) {
			t.Errorf("assets/input.css still contains retired color/pattern %s", retired)
		}
	}
}

func TestFeatureCSSIsolatedInFeaturesLayer(t *testing.T) {
	bareBodyRe := regexp.MustCompile(`(?m)(?:^|[},])body\s*\{`)
	bareIconButtonRe := regexp.MustCompile(`(?m)(?:^|[},])\.np-icon-button\s*\{`)
	bareIconRe := regexp.MustCompile(`(?m)(?:^|[},])\.np-icon\s*\{`)
	rawHexRe := regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b`)

	for _, path := range []string{
		"static/domains.css",
		"static/mail.css",
		"static/git.css",
		"static/backups.css",
		"static/operations.css",
		"static/settings.css",
		"static/settings-data.css",
		"static/settings-server.css",
		"static/settings-web.css",
	} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		css := string(data)
		if !strings.HasPrefix(strings.TrimSpace(css), "@layer features") {
			t.Errorf("%s must wrap its rules in @layer features", path)
		}
		if rawHexRe.MatchString(css) {
			t.Errorf("%s must use --np-* CSS custom properties with zero raw hex colors", path)
		}
		for _, forbidden := range []string{
			".np-routed-top",
			".np-routed-side",
			".np-routed-layout",
			".np-routed-main",
			".np-routed-content",
			".np-top-primary",
			".np-top-secondary",
			".np-side-",
			".np-sidebar-toggle",
			".np-theme-toggle",
			".np-domains",
		} {
			if strings.Contains(css, forbidden) {
				t.Errorf("%s must not style shell selector %s", path, forbidden)
			}
		}
		if bareBodyRe.MatchString(css) {
			t.Errorf("%s must not style bare body selector", path)
		}
		if bareIconButtonRe.MatchString(css) {
			t.Errorf("%s must not override top-level .np-icon-button selector", path)
		}
		if bareIconRe.MatchString(css) {
			t.Errorf("%s must not override top-level .np-icon selector", path)
		}
	}
}

func TestShellPagesShareColorSchemeAndEarlyInit(t *testing.T) {
	cases := []struct {
		name      string
		component func() string
		routed    bool
	}{
		{
			name:   "RoutedDashboardPage",
			routed: true,
			component: func() string {
				var buf bytes.Buffer
				if err := RoutedDashboardPage("Dashboard", auth.SessionUser{Role: auth.RoleAdmin, Email: "admin@nakpanel.test"}, dashboard.Data{}, DashboardActions{}, WorkspaceView{Route: "sites"}).Render(context.Background(), &buf); err != nil {
					t.Fatal(err)
				}
				return buf.String()
			},
		},
		{
			name: "LoginPage",
			component: func() string {
				var buf bytes.Buffer
				if err := LoginPage("").Render(context.Background(), &buf); err != nil {
					t.Fatal(err)
				}
				return buf.String()
			},
		},
		{
			name: "TOTPChallengePage",
			component: func() string {
				var buf bytes.Buffer
				if err := TOTPChallengePage("csrf", "Invalid code").Render(context.Background(), &buf); err != nil {
					t.Fatal(err)
				}
				return buf.String()
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			html := tc.component()
			if !strings.Contains(html, `<meta name="color-scheme" content="light dark">`) {
				t.Errorf("%s missing color-scheme meta tag", tc.name)
			}
			if !strings.Contains(html, `/assets/shell-init.js`) {
				t.Errorf("%s missing shell-init.js", tc.name)
			}
			if tc.routed {
				for _, want := range []string{`class="np-skip-link"`, `id="main-content"`, `class="np-side-scope"`, `/account/2fa`} {
					if !strings.Contains(html, want) {
						t.Errorf("%s missing %s", tc.name, want)
					}
				}
				if strings.Contains(html, "np-domains") {
					t.Errorf("%s must not emit np-domains body class", tc.name)
				}
			} else {
				for _, want := range []string{`np-auth`, `np-brand-mark`, `/assets/interaction.js`, `/assets/app.js`} {
					if !strings.Contains(html, want) {
						t.Errorf("%s missing %s", tc.name, want)
					}
				}
			}
		})
	}
}

func TestTwoFactorAndSupportViewRenderInSingleShell(t *testing.T) {
	var buf bytes.Buffer
	if err := RoutedDashboardPage("Two-factor authentication", auth.SessionUser{Role: auth.RoleClient, Email: "client@nakpanel.test"}, dashboard.Data{}, DashboardActions{}, WorkspaceView{
		Route:     "account-2fa",
		CSRFToken: "csrf-2fa-token",
		TwoFactor: &TwoFactorView{CSRFToken: "csrf-2fa-token", Enrolled: true, RecentAuth: false, RecoveryUnused: 6},
	}).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	twoFAHTML := buf.String()
	for _, want := range []string{
		`class="np-routed-layout"`,
		`id="twofactor-title"`,
		`Two-factor authentication`,
		`class="np-status-dot"`,
		`action="/tools-settings/reauthenticate"`,
		`csrf-2fa-token`,
	} {
		if !strings.Contains(twoFAHTML, want) {
			t.Errorf("account-2fa routed shell missing %q", want)
		}
	}
	if !strings.Contains(twoFAHTML, `data-np-route="account-2fa"`) {
		t.Error("RoutedDashboardPage missing data-np-route attribute")
	}

	buf.Reset()
	if err := RoutedDashboardPage("Support", auth.SessionUser{Role: auth.RoleAdmin, Email: "admin@nakpanel.test"}, dashboard.Data{}, DashboardActions{}, WorkspaceView{
		Route:               "dashboard",
		SupportCustomerID:   42,
		SupportCustomerName: "Acme Corp",
		CSRFToken:           "csrf-sup",
	}).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	supportHTML := buf.String()
	for _, want := range []string{
		`class="np-side-support"`,
		`Viewing as Acme Corp`,
		`Exit support view`,
		`class="np-support-banner"`,
	} {
		if !strings.Contains(supportHTML, want) {
			t.Errorf("support view routed shell missing %q", want)
		}
	}
	if strings.Contains(supportHTML, `class="np-side-scope"`) {
		t.Error("support view sidebar must show .np-side-support instead of .np-side-scope")
	}
	if strings.Contains(supportHTML, `np-side-security`) {
		t.Error("support view sidebar must not show operator /account/2fa link beside customer identity")
	}
}

func TestDialogCloseAndLayoutRegressionsFixed(t *testing.T) {
	var buf bytes.Buffer
	if err := confirmationDialog().Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	confirmHTML := buf.String()
	if strings.Count(confirmHTML, "data-np-confirmation-cancel") != 1 {
		t.Errorf("confirmationDialog must have exactly one data-np-confirmation-cancel (footer Cancel), got:\n%s", confirmHTML)
	}
	if !strings.Contains(confirmHTML, `aria-label="Close"`) || !strings.Contains(confirmHTML, `data-np-dialog-close`) {
		t.Errorf("confirmationDialog header close button must use data-np-dialog-close:\n%s", confirmHTML)
	}

	toolsTempl, err := os.ReadFile("settings_server.templ")
	if err != nil {
		t.Fatal(err)
	}
	powerIdx := strings.Index(string(toolsTempl), `id="host-power-dialog"`)
	if powerIdx < 0 {
		t.Fatal("settings_server.templ missing host-power-dialog")
	}
	powerEnd := strings.Index(string(toolsTempl)[powerIdx:], "</dialog>")
	if powerEnd < 0 {
		t.Fatal("settings_server.templ missing closing </dialog> for host-power-dialog")
	}
	powerSnippet := string(toolsTempl)[powerIdx : powerIdx+powerEnd]
	headIdx := strings.Index(powerSnippet, `class="np-dialog-head"`)
	formIdx := strings.Index(powerSnippet, `class="np-dialog-form"`)
	if headIdx < 0 || formIdx < 0 || headIdx > formIdx {
		t.Errorf("#host-power-dialog .np-dialog-head must be a direct child before form.np-dialog-form:\n%s", powerSnippet)
	}

	mailCSS, err := os.ReadFile("static/mail.css")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(mailCSS), ".np-mail-address-list>.np-table-wrap{overflow:visible") &&
		!strings.Contains(string(mailCSS), ".np-mail-address-list > .np-table-wrap { overflow: visible") &&
		!strings.Contains(string(mailCSS), ".np-mail-address-list>.np-table-wrap {overflow:visible;}") {
		t.Errorf("static/mail.css must set overflow:visible on desktop .np-mail-address-list > .np-table-wrap")
	}
}

func TestTemplatesHaveNoHardcodedHexOrSvgImgTags(t *testing.T) {
	rawHexRe := regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b`)
	svgImgRe := regexp.MustCompile(`(?i)<img[^>]*\.svg`)
	files, err := filepath.Glob("*.templ")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		cleaned := regexp.MustCompile(`icons\.svg#[a-z0-9-]+|&#[0-9]+;`).ReplaceAllString(string(src), "")
		for _, match := range rawHexRe.FindAllString(cleaned, -1) {
			t.Errorf("%s contains raw hex literal %s", file, match)
		}
		if svgImgRe.Match(src) {
			t.Errorf("%s contains fixed-color <img ...svg> instead of @icon(...)", file)
		}
	}
}

func TestIconsSpriteConsolidated(t *testing.T) {
	svgBytes, err := os.ReadFile("static/icons.svg")
	if err != nil {
		t.Fatal(err)
	}
	svg := string(svgBytes)
	for _, id := range []string{`id="bell"`, `id="server"`, `id="terminal"`, `id="chart"`, `id="help-circle"`, `id="lock"`, `id="panel-left-close"`, `id="panel-left-open"`, `id="briefcase"`, `id="log-out"`} {
		if !strings.Contains(svg, id) {
			t.Errorf("static/icons.svg missing consolidated icon %s", id)
		}
	}
	if _, err := os.Stat("static/domain-icons"); !os.IsNotExist(err) {
		t.Errorf("static/domain-icons directory should be removed after sprite consolidation")
	}
	if _, err := os.Stat("static/mail-help.svg"); !os.IsNotExist(err) {
		t.Errorf("static/mail-help.svg should be removed after sprite consolidation")
	}
}

func TestTwoFactorControlsRequireRecentAuthentication(t *testing.T) {
	for _, state := range []struct {
		view    TwoFactorView
		buttons []string
	}{
		{TwoFactorView{}, []string{"Start enrollment"}},
		{TwoFactorView{Pending: true, Secret: "example"}, []string{"Activate two-factor authentication"}},
		{TwoFactorView{Enrolled: true}, []string{"Regenerate recovery codes", "Disable two-factor authentication"}},
	} {
		for _, recent := range []bool{false, true} {
			tf := state.view
			tf.RecentAuth = recent
			tf.PasswordConfirmed = recent
			var buf bytes.Buffer
			if err := twoFactorSection(auth.SessionUser{}, WorkspaceView{TwoFactor: &tf}).Render(context.Background(), &buf); err != nil {
				t.Fatal(err)
			}
			html := buf.String()
			for _, label := range state.buttons {
				before, _, ok := strings.Cut(html, ">"+label+"</button>")
				start := strings.LastIndex(before, "<button ")
				if !ok || start < 0 || strings.Contains(before[start:], " disabled") == recent {
					t.Errorf("%s: wrong submit availability for recent authentication %t", label, recent)
				}
			}
			if strings.Contains(html, `action="/tools-settings/reauthenticate"`) == recent {
				t.Error("password confirmation must be available when recent authentication has expired")
			}
		}
	}
}

func TestSidebarRedesignStructureAndRailSafety(t *testing.T) {
	var adminBuf bytes.Buffer
	if err := RoutedDashboardPage("Home", auth.SessionUser{Role: auth.RoleAdmin, Email: "admin@nakpanel.test"}, dashboard.Data{}, DashboardActions{}, WorkspaceView{Route: "dashboard"}).Render(context.Background(), &adminBuf); err != nil {
		t.Fatal(err)
	}
	adminHTML := adminBuf.String()
	for _, want := range []string{
		`role="group"`,
		`icons.svg#briefcase`,
		`icons.svg#log-out`,
		`icons.svg#panel-left-close`,
		`icons.svg#panel-left-open`,
		`class="np-icon-button np-mobile-close"`,
		`class="np-side-mobile-search"`,
		`class="np-side-health-text">Healthy</span>`,
		`class="np-brand-health-dot np-side-health-ok" title="All services healthy"`,
		`data-np-tooltip="Collapse sidebar ([)"`,
		`data-np-tooltip="Sign out"`,
	} {
		if !strings.Contains(adminHTML, want) {
			t.Errorf("admin sidebar missing %q", want)
		}
	}
	if strings.Contains(adminHTML, `icons.svg#corner-up-left`) {
		t.Error("sidebar signout must use icons.svg#log-out instead of corner-up-left")
	}
	if strings.Contains(adminHTML, `class="np-routed-nav-item is-active" aria-current="page" title=`) {
		t.Error("navRoute must not emit redundant native title beside data-np-tooltip")
	}
	if strings.Contains(adminHTML, `class="np-side-signout" type="submit" title=`) {
		t.Error("sidebar signout must not emit redundant native title beside data-np-tooltip")
	}

	var resellerBuf bytes.Buffer
	if err := RoutedDashboardPage("Reseller", auth.SessionUser{Role: auth.RoleReseller, Email: "reseller@nakpanel.test"}, dashboard.Data{}, DashboardActions{}, WorkspaceView{Route: "my-resources"}).Render(context.Background(), &resellerBuf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(resellerBuf.String(), `icons.svg#chart`) {
		t.Error("reseller My Resources must use icons.svg#chart")
	}

	var supportBuf bytes.Buffer
	if err := RoutedDashboardPage("Support", auth.SessionUser{Role: auth.RoleAdmin, Email: "admin@nakpanel.test"}, dashboard.Data{}, DashboardActions{}, WorkspaceView{
		Route:               "dashboard",
		SupportCustomerID:   9,
		SupportCustomerName: "Beta Cloud",
		CSRFToken:           "csrf-9",
	}).Render(context.Background(), &supportBuf); err != nil {
		t.Fatal(err)
	}
	supportHTML := supportBuf.String()
	for _, want := range []string{`class="np-side-support-full"`, `class="np-side-support-rail"`, `class="np-side-support-rail-btn"`, `data-np-tooltip="Support view: Beta Cloud — Exit"`} {
		if !strings.Contains(supportHTML, want) {
			t.Errorf("support view sidebar missing %q", want)
		}
	}

	cssBytes, err := os.ReadFile("assets/input.css")
	if err != nil {
		t.Fatal(err)
	}
	inputCSS := string(cssBytes)
	if !strings.Contains(inputCSS, "flex-direction: column;") {
		t.Error("assets/input.css must configure flex-direction: column on .np-routed-side")
	}
	if !strings.Contains(inputCSS, `:root[data-np-sidebar-collapsed="true"] .np-side-support-rail`) {
		t.Error("assets/input.css must render .np-side-support-rail in collapsed 64px mode")
	}
	if !strings.Contains(inputCSS, `[data-np-tooltip]:is(:hover, :focus-visible)::after`) {
		t.Error("assets/input.css must style instant rail hover/focus tooltips")
	}
	if !strings.Contains(inputCSS, `visibility: hidden;`) || !strings.Contains(inputCSS, `.np-mobile-scrim {`) {
		t.Error("assets/input.css must hide closed mobile drawer with visibility: hidden and suppress .np-mobile-scrim above 760px")
	}
}

func TestAllTemplateNPClassesHaveCSSDefinitions(t *testing.T) {
	cssSources := []string{"assets/input.css"}
	for _, feature := range []string{"static/domains.css", "static/mail.css", "static/git.css", "static/backups.css", "static/operations.css", "static/settings.css", "static/settings-data.css", "static/settings-server.css", "static/settings-web.css"} {
		cssSources = append(cssSources, feature)
	}
	var cssCombined strings.Builder
	for _, path := range cssSources {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		cssCombined.Write(data)
		cssCombined.WriteByte('\n')
	}
	defined := map[string]bool{}
	cssClassRe := regexp.MustCompile(`\.(np-[a-zA-Z0-9_-]+)`)
	for _, m := range cssClassRe.FindAllStringSubmatch(cssCombined.String(), -1) {
		defined[m[1]] = true
	}

	templFiles, err := filepath.Glob("*.templ")
	if err != nil {
		t.Fatal(err)
	}
	classAttrRe := regexp.MustCompile(`class="([^"]+)"`)
	for _, file := range templFiles {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range classAttrRe.FindAllStringSubmatch(string(src), -1) {
			for _, tok := range strings.Fields(m[1]) {
				if strings.HasPrefix(tok, "np-") && !defined[tok] {
					t.Errorf("%s uses undefined class %q (missing from assets/input.css or static/*.css)", file, tok)
				}
			}
		}
	}
}

func TestNoDesktopMobileCloseLeakOrDuplicateIconButton(t *testing.T) {
	cssBytes, err := os.ReadFile("assets/input.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(cssBytes)
	bareIconBtnRe := regexp.MustCompile(`(?m)^\s*\.np-icon-button\s*\{`)
	matches := bareIconBtnRe.FindAllStringIndex(css, -1)
	if len(matches) != 1 {
		t.Fatalf("expected exactly 1 top-level .np-icon-button definition in assets/input.css, found %d", len(matches))
	}
	closeHideIdx := strings.Index(css, ".np-routed .np-mobile-close {\n      display: none;")
	if closeHideIdx < 0 || closeHideIdx < matches[0][0] {
		t.Errorf(".np-routed .np-mobile-close { display: none; } must appear after .np-icon-button so desktop never leaks the mobile close button")
	}
	if !strings.Contains(css, ".np-back-link {") || !strings.Contains(css, "display: inline-flex;") {
		t.Error("assets/input.css must style .np-back-link with display: inline-flex")
	}
}

func TestComponentSystemCascadeAndTypographyGuardrails(t *testing.T) {
	cssBytes, err := os.ReadFile("assets/input.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(cssBytes)

	for _, forbidden := range []string{
		".np-php-extension-summary > div",
		".np-php-extension-summary span",
	} {
		if strings.Contains(css, forbidden) {
			t.Errorf("assets/input.css must not reintroduce high-specificity legacy selector %q", forbidden)
		}
	}

	if !strings.Contains(css, ".np-pill .np-icon") {
		t.Error("assets/input.css must size and align .np-pill .np-icon")
	}

	unlayeredBtnLines := []string{}
	for _, line := range strings.Split(css, "\n") {
		if strings.Contains(line, ".np-routed button:not(") || strings.Contains(line, ".np-routed select, .np-routed button:not(") {
			unlayeredBtnLines = append(unlayeredBtnLines, line)
		}
	}
	if len(unlayeredBtnLines) != 2 {
		t.Fatalf("expected 2 unlayered .np-routed button override rules, found %d", len(unlayeredBtnLines))
	}
	for _, line := range unlayeredBtnLines {
		if !strings.Contains(line, ":not(.np-btn-sm)") {
			t.Errorf("unlayered button rule must exclude .np-btn-sm: %s", line)
		}
		if !strings.Contains(line, ":not([data-np-list-sort])") {
			t.Errorf("unlayered button rule must exclude [data-np-list-sort]: %s", line)
		}
		if !strings.Contains(line, ":not([data-np-domain-view])") {
			t.Errorf("unlayered button rule must exclude [data-np-domain-view]: %s", line)
		}
	}

	if n9 := strings.Count(css, "font-size: 9px;"); n9 != 0 {
		t.Errorf("assets/input.css must have 0 font-size: 9px rules, found %d", n9)
	}
	if n10 := strings.Count(css, "font-size: 10px;"); n10 > 1 {
		t.Errorf("assets/input.css may keep at most 1 font-size: 10px rule (collapsed rail counter badge), found %d", n10)
	}

	mailCSS, err := os.ReadFile("static/mail.css")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(mailCSS), ".np-mail-back") {
		t.Error("static/mail.css must not retain dead .np-mail-back rule")
	}
}

func TestPHPRuntimeInventoryUsesUnifiedPrimitives(t *testing.T) {
	var buf bytes.Buffer
	err := RoutedDashboardPage("Tools & Settings", auth.SessionUser{Role: auth.RoleAdmin, Email: "admin@nakpanel.test"}, dashboard.Data{}, DashboardActions{}, WorkspaceView{
		Route:         "tools-settings",
		SettingsFocus: "php",
		PHPRuntimeInventory: &types.RuntimeCapabilities{
			ComposerAvailable: true,
			ComposerVersion:   "2.10.3",
			WPCLIAvailable:    true,
			WPCLIVersion:      "2.12.0",
			PHPVersions:       []string{"8.4"},
			PHPRuntimes: []types.PHPRuntimeCapability{
				{
					Version:          "8.4",
					CLIAvailable:     true,
					CLIPath:          "/usr/bin/php8.4",
					FPMAvailable:     true,
					FPMPath:          "/usr/sbin/php-fpm8.4",
					FPMConfigValid:   true,
					OPcacheAvailable: true,
					Ready:            true,
					SupportStatus:    "active",
					Extensions:       []string{"mysqli", "opcache", "pdo_mysql"},
				},
			},
		},
	}).Render(context.Background(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	html := buf.String()
	if strings.Count(html, "<h1") != 1 {
		t.Errorf("PHP Runtime Inventory page should have exactly 1 <h1> heading, found %d", strings.Count(html, "<h1"))
	}
	for _, want := range []string{
		`class="np-subpage-bar"`,
		`class="np-back-link"`,
		`icons.svg#arrow-left`,
		`All tools and settings`,
		`<h1 id="settings-focus-title">PHP Runtime Inventory</h1>`,
		`class="np-tag-disclosure"`,
		`3 loaded extensions`,
		`class="np-tag">mysqli</span>`,
		`0 missing required extensions`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("PHP Runtime Inventory HTML missing %q", want)
		}
	}
}

func TestSiblingInventoryEmptyStatesAvoidOrphanTables(t *testing.T) {
	admin := auth.SessionUser{Role: auth.RoleAdmin, Email: "admin@nakpanel.test"}

	render := func(fn func(*bytes.Buffer) error) string {
		var buf bytes.Buffer
		if err := fn(&buf); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}

	customersHTML := render(func(b *bytes.Buffer) error {
		return routedCustomers(dashboard.Data{}, WorkspaceView{Route: "customers"}).Render(context.Background(), b)
	})
	if !strings.Contains(customersHTML, "np-empty-state") || !strings.Contains(customersHTML, "No customers yet") {
		t.Error("empty routedCustomers must render unified empty state")
	}
	if strings.Contains(customersHTML, "np-bulk-bar") || strings.Contains(customersHTML, "<table") {
		t.Error("empty routedCustomers must not render orphan bulk bar or table header")
	}

	subsHTML := render(func(b *bytes.Buffer) error {
		return routedSubscriptions(admin, dashboard.Data{}, WorkspaceView{Route: "subscriptions"}).Render(context.Background(), b)
	})
	for _, want := range []string{"np-empty-state", "No subscriptions yet", "Add subscription"} {
		if !strings.Contains(subsHTML, want) {
			t.Errorf("empty routedSubscriptions missing %q", want)
		}
	}
	if strings.Contains(subsHTML, "np-subscription-table") || strings.Contains(subsHTML, "np-subscription-bulk-meta") {
		t.Error("empty routedSubscriptions must not render orphan table or bulk meta")
	}

	resellersHTML := render(func(b *bytes.Buffer) error {
		return routedResellers(dashboard.Data{}, WorkspaceView{Route: "resellers"}).Render(context.Background(), b)
	})
	if !strings.Contains(resellersHTML, "np-empty-state") || !strings.Contains(resellersHTML, "No resellers yet") {
		t.Error("empty routedResellers must render unified empty state")
	}
	if strings.Contains(resellersHTML, "np-bulk-bar") || strings.Contains(resellersHTML, "<table") {
		t.Error("empty routedResellers must not render orphan bulk bar or table header")
	}

	for _, tc := range []struct {
		tab     string
		wantCTA string
	}{
		{"hosting", "Create plan"},
		{"addon", "Add an Add-on"},
		{"reseller", "Add Reseller Plan"},
	} {
		plansHTML := render(func(b *bytes.Buffer) error {
			return routedPlans(dashboard.Data{}, admin, WorkspaceView{Route: "plans", PlanType: tc.tab}).Render(context.Background(), b)
		})
		if !strings.Contains(plansHTML, "np-empty-state") || !strings.Contains(plansHTML, tc.wantCTA) {
			t.Errorf("empty routedPlans tab %q missing empty state or CTA %q", tc.tab, tc.wantCTA)
		}
		if strings.Contains(plansHTML, "np-plan-table") || strings.Contains(plansHTML, "np-bulk-bar") {
			t.Errorf("empty routedPlans tab %q must not render orphan plan table or bulk bar", tc.tab)
		}
	}

	resellerDetailHTML := render(func(b *bytes.Buffer) error {
		return routedResellerDetail(dashboard.Data{
			Resellers: []types.Reseller{{ID: 9, DisplayName: "Partner Co", Email: "partner@example.test", Status: "active"}},
		}, WorkspaceView{Route: "reseller-detail", DetailID: 9}).Render(context.Background(), b)
	})
	if !strings.Contains(resellerDetailHTML, `class="np-back-link"`) {
		t.Error("routedResellerDetail must use @backLink (class=\"np-back-link\")")
	}
}

func TestSubscriptionTableLayoutPreventsStatusCollisionAndDuplicateEmail(t *testing.T) {
	admin := auth.SessionUser{Role: auth.RoleAdmin, Email: "admin@nakpanel.test"}
	data := dashboard.Data{
		Subscriptions: []types.SubscriptionSummary{
			{
				ID:               1,
				SubscriptionName: "Legacy Unlimited subscription",
				PlanName:         "Legacy Unlimited",
				CustomerName:     "admin@nakpanel.test",
				CustomerEmail:    "admin@nakpanel.test",
				Status:           "active",
				ComplianceStatus: "compliant",
			},
		},
	}
	var buf bytes.Buffer
	if err := routedSubscriptions(admin, data, WorkspaceView{Route: "subscriptions"}).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	html := buf.String()
	if !strings.Contains(html, `class="np-subscription-status-stack"`) {
		t.Error("subscription status cell must wrap pills inside .np-subscription-status-stack")
	}
	subStart := strings.Index(html, `class="np-subscription-subscriber"`)
	if subStart < 0 {
		t.Fatal("missing .np-subscription-subscriber")
	}
	subEnd := strings.Index(html[subStart:], "</span>")
	subSnippet := html[subStart : subStart+subEnd]
	if got := strings.Count(subSnippet, "admin@nakpanel.test"); got != 1 {
		t.Errorf("expected admin@nakpanel.test once in .np-subscription-subscriber when CustomerName == CustomerEmail, found %d in %q", got, subSnippet)
	}

	cssBytes, err := os.ReadFile("assets/input.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(cssBytes)
	for _, want := range []string{
		".np-subscription-status-stack",
		"width: 180px;",
		"width: 116px;",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("assets/input.css missing %q", want)
		}
	}
}

func TestSubscriptionDetailSubpagesUseUnifiedPrimitivesAndCleanEmptyStates(t *testing.T) {
	admin := auth.SessionUser{Role: auth.RoleAdmin, Email: "admin@nakpanel.test"}
	zeroData := dashboard.Data{
		Subscriptions: []types.SubscriptionSummary{{
			ID: 1, CustomerID: 10, CustomerName: "admin@nakpanel.test", CustomerEmail: "admin@nakpanel.test",
			PlanID: 1, PlanName: "Legacy Unlimited", SubscriptionName: "Legacy Unlimited subscription",
			Status: "active", ComplianceStatus: types.SubscriptionComplianceCompliant,
			MaxSites: -1, MaxDatabases: -1, MaxBackups: -1, MaxMailboxes: 0,
		}},
		SubscriptionServices: dashboard.SubscriptionServicesData{
			Accounts: []types.SubscriptionSystemAccount{{
				ID: 1, SubscriptionID: 1, Username: "nps1d0f27e3d",
				EffectivePolicy: types.HostingPolicy{
					Permissions: types.HostingPermissionPolicy{SFTP: true, FTPS: true, ScheduledTasks: true},
				},
			}},
		},
	}
	renderTab := func(tab string) string {
		var buf bytes.Buffer
		if err := routedSubscriptionDetail(admin, zeroData, DashboardActions{CanCreateSite: true}, WorkspaceView{Route: "subscription-detail", DetailID: 1, Tab: tab}).Render(context.Background(), &buf); err != nil {
			t.Fatalf("render tab %q: %v", tab, err)
		}
		return buf.String()
	}

	overviewHTML := renderTab("overview")
	for _, want := range []string{`class="np-subpage-bar"`, `class="np-back-link"`, `All subscriptions`, `np-empty-block`} {
		if !strings.Contains(overviewHTML, want) {
			t.Errorf("subscription overview missing %q", want)
		}
	}

	backupsHTML := renderTab("backups")
	if !strings.Contains(backupsHTML, "No backups yet") {
		t.Error("empty Backups tab missing No backups yet")
	}
	if strings.Contains(backupsHTML, "np-backup-toolbar") || strings.Contains(backupsHTML, "Remove selected") {
		t.Error("empty Backups tab (BackupsUsed == 0) must hide orphan backup search/remove toolbar")
	}

	mailHTML := renderTab("mail")
	if !strings.Contains(mailHTML, "np-empty-block") || strings.Contains(mailHTML, `<p class="np-empty">No domains are hosted by this subscription.</p>`) {
		t.Error("empty Mail tab must render .np-empty-block instead of bare .np-empty paragraph")
	}

	accessHTML := renderTab("access")
	if !strings.Contains(accessHTML, `<div class="np-panel-actions"><a class="np-primary-link"`) {
		t.Error("Account Access tab must wrap primary dialog actions in .np-panel-actions")
	}

	tasksHTML := renderTab("tasks")
	if strings.Contains(tasksHTML, `<p class="np-empty">Add a hosted domain before creating a scheduled task.</p>`) {
		t.Error("empty Scheduled Tasks tab must not emit duplicate bare .np-empty paragraph outside .np-empty-block")
	}
}
