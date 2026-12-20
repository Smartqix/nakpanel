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
