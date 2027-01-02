package web

import "github.com/nakroteck/nakpanel/internal/types"

// Match quota.CheckBackupForSubscription. Overuse only relaxes the count,
// while the storage ceiling still applies to every subscription.
func websiteBackupLimitReached(subscription types.SubscriptionSummary) bool {
	allowOveruse := subscription.OverusePolicy == types.PlanOveruseNormal || subscription.OverusePolicy == types.PlanOveruseNotify
	countFull := !allowOveruse && subscription.MaxBackups >= 0 && subscription.BackupsUsed >= subscription.MaxBackups
	storageFull := subscription.BackupStorageMB >= 0 && subscription.BackupBytesUsed >= int64(subscription.BackupStorageMB)*1024*1024
	return countFull || storageFull
}
