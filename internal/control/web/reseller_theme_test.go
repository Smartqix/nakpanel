package web

import (
	"bytes"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestResellerPaletteRolesAndForm(t *testing.T) {
	for _, tc := range []struct {
		role      auth.Role
		raw, want string
	}{
		{auth.RoleAdmin, "plum", "default"},
		{auth.RoleClient, "ocean", "ocean"},
		{auth.RoleReseller, "plum", "plum"},
		{auth.RoleReseller, "custom", "default"},
	} {
		var html bytes.Buffer
		if err := RoutedDashboardPage("Panel", auth.SessionUser{Role: tc.role, PanelBrand: "Studio <x>", PanelTheme: tc.raw}, dashboard.Data{}, DashboardActions{}, WorkspaceView{Route: "dashboard"}).Render(t.Context(), &html); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(html.String(), `data-np-palette="`+tc.want+`"`) || strings.Contains(html.String(), "Studio <x>") {
			t.Fatalf("palette not restricted and escaped for %s", tc.role)
		}
		if strings.Contains(html.String(), "Studio &lt;x&gt;") != (tc.role != auth.RoleAdmin) {
			t.Fatalf("incorrect role scope for branding %s", tc.role)
		}
	}
	var html bytes.Buffer
	if err := routedResellerDetail(dashboard.Data{Resellers: []types.Reseller{{ID: 3, PanelBrand: "Studio", PanelTheme: "ocean"}}}, WorkspaceView{DetailID: 3, CSRFToken: "themetoken"}).Render(t.Context(), &html); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Panel accent", `value="ocean" checked`, `name="previous_theme" value="ocean"`, "themetoken", "/resellers/3/branding", "Plum", "Ocean"} {
		if !strings.Contains(html.String(), want) {
			t.Errorf("missing %s", want)
		}
	}
}
