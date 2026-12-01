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
				if err := LoginPage().Render(context.Background(), &buf); err != nil {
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

	toolsTempl, err := os.ReadFile("tools_settings.templ")
	if err != nil {
		t.Fatal(err)
	}
	powerIdx := strings.Index(string(toolsTempl), `id="host-power-dialog"`)
	if powerIdx < 0 {
		t.Fatal("tools_settings.templ missing host-power-dialog")
	}
	powerEnd := strings.Index(string(toolsTempl)[powerIdx:], "</dialog>")
	if powerEnd < 0 {
		t.Fatal("tools_settings.templ missing closing </dialog> for host-power-dialog")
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
	for _, id := range []string{`id="bell"`, `id="server"`, `id="terminal"`, `id="chart"`, `id="help-circle"`, `id="lock"`} {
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
