package web

import (
	"fmt"
	"net"
	"strings"

	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/site"
	"github.com/nakroteck/nakpanel/internal/types"
)

func mailWorkspaceSubscriptions(items []types.SubscriptionSummary, selected int64) []types.SubscriptionSummary {
	if selected <= 0 {
		return items
	}
	for _, item := range items {
		if item.ID == selected {
			return []types.SubscriptionSummary{item}
		}
	}
	return []types.SubscriptionSummary{}
}

func subscriptionMailEnabled(subscription types.SubscriptionSummary, data dashboard.SubscriptionServicesData) bool {
	if account, ok := accountForSubscription(data.Accounts, subscription.ID); ok {
		return account.EffectivePolicy.Permissions.Mail && account.EffectivePolicy.Mail.Enabled && account.EffectivePolicy.Resources.MaxMailboxes != 0
	}
	return subscription.MaxMailboxes != 0
}

func subscriptionWebmailEnabled(subscription types.SubscriptionSummary, data dashboard.SubscriptionServicesData) bool {
	if account, ok := accountForSubscription(data.Accounts, subscription.ID); ok {
		return account.EffectivePolicy.Permissions.Mail && account.EffectivePolicy.Mail.Enabled && account.EffectivePolicy.Mail.Webmail
	}
	return subscription.MaxMailboxes != 0 && subscription.ServicePresets.Mail.WebmailEnabled
}

func mailDomainsForWorkspace(items []dashboard.MailDomain, subscriptionID, selectedDomain int64) []dashboard.MailDomain {
	var out []dashboard.MailDomain
	for _, item := range items {
		if item.SubscriptionID == subscriptionID && (selectedDomain == 0 || item.ID == selectedDomain) {
			out = append(out, item)
		}
	}
	return out
}

func mailboxesForWorkspace(items []dashboard.Mailbox, domains []dashboard.MailDomain) []dashboard.Mailbox {
	visible := make(map[int64]bool, len(domains))
	for _, domain := range domains {
		visible[domain.ID] = true
	}
	var out []dashboard.Mailbox
	for _, item := range items {
		if visible[item.MailDomainID] {
			out = append(out, item)
		}
	}
	return out
}

func mailAliasesForWorkspace(items []dashboard.MailAlias, domains []dashboard.MailDomain) []dashboard.MailAlias {
	visible := make(map[int64]bool, len(domains))
	for _, domain := range domains {
		visible[domain.ID] = true
	}
	var out []dashboard.MailAlias
	for _, item := range items {
		if visible[item.MailDomainID] {
			out = append(out, item)
		}
	}
	return out
}

func mailWorkspaceSummary(data dashboard.Data, subscriptions []types.SubscriptionSummary, selectedDomain int64) types.MailWorkspaceSummary {
	var summary types.MailWorkspaceSummary
	for _, subscription := range subscriptions {
		domains := mailDomainsForWorkspace(data.SubscriptionServices.MailDomains, subscription.ID, selectedDomain)
		summary.Domains += len(domains)
		for _, domain := range domains {
			if domain.Enabled && domain.Status == "in_sync" {
				summary.ActiveDomains++
			}
			if domain.Status == "failed" || domain.LastError != "" {
				summary.FailedResources++
			}
		}
		summary.Mailboxes += len(mailboxesForWorkspace(data.SubscriptionServices.Mailboxes, domains))
		summary.Aliases += len(mailAliasesForWorkspace(data.SubscriptionServices.MailAliases, domains))
	}
	return summary
}

func siteForMailDomain(sites []dashboard.Site, domain dashboard.MailDomain) (dashboard.Site, bool) {
	for _, item := range sites {
		if item.SubscriptionID == domain.SubscriptionID && ((domain.SiteID > 0 && item.ID == domain.SiteID) || (domain.SiteID == 0 && strings.EqualFold(item.Domain, domain.Domain))) {
			return item, true
		}
	}
	return dashboard.Site{}, false
}

