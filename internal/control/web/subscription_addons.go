package web

import (
	"slices"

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
