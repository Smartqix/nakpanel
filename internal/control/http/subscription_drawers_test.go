package panelhttp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/auth"
)

type subscriptionPlanRecorder struct {
	fakeDomainManager
	owner  auth.SessionUser
	ids    []int64
	planID int64
}

func (d *subscriptionPlanRecorder) ChangeSubscriptionPlans(_ context.Context, owner auth.SessionUser, ids []int64, planID int64) error {
	d.owner, d.ids, d.planID = owner, ids, planID
	return nil
}

func TestSubscriptionDrawersOnlyChangeRequestedProperty(t *testing.T) {
	for _, account := range []struct {
		role     auth.Role
		password string
	}{
		{auth.RoleAdmin, "NakpanelAdmin!2026"}, {auth.RoleReseller, "NakpanelReseller!2026"}, {auth.RoleClient, "NakpanelClient!2026"},
	} {
		for _, action := range []string{"status", "plan"} {
			t.Run(string(account.role)+"/"+action, func(t *testing.T) {
				quota, domains := &fakeQuotaManager{}, &subscriptionPlanRecorder{}
				handler, _ := newTestHandlerWithOptions(t, account.role, ServerOptions{QuotaManager: quota, DomainManager: domains})
				cookie := login(t, handler, string(account.role)+"@nakpanel.test", account.password)
				// Stale drawer values must never replace custom limits, ownership or status.
				req := httptest.NewRequest(http.MethodPost, "https://panel.test/subscriptions/42/"+action, strings.NewReader("status=suspended&plan_id=17&subscription_id=22&customer_id=2&sync_mode=custom&subscription_name=old"))
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				addAuthenticatedCookie(req, cookie)
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, req)
				if quota.subCalled {
					t.Fatal("overwrote whole subscription and its entitlements")
				}
				if account.role == auth.RoleClient {
					if rec.Code != http.StatusForbidden || quota.customerStatusCalled || len(domains.ids) > 0 {
						t.Fatalf("client changed subscription: %d", rec.Code)
					}
					return
				}
				if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/subscriptions/42?tab=resources&notice=subscription-"+action+"-saved" {
					t.Fatalf("unexpected response: %d %s", rec.Code, rec.Header().Get("Location"))
				}
				if action == "status" {
					if !quota.customerStatusCalled || quota.owner.Role != account.role || quota.customerID != 42 || quota.customerStatus != "suspended" || len(domains.ids) > 0 {
						t.Fatal("status changed with wrong scope")
					}
				} else if quota.customerStatusCalled || domains.owner.Role != account.role || len(domains.ids) != 1 || domains.ids[0] != 42 || domains.planID != 17 {
					t.Fatal("plan changed with wrong scope")
				}
			})
		}
	}
}