func mailDomainForSite(domains []dashboard.MailDomain, site dashboard.Site) (dashboard.MailDomain, bool) {
	for _, domain := range domains {
		if domain.SubscriptionID == site.SubscriptionID && (domain.SiteID == site.ID || (domain.SiteID == 0 && strings.EqualFold(domain.Domain, site.Domain))) {
			return domain, true
		}
	}
	return dashboard.MailDomain{}, false
}

func webmailForSite(items []dashboard.WebmailHost, siteID int64) (dashboard.WebmailHost, bool) {
	for _, item := range items {
		if item.SiteID == siteID {
			return item, true
		}
	}
	return dashboard.WebmailHost{}, false
}

func mailWebmailURL(hostedSite dashboard.Site, subscription types.SubscriptionSummary, domain dashboard.MailDomain, data dashboard.Data) string {
	if hostedSite.Status != "active" || subscription.Status != "active" || !domain.Enabled || !domain.EffectiveEnabled || domain.Status != "in_sync" || !subscriptionMailEnabled(subscription, data.SubscriptionServices) || !subscriptionWebmailEnabled(subscription, data.SubscriptionServices) {
		return ""
	}
	for _, customer := range data.Customers {
		if customer.ID == subscription.CustomerID && customer.Status != "active" {
			return ""
		}
	}
	for _, provider := range data.Resellers {
		if provider.ID == subscription.ResellerID && provider.Status != "active" {
			return ""
		}
	}
	host, found := webmailForSite(data.SubscriptionServices.WebmailHosts, hostedSite.ID)
	if !found || host.SubscriptionID != subscription.ID || host.Status != "active" || host.LastError != "" || site.ValidateDomain(host.Hostname) != nil || net.ParseIP(host.Hostname) != nil {
		return ""
	}
	if hostedSite.SubscriptionID != subscription.ID || domain.SubscriptionID != subscription.ID || (domain.SiteID != hostedSite.ID && !(domain.SiteID == 0 && domain.Domain == hostedSite.Domain)) || (domain.Domain != "" && domain.Domain != hostedSite.Domain) || !strings.HasSuffix(host.Hostname, "."+hostedSite.Domain) || site.ValidateDomain(data.VerifiedWebmail) != nil || net.ParseIP(data.VerifiedWebmail) != nil {
		return ""
	}
	return "https://" + data.VerifiedWebmail + "/"
}

func mailWorkspaceURL(view WorkspaceView, siteID int64, section string) string {
	return workspacePath(view, fmt.Sprintf("/sites/%d?tab=mail&mail_view=%s", siteID, section))
}

func mailTabClass(active bool) string {
	if active {
		return "is-active"
	}
	return ""
}
func mailCurrent(active bool) string {
	if active {
		return "page"
	}
	return "false"
}
func mailDomainState(domain dashboard.MailDomain) string {
	if !domain.Enabled {
		return "disabled"
	}
	if domain.Status == "in_sync" {
		if !domain.EffectiveEnabled {
			return "unavailable"
		}
		if domain.LastError != "" {
			return "action required"
		}
		return "active"
	}
	return domain.Status
}

type mailDNSFeedback struct{ Label, Message string }

func mailDNSStatus(site dashboard.Site, domain dashboard.MailDomain, data dashboard.Data, view WorkspaceView) mailDNSFeedback {
	result := mailDNSReadiness(site, domain, data)
	if result.Label == "DNS applied locally" && view.DNSReplication != "" {
		if !view.DNSInSync {
			return mailDNSFeedback{"Check DNS replication", view.DNSReplication}
		}
		return mailDNSFeedback{"DNS applied locally", "Both nameservers report the expected serial. Check public DNS before switching mail delivery."}
	}
	return result
}

