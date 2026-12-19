package web

import (
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestSettingsDirectoryScopesAndCapacityPolicy(t *testing.T) {
	data := dashboard.Data{CommittedDiskMB: 200}
	data.Settings.ServerDiskCapacityMB = 100
	data.Settings.OversellPolicy = "cap"
	actions := DashboardActions{CanManageQuotas: true, CanUsePhase6: true}
	for _, tc := range []struct {
		actions DashboardActions
		enabled bool
	}{{actions, true}, {DashboardActions{}, false}} {
		body := renderDataSettings(t, settingsSection(data, tc.actions, WorkspaceView{}))
		for _, path := range []string{"/tools-settings/capacity", "/tools-settings/databases"} {
			if strings.Contains(body, path) != tc.enabled {
				t.Errorf("wrong visibility of %s for %+v", path, tc.actions)
			}
		}
		if strings.Contains(body, "<form") || strings.Contains(body, "<dialog") {
			t.Fatal("settings directory should only link to editors")
		}
	}
	view := WorkspaceView{SettingsFocus: "capacity", CSRFToken: "capacity-token"}
	body := renderDataSettings(t, settingsSection(data, actions, view))
	for _, marker := range []string{"<h1", "Over capacity", "capacity-token", `action="/settings/oversell"`, `value="cap" checked`} {
		if strings.Count(body, marker) != 1 {
			t.Errorf("expected one %q on capacity page", marker)
		}
	}
	if strings.Contains(body, "data-np-settings-search") {
		t.Error("directory rendered on a focused page")
	}
	data.PlanLoadError = "unavailable"
	if strings.Contains(renderDataSettings(t, settingsSection(data, actions, view)), "<form") {
		t.Fatal("cannot safely edit capacity without the current policy")
	}
}

func TestComponentsPrioritizeFailuresAndLabelStaleInventory(t *testing.T) {
	data := dashboard.Data{Capabilities: types.RuntimeCapabilities{PHPVersions: []string{"8.5"}}}
	view := WorkspaceView{ManagerReady: true, ServerPulse: &types.ServerInventory{
		Services:    []types.ManagedService{{ID: "web", DisplayName: "nginx", ActiveState: "active", Available: true}},
		PHPHandlers: []types.PHPHandlerState{{Version: "8.5", FullVersion: "8.5.1"}},
	}}
	rows := componentChecks(data, view)
	if rows[0].State != "unavailable" || rows[len(rows)-1].State != "ready" {
		t.Fatal("checks requiring attention should appear first")
	}
	body := renderDataSettings(t, serverComponents(data, view))
	if strings.Contains(body, "8.5.1") || !strings.Contains(body, "Live service status is unavailable") {
		t.Fatal("stale inventory should not provide live versions")
	}
	view.ServerPulseFresh = true
	data.CapabilityLoadError = "unavailable"
	states := map[string]string{}
	for _, row := range componentChecks(data, view) {
		states[row.ID] = row.State
	}
	if states["runtime-8.5"] != "unknown" || states["unit-web"] != "active" || states["database-manager"] != "ready" {
		t.Fatalf("independent checks must remain accurate when capabilities fail: %v", states)
	}
}

func TestComponentServiceResultMatchesManagedServices(t *testing.T) {
	for _, tc := range []struct {
		result, want string
	}{{"success", "active"}, {"", "active"}, {"exit-code", "failed"}} {
		view := WorkspaceView{ServerPulseFresh: true, ServerPulse: &types.ServerInventory{
			Services: []types.ManagedService{{ID: "web", ActiveState: "active", Available: true, Result: tc.result}},
		}}
		var service componentCheck
		for _, row := range componentChecks(dashboard.Data{}, view) {
			if row.ID == "unit-web" {
				service = row
			}
		}
		if service.State != tc.want || (service.Guidance != "") != (tc.want == "failed") || service.URL != "/tools-settings/services#service-web" {
			t.Errorf("result %q produced unexpected component %+v", tc.result, service)
		}
	}
}
