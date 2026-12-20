package web

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestDomainDatabaseWorkspaceActions(t *testing.T) {
	var out bytes.Buffer
	err := domainDatabases(dashboard.Site{ID: 58, SubscriptionID: 39, Domain: "example.test"}, types.SubscriptionSummary{MaxDatabases: -1}, []dashboard.Database{{ID: 30, Name: "app_db", Status: "active"}}, DashboardActions{CanCreateDatabase: true}, WorkspaceView{ManagerReady: true}).Render(context.Background(), &out)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Open phpMyAdmin", "Connection details", `aria-label="Close connection details"`, `data-np-dialog-close>Close</button>`, "Laravel · .env", "WordPress · wp-config.php", "Storage and largest tables", "Reset password", `name="password"`, `data-np-domain-db-form`, `data-np-db-status-url`} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestDomainDatabaseHostedPostgres(t *testing.T) {
	data := dashboard.Data{}
	data.SubscriptionServices.SitePolicies = []dashboard.SitePolicy{{SiteID: 7, EffectivePolicy: types.HostingPolicy{Permissions: types.HostingPermissionPolicy{Databases: true, PostgreSQL: true}}}}
	data.Capabilities.PostgreSQLAvailable = true
	for _, tc := range []struct {
		site           int64
		ready, granted bool
	}{{7, true, true}, {8, true, false}, {7, false, true}} {
		data.Capabilities.PostgreSQLAvailable = tc.ready
		view := databaseWorkspaceView(WorkspaceView{ManagerReady: true}, data, tc.site)
		body := renderDataSettings(t, domainDatabases(dashboard.Site{ID: tc.site}, types.SubscriptionSummary{MaxDatabases: 5}, []dashboard.Database{{ID: 1, Name: "example_app", User: "example_role", Engine: "pgsql", Status: "active"}}, DashboardActions{CanCreateDatabase: true}, view))
		if strings.Contains(body, "phpMyAdmin") || !strings.Contains(body, "Connection details") {
			t.Fatal("wrong actions")
		}
		for _, want := range []string{`value="pgsql"`, "Reset password"} {
			if strings.Contains(body, want) != (tc.granted && tc.ready) {
				t.Errorf("incorrect visibility for %v, %s", tc, want)
			}
		}
		if strings.Contains(body, "PostgreSQL is unavailable") != (tc.granted && !tc.ready) {
			t.Fatal("availability notice")
		}
	}
	body := renderDataSettings(t, settingsSection(data, DashboardActions{}, WorkspaceView{}))
	if !strings.Contains(body, `/tools-settings/components#postgresql`) {
		t.Error("missing PostgreSQL readiness shortcut")
	}
}