func mailDNSReadiness(site dashboard.Site, domain dashboard.MailDomain, data dashboard.Data) mailDNSFeedback {
	if !domain.Enabled {
		return mailDNSFeedback{"Mail disabled", "Enable mail service before configuring delivery."}
	}
	if domain.Status == "failed" {
		return mailDNSFeedback{"Mail setup failed", "Review the mail configuration error and retry after correcting it."}
	}
	if domain.Status != "in_sync" {
		return mailDNSFeedback{"Mail setup pending", "Mail configuration has not been acknowledged yet."}
	}
	if !domain.EffectiveEnabled {
		return mailDNSFeedback{"Mail unavailable", "Mail is unavailable under the account or subscription's current service state."}
	}
	zoneSiteID := site.ID
	if site.DNSZoneMode == "parent" && site.ParentSiteID > 0 {
		zoneSiteID = site.ParentSiteID
	}
	zone, found := dnsZoneForSite(data.Phase6.DNSZones, zoneSiteID)
	if !found || zone.Mode != "primary" {
		dkim := ""
		if domain.DKIM {
			dkim = " Publish the generated DKIM key at nak1._domainkey." + domain.Domain + "."
		}
		policy := domain.DMARCPolicy
		if policy == "" {
			policy = "none"
		}
		return mailDNSFeedback{"External DNS action required", "To move mail here, point MX to 10 mail." + domain.Domain + " and point that host to the mail server’s public IP. Review SPF (v=spf1 mx ~all) and DMARC at _dmarc." + domain.Domain + " (v=DMARC1; p=" + policy + ")." + dkim + " Keep existing routing until you are ready to switch."}
	}
	if zone.Status == "failed" || zone.LastError != "" {
		return mailDNSFeedback{"DNS update failed", zone.LastError}
	}
	if domain.LastError != "" {
		return mailDNSFeedback{"DNS action required", "Review the domain’s DNS records. Existing custom records and delegation are preserved."}
	}
	if zone.Status != "active" || zone.AppliedRevision < zone.DesiredRevision || zone.AppliedRevision == 0 {
		return mailDNSFeedback{"DNS pending", "Mail records are waiting for the authoritative DNS zone to apply."}
	}
	if site.DNSZoneMode == "separate" && site.ParentSiteID > 0 {
		parent, ok := dnsZoneForSite(data.Phase6.DNSZones, site.ParentSiteID)
		if !ok || parent.Mode != "primary" {
			return mailDNSFeedback{"External DNS action required", "Confirm the separate child zone's NS delegation with the authoritative parent DNS provider."}
		}
		if parent.Status == "failed" || parent.LastError != "" {
			return mailDNSFeedback{"DNS update failed", parent.LastError}
		}
		if parent.Status != "active" || parent.AppliedRevision < parent.DesiredRevision || parent.AppliedRevision == 0 {
			return mailDNSFeedback{"DNS pending", "The parent zone's NS delegation is waiting to apply."}
		}
	}
	return mailDNSFeedback{"DNS applied locally", "The configured records are applied on this server. Public delegation and external delivery require separate verification."}
}
func mailDMARCLabel(policy string) string {
	switch policy {
	case "quarantine":
		return "Quarantine"
	case "reject":
		return "Reject"
	default:
		return "Monitoring only"
	}
}

type mailWebmailState struct{ Label, Message string }

