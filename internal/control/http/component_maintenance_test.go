package panelhttp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestComponentMaintenanceIsOptInReadOnlyAndAdminOnly(t *testing.T) {
	for _, tc := range []struct {
		name          string
		role          auth.Role
		query         string
		prefetch      bool
		status, calls int
	}{
		{"normal visit", auth.RoleAdmin, "", false, 200, 0},
		{"prefetch", auth.RoleAdmin, "?updates=check", true, 200, 0},
		{"check", auth.RoleAdmin, "?updates=check", false, 200, 1},
		{"client", auth.RoleClient, "?updates=check", false, 403, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := &phase26CoreServerAdminFake{updateState: types.UpdateState{CheckedAt: time.Now(), LastRefreshAt: time.Now().Add(-time.Hour), SecurityCount: 3, NormalCount: 2, RebootRequired: true}}
			handler, _ := newTestHandlerWithOptions(t, tc.role, ServerOptions{ServerAdmin: provider, DashboardReader: &fakeDashboardReader{}})
			email, pass := "admin@nakpanel.test", "NakpanelAdmin!2026"
			if tc.role == auth.RoleClient {
				email, pass = "client@nakpanel.test", "NakpanelClient!2026"
			}
			req := httptest.NewRequest(http.MethodGet, "https://panel.test/tools-settings/components"+tc.query, nil)
			if tc.prefetch {
				req.Header.Set("Sec-Purpose", "prefetch")
			}
			addAuthenticatedCookie(req, login(t, handler, email, pass))
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.status || provider.updateCalls != tc.calls || provider.dryRunCalls != 0 || provider.controlCalls != 0 {
				t.Fatalf("status %d inventory %d mutation %d/%d", rec.Code, provider.updateCalls, provider.dryRunCalls, provider.controlCalls)
			}
			if tc.calls == 1 {
				for _, expected := range []string{"3 security", "2 standard", "Restart options", "/tools-settings/backups", "/tools-settings/updates", "data-np-no-prefetch"} {
					if !strings.Contains(rec.Body.String(), expected) {
						t.Errorf("missing %q", expected)
					}
				}
			}
		})
	}
}
