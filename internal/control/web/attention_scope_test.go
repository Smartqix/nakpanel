package web

import (
	"strings"
	"testing"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/control/operations"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestMonitoredIssueHidesOnlyTheSameStoredProblem(t *testing.T) {
	expired := dashboard.NullableTime{Time: time.Now().Add(-time.Hour), Valid: true}
	data := dashboard.Data{Sites: []dashboard.Site{{ID: 7, Domain: "shop.test", Status: "failed", LastError: "nginx failed", TLSStatus: "active", TLSExpiresAt: expired}}}
	titles := func(kind string) string {
		view := WorkspaceView{}
		view.Operations.Issues = []operations.Issue{{ID: 1, Kind: kind, State: "open", Severity: "warning", Title: "Monitored", Resource: operations.Resource{Kind: operations.ResourceSite, ID: 7}}}
		var all []string
		for _, item := range cockpitNeedsAttention(data, view) {
			all = append(all, item.Title+" → "+item.ActionURL)
		}
		return strings.Join(all, "\n")
	}
	backup, tls := titles("backup"), titles("tls")
	if !strings.Contains(backup, "tab=ssl") {
		t.Errorf("a backup warning hid the certificate problem:\n%s", backup)
	}
	if strings.Contains(tls, "tab=ssl") {
		t.Errorf("the same certificate problem is counted twice:\n%s", tls)
	}
	if strings.Count(tls, "shop.test") == 0 {
		t.Errorf("a certificate issue hid the failed website:\n%s", tls)
	}
}

func TestSidebarNeverClaimsHealthItDidNotCheck(t *testing.T) {
	user := auth.SessionUser{Role: auth.RoleAdmin}
	if got := sidebarAttention(user, dashboard.Data{}, WorkspaceView{StatusUnknown: true}); !strings.HasPrefix(attentionHealthLabel(got), "Status unknown") {
		t.Errorf("failed check reads %q", attentionHealthLabel(got))
	}
	if got := sidebarAttention(user, dashboard.Data{}, WorkspaceView{}); attentionHealthLabel(got) != "No problems found" {
		t.Errorf("clean check reads %q", attentionHealthLabel(got))
	}
	client := sidebarAttention(auth.SessionUser{Role: auth.RoleClient}, dashboard.Data{}, WorkspaceView{})
	if attentionHealthLabel(client) != "No problems found with your websites" {
		t.Errorf("customer check reads %q", attentionHealthLabel(client))
	}
}

func TestSuspensionTextStatesEveryConsequence(t *testing.T) {
	for _, text := range []string{suspendCustomerWarning("Ada", 3), suspendCustomersTemplate, resellerStatusWarning(types.Reseller{DisplayName: "North", Status: "active"}, 2)} {
		for _, want := range []string{"email", "FTP", "scheduled task", "cannot sign in", "Nothing is deleted"} {
			if !strings.Contains(strings.ReplaceAll(text, "mailbox", "email"), want) {
				t.Errorf("suspension text does not mention %q: %s", want, text)
			}
		}
	}
	if !strings.Contains(suspendCustomerWarning("Ada", 1), "1 website ") || !strings.Contains(suspendCustomerWarning("Ada", 3), "3 websites") {
		t.Error("the number of websites is missing or misspelled")
	}
}

func TestPlanFiltersOfferOnlyRealStates(t *testing.T) {
	plans := []types.ResellerPlan{{ID: 1, Name: "Small", IsActive: true}, {ID: 2, Name: "Large", IsActive: false}}
	if got := filteredResellerPlans(plans, WorkspaceView{StatusFilter: "inactive"}); len(got) != 1 || got[0].ID != 2 {
		t.Errorf("reseller plan status filter returned %+v", got)
	}
	if got := filteredResellerPlans(plans, WorkspaceView{SearchQuery: "SMALL"}); len(got) != 1 || got[0].ID != 1 {
		t.Errorf("reseller plan search returned %+v", got)
	}
	if strings.Join(planStatusFilters("reseller"), ",") != "active,inactive" || strings.Join(planStatusFilters("hosting"), ",") != "draft,active,retired" {
		t.Error("status choices do not match the states these plans have")
	}
}
