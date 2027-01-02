package web

import (
	"slices"
	"strings"

	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/types"
)

type listOption struct{ Value, Label string }

// csvColumns names the row attributes an export writes, in order.
func csvColumns(pairs ...string) string { return strings.Join(pairs, "|") }

// usageTone marks a count that is near or at its limit.
func usageTone(used, limit int) string {
	switch {
	case limit < 0 || used == 0 && limit == 0:
		return ""
	case used > limit:
		return "is-over"
	case used == limit:
		return "is-full"
	case used*100 >= limit*80:
		return "is-near"
	}
	return ""
}

func usageNote(used, limit int) string {
	switch usageTone(used, limit) {
	case "is-over":
		return "over the limit"
	case "is-full":
		return "limit reached"
	case "is-near":
		return "near the limit"
	}
	return ""
}

func usageText(used, limit int, noun string) string {
	if limit < 0 {
		return formatPlanLimit(used) + " " + noun
	}
	return formatPlanLimit(used) + " of " + formatPlanLimit(limit) + " " + noun
}

var statusWords = map[string]string{
	"active": "Active", "suspended": "Suspended", "cancelled": "Cancelled", "deleting": "Deleting",
	"pending": "Setting up", "failed": "Setup failed", "deleted": "Deleted",
}

func statusWord(status string) string {
	if word := statusWords[status]; word != "" {
		return word
	}
	return status
}

// presentOptions lists only the values that occur, so no filter matches nothing.
func presentOptions(values []string, label func(string) string) []listOption {
	var options []listOption
	for _, value := range values {
		if value == "" || slices.ContainsFunc(options, func(option listOption) bool { return option.Value == value }) {
			continue
		}
		options = append(options, listOption{value, label(value)})
	}
	slices.SortFunc(options, func(a, b listOption) int {
		return strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label))
	})
	return options
}

func sameLabel(value string) string { return value }

func subscriptionState(subscription types.SubscriptionSummary) string {
	if subscription.Deleting {
		return "deleting"
	}
	return subscription.Status
}

func customerStatusOptions(items []types.Customer) []listOption {
	values := make([]string, len(items))
	for i, item := range items {
		values[i] = item.Status
	}
	return presentOptions(values, statusWord)
}

func customerProviderOptions(items []types.Customer, resellers []types.Reseller) []listOption {
	values := make([]string, len(items))
	for i, item := range items {
		values[i] = providerName(item, resellers)
	}
	return presentOptions(values, sameLabel)
}

func subscriptionStatusOptions(items []types.SubscriptionSummary) []listOption {
	values := make([]string, len(items))
	for i, item := range items {
		values[i] = subscriptionState(item)
	}
	return presentOptions(values, statusWord)
}

func subscriptionPlanOptions(items []types.SubscriptionSummary) []listOption {
	values := make([]string, len(items))
	for i, item := range items {
		values[i] = item.PlanName
	}
	return presentOptions(values, sameLabel)
}

func resellerStatusOptions(items []types.Reseller) []listOption {
	values := make([]string, len(items))
	for i, item := range items {
		values[i] = item.Status
	}
	return presentOptions(values, statusWord)
}

func siteStatusOptions(items []dashboard.Site) []listOption {
	values := make([]string, len(items))
	for i, item := range items {
		values[i] = item.Status
	}
	return presentOptions(values, statusWord)
}

func subscriptionNameOptions(items []types.SubscriptionSummary) []listOption {
	options := make([]listOption, len(items))
	for i, item := range items {
		options[i] = listOption{formatJobID(item.ID), item.SubscriptionName}
	}
	return options
}

// siteHasTool reports whether a website offers a tool. A domain that only
// redirects or only receives mail has fewer of them.
func siteHasTool(site dashboard.Site, tool string) bool {
	return site.Delivery.Mode == "" || slices.Contains(site.Delivery.DomainTools(true), tool)
}

func siteRelation(sites []dashboard.Site, site dashboard.Site) string {
	if parent := parentDomain(sites, site); parent != "" {
		return "Subdomain of " + parent
	}
	return ""
}

func siteStateWord(site dashboard.Site) string {
	if siteHealthOf(site).NeedsAttention() {
		return "Needs attention"
	}
	return statusWord(site.Status)
}

func customerSecondLine(customer types.Customer) string {
	var parts []string
	if showDistinctEmail(displayCustomer(customer), customer.Email) {
		parts = append(parts, customer.Email)
	}
	if customer.Company != "" && customer.Company != displayCustomer(customer) {
		parts = append(parts, customer.Company)
	}
	return strings.Join(parts, " · ")
}

// siteSecondLine says where a website belongs, and its size when it is known.
func siteSecondLine(all []dashboard.Site, site dashboard.Site, subscriptions []types.SubscriptionSummary, data dashboard.Data, view WorkspaceView) string {
	var parts []string
	if relation := siteRelation(all, site); relation != "" {
		parts = append(parts, relation)
	}
	if view.Route != "subscription-detail" {
		parts = append(parts, siteSubscriptionName(subscriptions, site))
	}
	if disk := siteDiskLabel(data, site.ID); disk != "" {
		parts = append(parts, disk+" on disk")
	}
	return strings.Join(parts, " · ")
}

func databaseEngineOptions(databases []dashboard.Database) []listOption {
	values := make([]string, 0, len(databases))
	for _, database := range databases {
		values = append(values, databaseEngineLabel(database.Engine))
	}
	return presentOptions(values, sameLabel)
}
