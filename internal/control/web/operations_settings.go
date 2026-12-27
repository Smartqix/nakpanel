package web

import (
	"strings"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/operations"
)

type operationSettings struct {
	SettingsURL         string `json:"settings_url,omitempty"`
	SettingsLabel       string `json:"settings_label,omitempty"`
	SettingsUnavailable string `json:"settings_unavailable,omitempty"`
}

type OperationIssueDetails struct {
	operations.Issue
	operationSettings
}

type OperationTaskDetails struct {
	operations.OperationDetail
	operationSettings
}

// DescribeOperation adds the page where a failed task can be put right.
func DescribeOperation(actor auth.SessionUser, detail operations.OperationDetail) OperationTaskDetails {
	d := OperationTaskDetails{OperationDetail: detail}
	if detail.Operation.Cause != nil {
		d.operationSettings = settingsFor(actor, detail.Operation.Resource, "operation_failed", detail.Operation.Kind)
	}
	return d
}

// DescribeOperationIssue consumes an already-authorized, current issue read.
// Destinations are fixed application routes; their GET handlers recheck access.
func DescribeOperationIssue(actor auth.SessionUser, issue operations.Issue) OperationIssueDetails {
	d := OperationIssueDetails{Issue: issue}
	if !issue.ResourceAvailable || !issue.Resource.Valid() {
		d.SettingsUnavailable = "This resource has been removed. Its settings are unavailable."
		return d
	}
	d.operationSettings = settingsFor(actor, issue.Resource, issue.Kind, strings.SplitN(issue.Condition, ":", 2)[0])
	return d
}

// settingsFor finds the page that owns a problem. kind is the issue kind, and
// subject the failed work when kind is "operation_failed".
func settingsFor(actor auth.SessionUser, resource operations.Resource, kind, subject string) operationSettings {
	var d operationSettings
	switch resource.Kind {
	case operations.ResourceSite:
		tool, label := "overview", "website"
		switch kind {
		case "backup":
			tool, label = "backups", "backup"
		case "tls":
			tool, label = "ssl", "SSL/TLS"
		case "hosting":
			tool, label = "hosting", "hosting"
		case "mail":
			tool, label = "mail", "mail"
		case "dns":
			tool, label = "dns", "DNS"
		case "operation_failed":
			switch subject {
			case "run_scheduled_task":
				tool, label = "scheduled-tasks", "scheduled task"
			case "create_database":
				tool, label = "databases", "database"
			case "create_backup", "restore_backup":
				tool, label = "backups", "backup"
			case "issue_cert", "install_custom_cert":
				tool, label = "ssl", "SSL/TLS"
			case "configure_dns_zone":
				tool, label = "dns", "DNS"
			case "configure_mail", "configure_webmail":
				tool, label = "mail", "mail"
			case "create_site", "set_hosting_state", "reconcile_system":
				tool, label = "hosting", "hosting"
			case "deploy_php_release", "rollback_php_release":
				tool, label = "applications", "application"
			case "wordpress_operation":
				tool, label = "wordpress", "WordPress"
			case "run_staging_operation":
				tool, label = "staging", "staging"
			case "mail_import":
				tool, label = "mail-imports", "mail import"
			}
		}
		if tool == "mail-imports" {
			d.SettingsURL = "/sites/" + formatJobID(resource.ID) + "?tab=mail-imports"
		} else {
			d.SettingsURL = domainToolURL(resource.ID, tool, WorkspaceView{})
		}
		d.SettingsLabel = "Open " + label + " settings"
	case operations.ResourceSubscription:
		tab := "overview"
		switch kind {
		case "backup":
			tab = "backups"
		case "mail":
			tab = "mail"
		}
		if subject == "run_scheduled_task" {
			tab = "tasks"
		}
		d.SettingsURL = "/subscriptions/" + formatJobID(resource.ID) + "?tab=" + tab
		d.SettingsLabel = "Open subscription settings"
	case operations.ResourceCustomer:
		if actor.Role != auth.RoleClient {
			d.SettingsURL = "/customers/" + formatJobID(resource.ID)
			d.SettingsLabel = "Open customer settings"
		}
	case operations.ResourceUser:
		d.SettingsURL = "/activity?tab=preferences"
		d.SettingsLabel = "Open notification preferences"
	case operations.ResourceServer:
		if actor.Role == auth.RoleAdmin {
			tool := ""
			switch kind {
			case "mail":
				tool = "/mail-server"
			case "dns":
				tool = "/dns"
			case "backup":
				tool = "/backups"
			}
			switch subject {
			case "configure_mail":
				tool = "/mail-server"
			case "server_backup":
				tool = "/backups"
			case "system_control_service":
				tool = "/services"
			case "system_apply_updates":
				tool = "/updates"
			}
			d.SettingsURL = "/tools-settings" + tool
			d.SettingsLabel = "Open server settings"
		}
	}
	if d.SettingsURL == "" {
		d.SettingsUnavailable = "Ask your provider to change these settings. They are unavailable in your current role."
	}
	return d
}
