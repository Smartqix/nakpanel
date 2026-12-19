package web

import (
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/types"
	"sort"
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

func backupRestores(restores []dashboard.RestoreRun, backups []dashboard.Backup) []dashboard.RestoreRun {
	ids := map[int64]bool{}
	for _, b := range backups {
		ids[b.ID] = true
	}
	var result []dashboard.RestoreRun
	for _, run := range restores {
		if ids[run.BackupID] {
			result = append(result, run)
		}
	}
	return result
}
