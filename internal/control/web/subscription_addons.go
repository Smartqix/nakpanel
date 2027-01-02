package web

import (
	"slices"
	"strings"

	"github.com/nakroteck/nakpanel/internal/types"
)

// addonChoice is one row of the add-on form. Attached add-ons are always
// listed, so submitting the form can only remove what someone unticked.
type addonChoice struct {
	Plan     types.AddonPlan
	Attached bool
	// Retired add-ons keep working where they are already attached but cannot
	// be attached again once removed.
	Retired bool
	// Hidden add-ons belong to another provider. They are submitted unchanged.
	Hidden bool
}

func addonChoices(items []types.AddonPlan, subscription types.SubscriptionSummary) []addonChoice {
	choices := make([]addonChoice, 0, len(items))
	listed := make(map[int64]bool, len(items))
	for _, item := range items {
		attached := slices.Contains(subscription.AddonIDs, item.ID)
		if !attached && (item.ResellerID != subscription.ResellerID || !item.IsActive) {
			continue
		}
		listed[item.ID] = true
		choices = append(choices, addonChoice{Plan: item, Attached: attached, Retired: !item.IsActive})
	}
	for _, id := range subscription.AddonIDs {
		if !listed[id] {
			choices = append(choices, addonChoice{Plan: types.AddonPlan{ID: id}, Attached: true, Hidden: true})
		}
	}
	return choices
}

func hasVisibleAddons(choices []addonChoice) bool {
	return slices.ContainsFunc(choices, func(choice addonChoice) bool { return !choice.Hidden })
}

// Show only the limits that ComposeEntitlements adds to the base plan.
// Permissions and limits that take the higher value are shown in the editor.
func addonResourceSummary(e types.SubscriptionEntitlements) string {
	var parts []string
	add := func(limit int, description string) {
		if limit > 0 {
			parts = append(parts, "+"+description)
		} else if limit < 0 {
			parts = append(parts, description)
		}
	}
	add(e.DiskMB, formatPlanLimitMB(e.DiskMB)+" disk")
	add(e.MaxSites, countNoun(e.MaxSites, "domain", "domains"))
	add(e.MaxSubdomains, countNoun(e.MaxSubdomains, "subdomain", "subdomains"))
	add(e.MaxDomainAliases, countNoun(e.MaxDomainAliases, "domain alias", "domain aliases"))
	add(e.MaxDatabases, countNoun(e.MaxDatabases, "database", "databases"))
	add(e.MaxMailboxes, countNoun(e.MaxMailboxes, "mailbox", "mailboxes"))
	add(e.MaxFTPAccounts, countNoun(e.MaxFTPAccounts, "FTP account", "FTP accounts"))
	add(e.BandwidthMB, formatPlanLimitMB(e.BandwidthMB)+" traffic")
	add(e.MaxBackups, countNoun(e.MaxBackups, "backup slot", "backup slots"))
	add(e.BackupStorageMB, formatPlanLimitMB(e.BackupStorageMB)+" backup storage")
	if len(parts) == 0 {
		return "See add-on details"
	}
	return strings.Join(parts, " · ")
}