func mailWebmailReadiness(hostedSite dashboard.Site, subscription types.SubscriptionSummary, domain dashboard.MailDomain, data dashboard.Data) mailWebmailState {
	if mailWebmailURL(hostedSite, subscription, domain, data) != "" {
		return mailWebmailState{Label: "Ready"}
	}
	if !domain.Enabled || !domain.EffectiveEnabled || domain.Status != "in_sync" || subscription.Status != "active" || !subscriptionMailEnabled(subscription, data.SubscriptionServices) {
		return mailWebmailState{"Mail unavailable", "Activate this domain's mail service and account before opening webmail."}
	}
	if !subscriptionWebmailEnabled(subscription, data.SubscriptionServices) {
		return mailWebmailState{"Disabled by policy", "An administrator must enable webmail in this subscription's service plan or policy."}
	}
	if hostedSite.Status != "active" {
		return mailWebmailState{"Webmail unavailable", "Webmail access is unavailable while this website is inactive. The domain's active mail service can still be used in a mail app."}
	}
	host, found := webmailForSite(data.SubscriptionServices.WebmailHosts, hostedSite.ID)
	if !found || host.SubscriptionID != subscription.ID {
		return mailWebmailState{"Not configured", "Enable Roundcube for this domain. Access uses the server’s verified HTTPS login."}
	}
	if host.LastError != "" {
		return mailWebmailState{"Setup failed", host.LastError}
	}
	if host.Status == "failed" {
		return mailWebmailState{"Setup failed", "Review the webmail configuration and HTTPS certificate, then retry setup."}
	}
	if host.Status == "pending" || host.Status == "" {
		return mailWebmailState{"Setting up", "Webmail setup is queued. Open Tasks to check its progress."}
	}
	if host.Status == "active" && data.VerifiedWebmail == "" {
		return mailWebmailState{"Verification pending", "The shared webmail login will appear after HTTPS, IMAP and SMTP pass verification. You can still use a mail app."}
	}
	return mailWebmailState{"Unavailable", "Webmail is unavailable under the current account state or hostname configuration."}
}

func mailWebmailSiteAction(hostedSite dashboard.Site, subscription types.SubscriptionSummary, data dashboard.Data) string {
	host, found := webmailForSite(data.SubscriptionServices.WebmailHosts, hostedSite.ID)
	return mailWebmailAction(found && host.SubscriptionID == subscription.ID)
}
func mailMailboxLabel(enabled bool) string {
	if enabled {
		return "Mailbox enabled"
	}
	return "Mailbox suspended"
}

func mailConnectionURL(view WorkspaceView, siteID, mailboxID int64) string {
	return mailWorkspaceURL(view, siteID, "connection") + fmt.Sprintf("&mailbox_id=%d", mailboxID)
}

func mailClientCopy(view WorkspaceView) string {
	p := view.MailClient
	if view.MailClientError != "" || !p.IMAPTLS || (!p.SMTPTLS && !p.SMTPSTARTTLS) {
		return ""
	}
	smtp := "465 (SSL/TLS)"
	if !p.SMTPTLS {
		smtp = "587 (STARTTLS)"
	}
	return "Email / username: " + view.MailClientAddress + "\nIncoming IMAP: " + p.Hostname + "\nPort: 993 (SSL/TLS)\nOutgoing SMTP: " + p.Hostname + "\nPort: " + smtp + "\nAuthentication: required for incoming and outgoing mail.\nPassword: your mailbox password, not your panel password."
}

func mailFormView(view string) bool {
	return view == "create-address" || view == "edit-address" || view == "create-alias" || view == "edit-alias" || view == "webmail"
}

func mailReturnSiteID(primary, fallback int64) int64 {
	if primary > 0 {
		return primary
	}
	return fallback
}
func mailDeleteMessage(kind string) string {
	if kind == "mail_alias" {
		return "Delete this alias? Its destination mailboxes and messages are kept."
	}
	return "Delete this email address and permanently remove its messages? Other mailboxes and website files are kept."
}
func mailSelectedMailbox(items []dashboard.Mailbox, id int64, defaultQuota int) dashboard.Mailbox {
	for _, item := range items {
		if item.ID == id && id > 0 {
			return item
		}
	}
	return dashboard.Mailbox{QuotaMB: defaultQuota}
}
func mailSelectedAlias(items []dashboard.MailAlias, id int64) dashboard.MailAlias {
	for _, item := range items {
		if item.ID == id && id > 0 {
			return item
		}
	}
	return dashboard.MailAlias{}
}

func mailDialogID(kind string, subscriptionID, resourceID int64) string {
	if resourceID > 0 {
		return fmt.Sprintf("mail-%s-%d-%d", kind, subscriptionID, resourceID)
	}
	return fmt.Sprintf("mail-%s-%d", kind, subscriptionID)
}

func mailLocalPart(address string) string {
	local, _, found := strings.Cut(address, "@")
	if !found {
		return address
	}
	return local
}

