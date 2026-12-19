package web

import (
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"time"
)

type UsagePoint struct {
	Recorded      time.Time
	Disk, Traffic int64
}

func usagePeak(history []UsagePoint) int64 {
	peak := int64(1)
	for _, p := range history {
		peak = max(peak, p.Disk, p.Traffic)
	}
	return peak
}
func lastWebsiteBackup(backups []dashboard.Backup, item dashboard.Site) string {
	var last time.Time
	for _, b := range backups {
		if b.SiteID == item.ID && b.SubscriptionID == item.SubscriptionID && b.Status == "active" && b.CreatedAt.After(last) {
			last = b.CreatedAt
		}
	}
	if last.IsZero() {
		return "None recorded"
	}
	return formatTime(last)
}
