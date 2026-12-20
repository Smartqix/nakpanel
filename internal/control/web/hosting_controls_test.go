package web

import (
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/control/quota"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestHostingControlsGroupPlanPermissions(t *testing.T) {
	p := quota.Plan{ID: 32, Name: "Team"}
	p.HostingPolicy.Permissions = types.HostingPermissionPolicy{PostgreSQL: true, WordPressMultisite: true, WAF: true}
	p.HostingPolicy.Web.RequestFilter = "waf"
	body := renderDataSettings(t, hostingControls(dashboard.Data{Plans: []quota.Plan{p}}))
	for _, want := range []string{"Applications", "PostgreSQL", "Multisite", "Firewall", "DNSSEC", "/service-plans/32?tab=advanced", "/service-plans/32?tab=services", "/tools-settings/components"} {
		if !strings.Contains(body, want) {
			t.Error(want)
		}
	}
	if n := strings.Count(body, "Allowed"); n != 3 {
		t.Errorf("allowed grants: %d", n)
	}
	for _, grant := range []bool{false, true} {
		field := renderDataSettings(t, requestFilterField("site_request_filter", "standard", grant))
		if strings.Contains(field, "value=\"waf\"") != grant {
			t.Errorf("WAF visibility for grant %v", grant)
		}
	}
}

func TestSettingsBreadcrumbUsesPageNotShortcut(t *testing.T) {
	for page, group := range map[string]string{"hosting-controls": "Provider settings", "security": "Security", "backups": "Recovery & activity", "components": "Server"} {
		if got := settingsFocusTrail(page); got != group {
			t.Errorf("%s got %q want %q", page, got, group)
		}
	}
}

func TestHostingControlsLinksAndIdentity(t *testing.T) {
	p := quota.Plan{ID: 3, Name: "Managed", ResellerID: 7, LifecycleStatus: types.PlanLifecycleActive}
	p.HostingPolicy.Permissions = types.HostingPermissionPolicy{Staging: true, Mail: true, Git: true, WordPressToolkit: true, ManagedPHPDeployments: true}
	body := renderDataSettings(t, hostingControls(dashboard.Data{Plans: []quota.Plan{p}, Resellers: []types.Reseller{{ID: 7, DisplayName: "Team"}}}))
	for _, want := range []string{"Managed Team", "Staging", "Mail", "Git", "WordPress Toolkit", "Managed PHP", "data-np-plan-search", "/service-plans/3?tab=services#plan-security", "/service-plans/3?tab=advanced#plan-filter", "/service-plans/3?tab=defaults#plan-dnssec", "/service-plans?type=addon"} {
		if !strings.Contains(body, want) {
			t.Error(want)
		}
	}
	if n := strings.Count(body, "Allowed"); n != 5 {
		t.Errorf("want 5 grants, got %d", n)
	}
}

func TestPlanResourceFieldsAndSettingsScope(t *testing.T) {
	for _, addon := range []bool{true, false} {
		for _, provider := range []bool{true, false} {
			view := WorkspaceView{Route: "plan-new", PlanTab: "services", ShowHostingControls: provider}
			if addon {
				view.Route = "addon-new"
			}
			html := renderDataSettings(t, routedPlanEditor(quota.Plan{}, dashboard.Data{}, view, addon))
			for _, field := range []string{"cpu_percent", "memory_limit_mb", "max_tasks", "max_database_users", "valkey_memory_mb", "max_mail_aliases", "max_scheduled_tasks", "max_wordpress_sites"} {
				if strings.Count(html, `name="`+field+`"`) != 1 {
					t.Errorf("addon=%v missing or duplicate %s", addon, field)
				}
			}
			if strings.Contains(html, `href="/tools-settings/`) != provider {
				t.Errorf("unexpected link exposure for provider=%v", provider)
			}
			if strings.Contains(html, `name="hosting_enabled"`) == addon {
				t.Error("add-on cannot change subscription hosting mode")
			}
			if !strings.Contains(html, `data-np-plan-tab="services" aria-current="page"`) {
				t.Error("missing active plan tab")
			}
		}
	}
}
