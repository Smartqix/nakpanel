package web

import (
	"net/url"
	"sort"
	"strconv"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/types"
)

type BackupRemovalView struct {
	Preview  types.BackupRemovalPreview
	Approval string
}

func backupCountLabel(count int) string {
	if count == 1 {
		return "1 backup"
	}
	return formatPlanLimit(count) + " backups"
}

func backupRemovable(status string) bool {
	return status == "active" || status == "failed" || status == "delete_failed"
}
func backupRecoveryLabel(backup dashboard.Backup) string {
	if backup.Status == "active" {
		if !canRestoreBackup(backup) {
			return "Unavailable"
		}
		if backup.SiteID == 0 {
			return "Retained"
		}
	}
	return backupStatusLabel(backup.Status)
}

func backupStatusLabel(status string) string {
	switch status {
	case "active":
		return "Ready"
	case "pending":
		return "Pending"
	case "failed":
		return "Failed"
	case "deleting":
		return "Removing"
	case "delete_failed":
		return "Removal failed"
	default:
		return status
	}
}
func backupDomains(backups []dashboard.Backup) []string {
	seen := map[string]bool{}
	var domains []string
	for _, b := range backups {
		if !seen[b.TargetName] {
			domains = append(domains, b.TargetName)
			seen[b.TargetName] = true
		}
	}
	sort.Strings(domains)
	return domains
}

type BackupFilesView struct {
	ID                            int64
	Domain, Query, Version, Error string
	CreatedAt                     time.Time
	Page, Total                   int
	More, FromSubscription        bool
	Files                         []BackupFileItem
	DownloadLimit, RestoreLimit   int64
}

type BackupFileItem struct {
	Path string
	Size int64
}

func backupFilesPath(view WorkspaceView, id int64) string {
	return workspacePath(view, "/backups/"+formatJobID(id)+"/files")
}
func backupBrowsePath(view WorkspaceView, id int64, fromSubscription bool) string {
	path := backupFilesPath(view, id)
	if fromSubscription {
		path += "?from=subscription"
	}
	return path
}
func (b BackupFilesView) pageURL(view WorkspaceView, page int) string {
	params := url.Values{"q": {b.Query}, "page": {strconv.Itoa(page)}}
	if b.FromSubscription {
		params.Set("from", "subscription")
	}
	return backupFilesPath(view, b.ID) + "?" + params.Encode()
}
func (b BackupFilesView) downloadURL(view WorkspaceView, name string) string {
	return backupFilesPath(view, b.ID) + "?download=" + url.QueryEscape(name)
}

// Only index recovery point details. Confirmation dialogs also live in the row.
func backupSearchText(item dashboard.Backup) string {
	kind := "Protected from rotation"
	if item.SiteID == 0 {
		kind = "Retained backup"
	} else if item.Scheduled {
		kind = "Scheduled"
	}
	return formatTime(item.CreatedAt) + " " + formatBytes(item.SizeBytes) + " " + backupStatusLabel(item.Status) + " " + kind
}

func backupTargets(sites []dashboard.Site, subscriptionID int64) []dashboard.Site {
	var active []dashboard.Site
	for _, site := range sites {
		if site.SubscriptionID == subscriptionID && backupTargetAvailable(site) {
			active = append(active, site)
		}
	}
	return active
}

type backupTargetGroup struct {
	Subscription types.SubscriptionSummary
	Domains      []string
}

func backupTargetGroups(sites []dashboard.Site, subscriptions []types.SubscriptionSummary) []backupTargetGroup {
	byID := make(map[int64][]string)
	for _, site := range sites {
		if backupTargetAvailable(site) {
			byID[site.SubscriptionID] = append(byID[site.SubscriptionID], site.Domain)
		}
	}
	var groups []backupTargetGroup
	for _, sub := range subscriptions {
		if sub.Status == "active" && sub.AllowBackups && !websiteBackupLimitReached(sub) && len(byID[sub.ID]) > 0 {
			groups = append(groups, backupTargetGroup{sub, byID[sub.ID]})
		}
	}
	return groups
}

func backupTargetAvailable(site dashboard.Site) bool {
	return site.Status == "active" && site.DesiredStatus != "suspended" && !removalBusy(site)
}