func mailDomainForMailbox(domains []dashboard.MailDomain, mailbox dashboard.Mailbox) string {
	for _, domain := range domains {
		if domain.ID == mailbox.MailDomainID {
			return domain.Domain
		}
	}
	return ""
}

func mailQuotaUsage(mailboxes []dashboard.Mailbox, limit int) string {
	if limit < 0 {
		return fmt.Sprintf("%d / unlimited", len(mailboxes))
	}
	return fmt.Sprintf("%d / %d", len(mailboxes), limit)
}

func mailDomainOptionLabel(domain dashboard.MailDomain) string {
	if domain.Status == "failed" {
		return domain.Domain + " (failed)"
	}
	return domain.Domain
}

func mailSubscriptionGate(subscription types.SubscriptionSummary) string {
	if subscription.Status != "active" {
		return "This subscription is " + subscription.Status + ". Activate it before managing mail."
	}
	if subscription.MaxMailboxes == 0 {
		return "Mail is disabled by this subscription's entitlement snapshot (0 mailboxes)."
	}
	return "Mail is disabled by the subscription policy."
}

func mailFailureCardClass(failures int) string {
	if failures > 0 {
		return "np-mail-summary-alert"
	}
	return ""
}

func mailWebmailAction(found bool) string {
	if found {
		return "Reconfigure webmail"
	}
	return "Enable webmail"
}

func mailEnabledStatus(enabled bool) string {
	if enabled {
		return "active"
	}
	return "suspended"
}

func mailDomainDialogTitle(id int64) string {
	if id > 0 {
		return "Mail domain settings"
	}
	return "Add mail domain"
}

func mailboxDialogKind(id int64) string {
	if id > 0 {
		return "mailbox-edit"
	}
	return "mailbox"
}

func mailboxDialogResourceID(id, domainID int64) int64 {
	if id > 0 {
		return id
	}
	return domainID
}

func mailboxDialogTitle(id int64) string {
	if id > 0 {
		return "Edit mailbox"
	}
	return "Create email address"
}

func mailboxPasswordHint(id int64) string {
	if id > 0 {
		return "leave blank to keep the current password"
	}
	return "at least 12 characters"
}

func mailboxSubmitLabel(id int64) string {
	if id > 0 {
		return "Save mailbox"
	}
	return "Create mailbox"
}

func formatMailboxQuotaInput(quotaMB int) string {
	if quotaMB <= 0 {
		return ""
	}
	return fmt.Sprintf("%d", quotaMB)
}

func mailboxDefaultQuota(subscription types.SubscriptionSummary, data dashboard.Data) int {
	if account, ok := accountForSubscription(data.SubscriptionServices.Accounts, subscription.ID); ok && account.EffectivePolicy.Mail.MailboxQuotaMB > 0 {
		return account.EffectivePolicy.Mail.MailboxQuotaMB
	}
	return -1
}

func aliasDialogKind(id int64) string {
	if id > 0 {
		return "alias-edit"
	}
	return "alias"
}

func aliasDialogResourceID(id, domainID int64) int64 {
	if id > 0 {
		return id
	}
	return domainID
}

func aliasDialogTitle(id int64) string {
	if id > 0 {
		return "Edit alias"
	}
	return "Create alias"
}

func mailRelayStatus(settings types.MailSettingsView) string {
	if settings.SmarthostHost == "" {
		return "Direct delivery"
	}
	if settings.SmarthostConfigured {
		return settings.SmarthostHost + " (configured)"
	}
	return settings.SmarthostHost
}

func mailAlerts(items []types.UsageAlert, subscriptions []types.SubscriptionSummary) []types.UsageAlert {
	visible := make(map[int64]bool, len(subscriptions))
	for _, subscription := range subscriptions {
		visible[subscription.ID] = true
	}
	var out []types.UsageAlert
	for _, item := range items {
		kind := strings.ToLower(item.Kind)
		if visible[item.SubscriptionID] && (strings.Contains(kind, "mail") || strings.Contains(kind, "smtp")) {
			out = append(out, item)
		}
	}
	return out
}
