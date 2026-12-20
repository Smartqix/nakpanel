package web

import (
	"strconv"

	"github.com/nakroteck/nakpanel/internal/control/dashboard"
)

func databaseWorkspaceView(view WorkspaceView, data dashboard.Data, siteID int64) WorkspaceView {
	policy, ok := policyForSite(data.SubscriptionServices.SitePolicies, siteID)
	view.PostgreSQLGranted = ok && policy.Permissions.Databases && policy.Permissions.PostgreSQL
	view.PostgreSQLReady = data.Capabilities.PostgreSQLAvailable
	return view
}

func databaseScopedURL(path string, view WorkspaceView) string {
	if view.SupportCustomerID > 0 {
		return path + "?support_customer_id=" + strconv.FormatInt(view.SupportCustomerID, 10)
	}
	return path
}
