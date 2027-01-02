package web

import (
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestSubscriptionDeletionHidesMutationFormsOnEveryTab(t *testing.T) {
	data := detailFixture()
	data.Subscriptions[0].Deleting = true
	for _, tab := range subscriptionTabs {
		html := renderIntegratedSubscription(t, data, auth.RoleAdmin, tab, 0)
		if !strings.Contains(html, "This subscription is being deleted.") || strings.Contains(html, `method="post"`) || strings.Contains(html, "Add website") {
			t.Errorf("tab %s must show deletion progress without mutation controls", tab)
		}
	}
}

func TestSubscriptionAccessResetsExistingAccountAndSubmitsDisabledState(t *testing.T) {
	data := detailFixture()
	policy := &data.SubscriptionServices.Accounts[0].EffectivePolicy
	policy.Permissions.SFTP, policy.Permissions.FTPS, policy.Access.FTPSEnabled, policy.Permissions.ScheduledTasks = true, true, true, true
	data.SubscriptionServices.FTP = []types.FTPAccount{{ID: 5, SubscriptionID: 42, SiteID: 7, Name: "site-only"}, {ID: 8, SubscriptionID: 42, Name: "primary"}}
	access := renderIntegratedSubscription(t, data, auth.RoleAdmin, "access", 0)
	requireDrawer(t, access, "subscription-ftps-dialog-42", "/subscriptions/42/ftp", `name="resource_id" value="8"`, `name="name" value="primary" readonly`, "Reset FTPS password", `name="password" required`)
	if strings.Contains(access, "Create FTPS account") || strings.Contains(access, `name="resource_id" value="5"`) {
		t.Fatal("offered duplicate primary or site account edit")
	}
	fallback := `type="hidden" name="enabled" value="false"`
	if strings.Count(access, fallback) != 2 || strings.Count(access, `name="enabled" value="true" checked`) != 1 || !strings.Contains(renderIntegratedSubscription(t, data, auth.RoleAdmin, "tasks", 0), fallback) {
		t.Fatal("unchecked enabled must submit false for SFTP, FTPS and scheduled tasks")
	}
}

func TestCustomerAndResellerCreationPrerequisites(t *testing.T) {
	customer := renderDrawerComponent(t, customerDialog(WorkspaceView{}))
	if !strings.Contains(customer, "data-np-customer-login") || !strings.Contains(customer, "data-np-customer-password hidden") || !strings.Contains(customer, "data-np-generated-password disabled") {
		t.Fatal("contact-only form must disable password by default")
	}
	data := dashboard.Data{ResellerPlans: []types.ResellerPlan{{ID: 1, Name: "Unavailable"}}}
	empty := renderDrawerComponent(t, resellerDialog(data, WorkspaceView{}))
	if strings.Contains(empty, `action="/resellers"`) || !strings.Contains(empty, `href="/service-plans?type=reseller"`) {
		t.Fatal("missing route to enable a reseller plan")
	}
	data.ResellerPlans = append(data.ResellerPlans, types.ResellerPlan{ID: 2, Name: "Starter", IsActive: true})
	ready := renderDrawerComponent(t, resellerDialog(data, WorkspaceView{}))
	if !strings.Contains(ready, `action="/resellers"`) || !strings.Contains(ready, "Starter") || strings.Contains(ready, "Unavailable") {
		t.Fatal("only active plans should appear")
	}
}

func TestCustomerSupportHidesProviderActionsAndInternalNotes(t *testing.T) {
	data := detailFixture()
	data.Customers = []types.Customer{{ID: 88, Email: "client@example.test", Status: "active", Notes: "private notes"}}
	data.Resellers = []types.Reseller{{ID: 2, Status: "suspended"}}
	view := WorkspaceView{Route: "customer-detail", DetailID: 88}
	render := func() string {
		return renderDrawerComponent(t, routedCustomerDetail(data, auth.SessionUser{Role: auth.RoleAdmin}, DashboardActions{}, view))
	}
	full := render()
	if !strings.Contains(full, "private notes") || !strings.Contains(full, `action="/customers/login"`) || strings.Contains(full, `action="/customers/provider"`) {
		t.Fatal("incorrect provider actions")
	}
	view.SupportCustomerID = 88
	support := render()
	for _, forbidden := range []string{"private notes", "/customers/login", "/customers/provider", "/customers/status", "customer-edit-dialog", "Add subscription"} {
		if strings.Contains(support, forbidden) {
			t.Errorf("support view exposed %s", forbidden)
		}
	}
}

func TestPlanCloneKeepsSourceInTabLinks(t *testing.T) {
	if link := planTabURL(WorkspaceView{Route: "plan-new", CloneFrom: 42}, "resources"); link != "/service-plans/new?clone_from=42&tab=resources" {
		t.Fatal(link)
	}
}

func TestResellerPlanKeepsSaveAndDiscardAfterEditing(t *testing.T) {
	html := renderDrawerComponent(t, routedResellerPlanEditor(resellerPlanDefault(), types.RuntimeCapabilities{}, WorkspaceView{Route: "reseller-plan-new"}))
	if strings.Count(html, "data-np-plan-submit") != 2 || !strings.Contains(html, "data-np-dirty-reset") || !strings.Contains(html, "data-np-dirty-bar") {
		t.Fatal("editing a reseller plan must retain save and discard actions")
	}
}

func TestSubscriptionLockedPlanChangesExplainImpact(t *testing.T) {
	data := detailFixture()
	data.Subscriptions[0].SyncMode = "locked"
	overview := renderIntegratedSubscription(t, data, auth.RoleAdmin, "overview", 0)
	if !strings.Contains(overview, "?tab=resources&amp;drawer=subscription-plan-dialog-42") {
		t.Fatal("change plan should open the plan drawer directly")
	}
	resources := renderIntegratedSubscription(t, data, auth.RoleAdmin, "resources", 0)
	for _, expected := range []string{"/subscriptions/42/sync", "Apply the current plan and add-ons once?", "Replace the locked settings", "This removes the service plan and all add-ons"} {
		if strings.Count(resources, expected) != 1 {
			t.Errorf("expected one occurrence of %q", expected)
		}
	}
}

func TestAccountInventoriesHaveOneCreateActionWhenEmpty(t *testing.T) {
	admin := auth.SessionUser{Role: auth.RoleAdmin}
	view := WorkspaceView{Route: "customer-detail", DetailID: 88}
	data := dashboard.Data{Customers: []types.Customer{{ID: 88, Status: "active"}}}
	for name, html := range map[string]string{
		"customer":      renderDrawerComponent(t, routedCustomers(dashboard.Data{}, WorkspaceView{})),
		"reseller":      renderDrawerComponent(t, routedResellers(dashboard.Data{}, WorkspaceView{})),
		"subscription":  renderDrawerComponent(t, routedSubscriptions(admin, dashboard.Data{}, WorkspaceView{})),
		"hosting plan":  renderDrawerComponent(t, routedPlans(dashboard.Data{}, admin, WorkspaceView{})),
		"add-on":        renderDrawerComponent(t, routedPlans(dashboard.Data{}, admin, WorkspaceView{PlanType: "addon"})),
		"reseller plan": renderDrawerComponent(t, routedPlans(dashboard.Data{}, admin, WorkspaceView{PlanType: "reseller"})),
	} {
		page, _, _ := strings.Cut(html, "<dialog")
		if got := strings.Count(page, "np-btn-primary"); got != 1 {
			t.Errorf("empty %s list has %d primary actions, want 1", name, got)
		}
	}
	for _, role := range []auth.Role{auth.RoleAdmin, auth.RoleReseller, auth.RoleClient} {
		html := renderDrawerComponent(t, routedCustomerDetail(data, auth.SessionUser{Role: role}, DashboardActions{}, view))
		want := 1
		if role == auth.RoleClient {
			want = 0
		}
		if got := strings.Count(html, `data-np-dialog-open="subscription-onboarding-dialog"`); got != want {
			t.Errorf("customer detail for %s has %d subscription actions, want %d", role, got, want)
		}
	}
}

func TestSubscriptionWebsiteActionsRespectCurrentAllowance(t *testing.T) {
	data := detailFixture()
	for _, test := range []struct {
		state   string
		limit   int
		wantAdd bool
	}{
		{"active", 1, false}, {"active", 2, true}, {"active", -1, true}, {"suspended", 2, false}, {"cancelled", 2, false},
	} {
		data.Subscriptions[0].Status = test.state
		data.Subscriptions[0].MaxSites = test.limit
		html := renderIntegratedSubscription(t, data, auth.RoleAdmin, "overview", 0)
		if strings.Contains(html, ">Add website</span>") != test.wantAdd {
			t.Errorf("wrong website action for %s, limit %d", test.state, test.limit)
		}
	}
	data.Subscriptions[0].Status = "active"
	data.Subscriptions[0].DomainsUsed = 0
	data.Sites = nil
	html := renderIntegratedSubscription(t, data, auth.RoleAdmin, "overview", 0)
	if !strings.Contains(html, "Add the first website") || strings.Contains(html, ">Add website</span>") {
		t.Error("empty subscription should show only the first website action")
	}
}

func TestSubscriptionServiceGuidanceUsesProviderScope(t *testing.T) {
	data := detailFixture()
	for _, provider := range []bool{true, false} {
		view := WorkspaceView{Route: "subscription-detail", DetailID: 42, ProviderView: provider}
		cache := renderDrawerComponent(t, subscriptionCachePanel(data.Subscriptions[0], data, view, 0))
		mail := renderDrawerComponent(t, subscriptionMailPanel(data.Subscriptions[0], data, view))
		if strings.Contains(cache, "Ask your provider") == provider || strings.Contains(cache, `href="/service-plans/10?tab=services"`) != provider {
			t.Errorf("wrong Valkey guidance for provider=%v", provider)
		}
		if strings.Contains(mail, "View limits") == provider || strings.Contains(mail, "Review subscription settings") != provider {
			t.Errorf("wrong mail action for provider=%v", provider)
		}
	}
}

func TestAddonEditorUsesActualAttachmentsAndOwner(t *testing.T) {
	data := dashboard.Data{
		Resellers:     []types.Reseller{{ID: 9, DisplayName: "Example provider"}},
		AddonPlans:    []types.AddonPlan{{ID: 10, ResellerID: 9, Name: "Storage", IsActive: true}},
		Subscriptions: []types.SubscriptionSummary{{PlanID: 10, SyncStatus: "out_of_sync"}, {PlanID: 11, AddonIDs: []int64{10}}, {PlanID: 12, AddonIDs: []int64{10, 11}}},
	}
	html := renderDrawerComponent(t, routedAddonDetail(data, WorkspaceView{Route: "addon-detail", DetailID: 10}))
	for _, wanted := range []string{"Add-on details", "<span>Subscriptions</span><strong>2</strong>", "<span>Provider</span><strong>Example provider</strong>"} {
		if !strings.Contains(html, wanted) {
			t.Errorf("add-on missing %s", wanted)
		}
	}
	for _, forbidden := range []string{"<span>Synchronization</span>", "data-np-plan-readiness", "Lifecycle controlled", "data-np-plan-sync"} {
		if strings.Contains(html, forbidden) {
			t.Errorf("unrelated hosting plan metadata on add-on page: %s", forbidden)
		}
	}
}
