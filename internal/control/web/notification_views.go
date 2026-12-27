package web

import (
	"fmt"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/display"
	"github.com/nakroteck/nakpanel/internal/control/operations"
)

func notificationTimeLabel(created, now time.Time) string {
	if created.After(now) {
		created = now // The two clocks can differ a little.
	}
	return displayFallback(display.Ago(created, now), "Unknown time")
}

func notificationContext(n operations.Notification) string {
	if n.Target != "" {
		return n.Target
	}
	return "Workspace"
}

func notificationIcon(n operations.Notification) string {
	if n.Kind == "login_new_device" || n.Kind == "login_failed_burst" {
		return "shield"
	}
	if n.Severity == "critical" || n.Severity == "warning" {
		return "triangle-alert"
	}
	return "bell"
}

func notificationRowClass(n operations.Notification) string {
	if n.ReadAt == nil {
		return "np-notification-row np-notification-unread"
	}
	return "np-notification-row"
}

func notificationNow(p operations.Page) time.Time {
	if !p.CheckedAt.IsZero() {
		return p.CheckedAt
	}
	return time.Now().UTC()
}

func notificationScopeLabel(v WorkspaceView) string {
	if v.SelectedSubscription > 0 {
		return "Selected subscription"
	}
	if v.SupportCustomerID > 0 {
		return "Selected customer"
	}
	return "All resources in your workspace"
}

func notificationCountLabel(count int) string {
	if count > 0 {
		return fmt.Sprintf("%d unread", count)
	}
	return "All read"
}
