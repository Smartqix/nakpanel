package web

import "github.com/nakroteck/nakpanel/internal/types"

// Suspending a customer switches off every website, mailbox, FTP account and
// scheduled task they own, and blocks their sign-in. Nothing is deleted.
// The wording lives here so each dialog says the same thing.

const suspendCustomersTemplate = "Suspend {count} selected? {sites} go offline, along with their email, FTP and scheduled tasks. These customers cannot sign in. Nothing is deleted, and activating them brings everything back."

func suspendCustomerWarning(name string, sites int) string {
	return "Suspend " + name + "? Their " + websiteCount(sites) + " and all of their email, FTP and scheduled tasks go offline, and they cannot sign in. Nothing is deleted, and activating them brings everything back."
}

func resellerStatusWarning(reseller types.Reseller, customers int) string {
	if reseller.Status == "suspended" {
		return "Activate " + reseller.DisplayName + "? They can sign in again, and the websites of their active customers come back online."
	}
	return "Suspend " + reseller.DisplayName + "? They cannot sign in, and every website, mailbox, FTP account and scheduled task of their " + pluralCount(customers, "customer") + " goes offline. Nothing is deleted."
}

func websiteCount(count int) string { return pluralCount(count, "website") }
