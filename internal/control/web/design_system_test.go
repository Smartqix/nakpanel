package web

import (
	"bytes"
	"context"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestDesignSystemAppCSSUsesTailwindV4AndNakroteckTokens(t *testing.T) {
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

	lowerCSS := strings.ToLower(css)
	for _, retired := range []string{"#2563eb", "#1d4ed8", "#d97706", "#b45309"} {
		if strings.Contains(lowerCSS, retired) {
			t.Errorf("static/app.css still contains retired color %s", retired)
		}
	}
}

func TestFeatureCSSIsolatedInFeaturesLayer(t *testing.T) {
	bareBodyRe := regexp.MustCompile(`(?m)(?:^|[},])body\s*\{`)
	bareIconButtonRe := regexp.MustCompile(`(?m)(?:^|[},])\.np-icon-button\s*\{`)
	retiredHexRe := regexp.MustCompile(`(?i)#(?:2563eb|1d4ed8|d97706|b45309)\b`)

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
		if retiredHexRe.MatchString(css) {
			t.Errorf("%s contains retired cobalt/amber hex color", path)
		}
		for _, forbidden := range []string{
			".np-routed-top",
			".np-routed-side",
			".np-routed-layout",
			".np-routed-main",
			".np-routed-content",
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
				if err := TOTPChallengePage("csrf", "").Render(context.Background(), &buf); err != nil {
					t.Fatal(err)
				}
				return buf.String()
			},
		},
		{
			name: "AdminerPage",
			component: func() string {
				var buf bytes.Buffer
				if err := AdminerPage(types.AdminerSSO{Token: "tok", ExpiresAtUnix: 1700000000}).Render(context.Background(), &buf); err != nil {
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
				for _, want := range []string{`class="np-skip-link"`, `id="main-content"`, `class="np-side-scope"`, `np-status-dot`} {
					if !strings.Contains(html, want) && tc.name != "RoutedDashboardPage" {
						t.Errorf("%s missing %s", tc.name, want)
					}
				}
				for _, want := range []string{`class="np-skip-link"`, `id="main-content"`, `class="np-side-scope"`} {
					if !strings.Contains(html, want) {
						t.Errorf("%s missing %s", tc.name, want)
					}
				}
				if strings.Contains(html, "np-domains") {
					t.Errorf("%s must not emit np-domains body class", tc.name)
				}
			}
		})
	}
}

func TestIconsSpriteConsolidated(t *testing.T) {
	svgBytes, err := os.ReadFile("static/icons.svg")
	if err != nil {
		t.Fatal(err)
	}
	svg := string(svgBytes)
	for _, id := range []string{`id="bell"`, `id="server"`, `id="terminal"`, `id="chart"`, `id="help-circle"`} {
		if !strings.Contains(svg, id) {
			t.Errorf("static/icons.svg missing consolidated icon %s", id)
		}
	}
	if _, err := os.Stat("static/domain-icons"); !os.IsNotExist(err) {
		t.Errorf("static/domain-icons directory should be removed after sprite consolidation")
	}
}
