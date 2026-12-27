package web

import (
	"strings"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/dashboard"
)

// restoreOffer is everything the restore dialog needs to say what will be
// replaced. Every page that restores a backup uses the same dialog.
type restoreOffer struct {
	DialogID     string
	Label        string
	Domain       string
	BackupID     int64
	TargetSiteID int64
	CreatedAt    time.Time
	SizeBytes    int64
	Databases    []string
	// Missing means the website was removed and has to be created again first.
	Missing bool
}

func restoreOfferForBackup(backup dashboard.Backup, sites []dashboard.Site) restoreOffer {
	offer := restoreOffer{
		DialogID: "restore-backup-" + formatJobID(backup.ID), Label: "Restore",
		Domain: backup.TargetName, BackupID: backup.ID, TargetSiteID: backup.SiteID,
		CreatedAt: backup.CreatedAt, SizeBytes: backup.SizeBytes, Databases: backup.Databases,
	}
	if backup.SiteID == 0 {
		target, found := retainedBackupTarget(backup, sites)
		offer.TargetSiteID, offer.Missing = target.ID, !found
	}
	return offer
}

func restoreOfferForRun(run dashboard.RestoreRun) restoreOffer {
	return restoreOffer{
		DialogID: "restore-again-" + formatJobID(run.ID), Label: "Restore again",
		Domain: run.TargetName, BackupID: run.BackupID, TargetSiteID: run.SiteID,
		CreatedAt: run.BackupCreatedAt.Time, Databases: run.Databases,
	}
}

func restoreSource(offer restoreOffer) string {
	source := "Backup from " + formatTime(offer.CreatedAt)
	if offer.SizeBytes > 0 {
		source += " · " + formatBytes(offer.SizeBytes)
	}
	return source
}

func restoreDatabases(names []string) string {
	return pluralCount(len(names), "database") + ": " + strings.Join(names, ", ")
}

// restoreReturn sends people back to the page they started from.
func restoreReturn(view WorkspaceView) (name, value string) {
	switch view.Route {
	case "subscription-detail":
		return "return_to", "subscription-backups"
	case "site-detail":
		return "site_id", formatJobID(view.DetailID)
	}
	return "", ""
}

func restoreStep(run dashboard.RestoreRun) string {
	switch {
	case run.SafetyBackupID > 0 && run.SafetyStatus != "active":
		return "Step 1 of 2: backing up the current site. Nothing has been replaced yet."
	case run.SafetyBackupID > 0:
		return "Step 2 of 2: replacing the files and databases."
	}
	return "Replacing the files and databases."
}

func restoresPending(runs []dashboard.RestoreRun) bool {
	for _, run := range runs {
		if run.Status == "pending" {
			return true
		}
	}
	return false
}

func restoresForSite(runs []dashboard.RestoreRun, siteID int64) []dashboard.RestoreRun {
	var result []dashboard.RestoreRun
	for _, run := range runs {
		if run.SiteID == siteID {
			result = append(result, run)
		}
	}
	return result
}

func restoresForSubscription(runs []dashboard.RestoreRun, subscriptionID int64) []dashboard.RestoreRun {
	var result []dashboard.RestoreRun
	for _, run := range runs {
		if run.SubscriptionID == subscriptionID {
			result = append(result, run)
		}
	}
	return result
}
