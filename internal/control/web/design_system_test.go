package web

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestDesignSystemAppCSSUsesTailwindV4AndNakroteckTokens(t *testing.T) {
	tokens, err := os.ReadFile("assets/tokens.css")
	if err != nil {
		t.Fatal(err)
	}
	inputBytes, err := os.ReadFile("assets/input.css")
	if err != nil {
		t.Fatal(err)
	}
	inputCSS := string(tokens) + string(inputBytes)
	if !strings.Contains(string(tokens), "@layer theme, base, components, features, touch, utilities;") {
		t.Error("assets/tokens.css must declare canonical @layer theme, base, components, features, touch, utilities; order")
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
				if err := LoginPage(SignInView{}).Render(context.Background(), &buf); err != nil {
					t.Fatal(err)
				}
				return buf.String()
			},
		},
		{
			name: "TOTPChallengePage",
			component: func() string {
				var buf bytes.Buffer
				if err := TOTPChallengePage("csrf", "Invalid code", false).Render(context.Background(), &buf); err != nil {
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
			if !strings.Contains(html, AssetURL("shell-init.js")) {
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
				for _, want := range []string{`np-auth`, `np-brand-mark`, AssetURL("signin.css"), AssetURL("signin.js"), AssetURL("fonts/inter-latin.woff2")} {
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
		iconRef("briefcase"),
		iconRef("log-out"),
		iconRef("panel-left-close"),
		iconRef("panel-left-open"),
		`class="np-icon-button np-mobile-close"`,
		`class="np-side-mobile-search"`,
		`class="np-side-health-text">No problems</span>`,
		`class="np-brand-health-dot np-side-health-ok" title="No problems found"`,
		`data-np-tooltip="Collapse sidebar ([)"`,
		`data-np-tooltip="Sign out"`,
	} {
		if !strings.Contains(adminHTML, want) {
			t.Errorf("admin sidebar missing %q", want)
		}
	}
	if strings.Contains(adminHTML, iconRef("corner-up-left")) {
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
	if !strings.Contains(resellerBuf.String(), iconRef("chart")) {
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
	cssSources := []string{"assets/input.css", "assets/shared.css", "assets/signin.css"}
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

// TestStylesDefineNoUnusedClasses keeps dead styles out of the stylesheet that
// every page downloads. A name ending in "-" is built at run time, so it covers
// every class that starts with it.
func TestStylesDefineNoUnusedClasses(t *testing.T) {
	var sources []string
	for _, pattern := range []string{"*.templ", "*.go", "static/*.js", "../http/*.go"} {
		files, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		sources = append(sources, files...)
	}
	names := regexp.MustCompile(`np-[a-z0-9-]+`)
	used, prefixes := map[string]bool{}, []string{}
	for _, file := range sources {
		if strings.HasSuffix(file, "_test.go") || strings.HasSuffix(file, "_templ.go") {
			continue
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range names.FindAllString(string(raw), -1) {
			if !used[name] && strings.HasSuffix(name, "-") {
				prefixes = append(prefixes, name)
			}
			used[name] = true
		}
	}
	styles, err := filepath.Glob("static/*.css")
	if err != nil {
		t.Fatal(err)
	}
	comments, classes := regexp.MustCompile(`(?s)/\*.*?\*/`), regexp.MustCompile(`\.(np-[a-z0-9-]+)`)
	for _, file := range append(styles, "assets/input.css", "assets/shared.css", "assets/signin.css") {
		if file == "static/app.css" || file == "static/signin.css" {
			continue // Built from the assets.
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range classes.FindAllStringSubmatch(comments.ReplaceAllString(string(raw), ""), -1) {
			name := match[1]
			if !used[name] && !slices.ContainsFunc(prefixes, func(prefix string) bool { return strings.HasPrefix(name, prefix) }) {
				t.Errorf("%s styles .%s, which no page uses", file, name)
				used[name] = true
			}
		}
	}
}

// TestTextSizesComeFromTheScale keeps every size on the five steps in
// tokens.css, the smallest of which is 12px.
func TestTextSizesComeFromTheScale(t *testing.T) {
	styles, err := filepath.Glob("static/*.css")
	if err != nil {
		t.Fatal(err)
	}
	sizes := regexp.MustCompile(`font(?:-size)?:[^;}]*\d(?:px|rem|em|pt|%)`)
	for _, file := range append(styles, "assets/input.css", "assets/shared.css", "assets/signin.css") {
		if file == "static/app.css" || file == "static/signin.css" {
			continue // Built from the assets.
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for number, line := range strings.Split(string(raw), "\n") {
			if found := sizes.FindString(line); found != "" {
				t.Errorf("%s:%d: %q must use a --np-text-* token", file, number+1, found)
			}
		}
	}
	tokens, err := os.ReadFile("assets/tokens.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range regexp.MustCompile(`--np-text-[a-z]+: (\d+)px`).FindAllStringSubmatch(string(tokens), -1) {
		if size, _ := strconv.Atoi(step[1]); size < 12 {
			t.Errorf("tokens.css: %s is under 12px", step[0])
		}
	}
}

// Dates, sizes and prices come from the display package and from
// static/format.js, so one event never reads two ways.
func TestDatesAndSizesUseTheSharedFormats(t *testing.T) {
	own := regexp.MustCompile(`\.Format\("[^"]*Jan|\.Format\("2006-01-02 15|toLocaleDateString|toLocaleTimeString|new Date\([^)]*\)\.toLocaleString|Intl\.DateTimeFormat|\d [KMG]iB|formatPrice|%d MB"`)
	for _, pattern := range []string{"*.templ", "*.go", "static/*.js", "../http/*.go", "../quota/*.go"} {
		files, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_templ.go") || strings.HasSuffix(file, "_test.go") {
				continue
			}
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for number, line := range strings.Split(string(raw), "\n") {
				if found := own.FindString(line); found != "" {
					t.Errorf("%s:%d: %q must use the shared date, size or price format", file, number+1, found)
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

	// Every rule belongs to a layer: an unlayered rule silently beats all others.
	depth, layered := 0, false
	for number, line := range strings.Split(css, "\n") {
		text := strings.TrimSpace(line)
		if depth == 0 && strings.HasSuffix(text, "{") {
			layered = strings.HasPrefix(text, "@layer") || strings.HasPrefix(text, "@theme") || strings.HasPrefix(text, "@font-face") || strings.HasPrefix(text, "@keyframes") || strings.HasPrefix(text, "@property")
		} else if depth == 0 && strings.Contains(text, "{") {
			layered = false
		}
		if depth == 0 && strings.Contains(text, "{") && !layered && !strings.HasPrefix(text, "/*") {
			t.Errorf("assets/input.css:%d: rule outside a cascade layer: %s", number+1, text)
		}
		depth += strings.Count(line, "{") - strings.Count(line, "}")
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
		iconRef("arrow-left"),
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

func TestSubscriptionRowNamesTheCustomerOnce(t *testing.T) {
	data := dashboard.Data{Subscriptions: []types.SubscriptionSummary{{
		ID: 1, SubscriptionName: "Main hosting", PlanName: "Unlimited", Status: "active", ComplianceStatus: "compliant",
		CustomerName: "owner@example.test", CustomerEmail: "owner@example.test",
	}}}
	html := renderDrawerComponent(t, subscriptionTable(data.Subscriptions, true, WorkspaceView{Route: "subscriptions"}))
	if got := strings.Count(html, ">owner@example.test<"); got != 1 {
		t.Errorf("the customer is shown %d times, want once when the name is the email address", got)
	}
	if strings.Contains(html, "np-status-pill") {
		t.Error("an active subscription within its limits must not carry a status pill")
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
	for _, want := range []string{`class="np-subpage-bar"`, `class="np-back-link"`, `All subscriptions`, `np-empty-state`} {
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
	if !strings.Contains(mailHTML, "np-empty-state") || strings.Contains(mailHTML, `<p class="np-empty">This subscription has no websites yet.</p>`) {
		t.Error("empty Mail tab must render .np-empty-state instead of bare .np-empty paragraph")
	}

	accessHTML := renderTab("access")
	if !strings.Contains(accessHTML, `<div class="np-panel-actions"><a class="np-btn np-btn-primary"`) {
		t.Error("Account Access tab must wrap primary dialog actions in .np-panel-actions")
	}

	tasksHTML := renderTab("tasks")
	if strings.Contains(tasksHTML, `<p class="np-empty">Add a website before creating a scheduled task.</p>`) {
		t.Error("empty Scheduled Tasks tab must not emit duplicate bare .np-empty paragraph outside .np-empty-state")
	}
}

// Phones take every control size from one token and one rule, so a feature
// style cannot leave a target below 44px.
func TestPhoneTouchTargetsComeFromOneRule(t *testing.T) {
	css := string(appCSS)
	start := strings.LastIndex(css, "@layer touch{")
	if start < 0 {
		t.Fatal("static/app.css has no touch layer")
	}
	for _, want := range []string{"max-width:760px", "min-height:var(--np-control-h)", "min-width:var(--np-control-h)"} {
		if !strings.Contains(css[start:], want) {
			t.Errorf("touch layer is missing %q", want)
		}
	}
	if !strings.Contains(css, "--np-control-h:44px") {
		t.Error("phones must raise --np-control-h to 44px")
	}
}

func TestRejectedVerificationKeepsTheCorrectFormActive(t *testing.T) {
	for _, recovery := range []bool{false, true} {
		var buf bytes.Buffer
		if err := TOTPChallengePage("csrf", "Try again", recovery).Render(context.Background(), &buf); err != nil {
			t.Fatal(err)
		}
		code, alternate, found := strings.Cut(buf.String(), "<details")
		if !found || strings.Contains(alternate, " open") != recovery {
			t.Fatal("the recovery disclosure must reflect the submitted method")
		}
		for _, marker := range []string{"autofocus", `aria-describedby="verification-error"`, `aria-invalid="true"`} {
			if strings.Contains(code, marker) == recovery || strings.Contains(alternate, marker) != recovery {
				t.Errorf("expected %s only on the failed field (recovery=%v)", marker, recovery)
			}
		}
	}
}
