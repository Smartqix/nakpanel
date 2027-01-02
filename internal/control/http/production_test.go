package panelhttp

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
)

func TestProductionReadinessAccess(t *testing.T) {
	for _, test := range []struct {
		role        auth.Role
		email, pass string
		status      int
	}{
		{auth.RoleAdmin, "admin@nakpanel.test", "NakpanelAdmin!2026", 200},
		{auth.RoleClient, "client@nakpanel.test", "NakpanelClient!2026", 403},
		{auth.RoleReseller, "reseller@nakpanel.test", "NakpanelReseller!2026", 403},
	} {
		handler, _ := newTestHandlerWithOptions(t, test.role, ServerOptions{DashboardReader: &fakeDashboardReader{}})
		cookie := login(t, handler, test.email, test.pass)
		req := httptest.NewRequest("GET", "https://panel.test/tools-settings/readiness", nil)
		addAuthenticatedCookie(req, cookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != test.status {
			t.Fatalf("%s got %d", test.role, rec.Code)
		}
		if test.status == 200 && (!strings.Contains(rec.Body.String(), "Checks unavailable") || !strings.Contains(rec.Header().Get("Cache-Control"), "no-store")) {
			t.Error("database outage must not show a cached success")
		}
	}
}

func TestReadinessSections(t *testing.T) {
	req := httptest.NewRequest("GET", "/tools-settings/readiness", nil)
	want := dashboard.LoadPlansAndSettings | dashboard.LoadSubscriptions | dashboard.LoadCapabilities
	for _, shell := range []bool{false, true} {
		if got := workspaceSections(req, "tools-settings", "", 0, shell); got&want != want {
			t.Errorf("shell=%t missing sections %b", shell, want&^got)
		}
	}
}
