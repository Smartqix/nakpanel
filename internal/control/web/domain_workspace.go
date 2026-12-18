package web

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/types"
)

func domainWorkspaceClass(view WorkspaceView) string {
	if view.Route == "site-detail" && view.Tab == "mail" {
		return "np-app np-routed np-mail-page"
	}
	return "np-app np-routed"
}

func domainCanAddChild(site dashboard.Site, subscription types.SubscriptionSummary, actions DashboardActions) bool {
	return actions.CanCreateSite && !removalBusy(site) && subscription.Status == "active" &&
		site.Status == "active" && site.DesiredStatus == "active" && site.ParentSiteID == 0
}

func domainKind(site dashboard.Site, subscription types.SubscriptionSummary) string {
	if site.ParentSiteID > 0 {
		return "Subdomain"
	}
	if site.ID == subscription.PrimarySiteID {
		return "Primary domain"
	}
	return "Add-on domain"
}

func domainTLSLabel(site dashboard.Site) string {
	if site.TLSStatus == "active" {
		if site.TLSExpiresAt.Valid && !site.TLSExpiresAt.Time.After(time.Now()) {
			return "Expired"
		}
		if site.TLSExpiresAt.Valid && time.Until(site.TLSExpiresAt.Time) <= certificateExpiryWindow {
			return "Expires soon"
		}
		return "Secured"
	}
	switch site.TLSStatus {
	case "pending", "provisioning", "issuing":
		return "Issuing"
	case "failed":
		return "Needs attention"
	default:
		return "Not secured"
	}
}

func domainTLSTone(site dashboard.Site) string {
	switch domainTLSLabel(site) {
	case "Secured":
		return "success"
	case "Expired":
		return "danger"
	default:
		return "warning"
	}
}

func domainStateTone(state string) string {
	switch state {
	case "active", "in_sync", "configured":
		return "success"
	case "failed", "expired":
		return "danger"
	default:
		return "warning"
	}
}

func domainDNSLabel(site dashboard.Site, phase dashboard.Phase6Data) string {
	state := domainDNSStateForSite(phase, site)
	if site.ParentSiteID > 0 {
		zone, found := dnsZoneForSiteWorkspace(phase.DNSZones, phase.DNSRecords, site)
		state = subdomainDNSState(site, zone, found, phase.DNSRecords)
	}
	switch state {
	case "active", "in_sync":
		return "Configured"
	case "external":
		return "External"
	case "pending":
		return "Applying"
	case "failed":
		return "Needs attention"
	default:
		return "Not configured"
	}
}

func domainInventorySummary(sites []dashboard.Site) string {
	domains, children := 0, 0
	for _, site := range sites {
		if site.ParentSiteID > 0 {
			children++
		} else {
			domains++
		}
	}
	return fmt.Sprintf("%d %s and %d %s", domains, pluralDomain(domains, "domain"), children, pluralDomain(children, "subdomain"))
}

func pluralDomain(count int, noun string) string {
	if count == 1 {
		return noun
	}
	return noun + "s"
}

// Only carry the tool to another domain, never resource IDs, paths or filters.
func domainSwitchTool(site dashboard.Site, view WorkspaceView, actions DashboardActions) string {
	if removalBusy(site) {
		return "overview"
	}
	tool := view.Tab
	switch tool {
	case "mail-imports":
		tool = "mail"
	case "web-server":
		if site.Delivery.Mode != "" {
			tool = "hosting"
		}
	case "files":
		if !actions.CanUseFileManager {
			return "overview"
		}
	case "wordpress":
		if !actions.CanUseWordPress {
			return "overview"
		}
	case "hosting", "php", "mail", "dns", "ssl", "databases", "backups", "access",
		"git", "logs", "scheduled-tasks", "statistics", "staging", "redis", "applications":
	default:
		return "overview"
	}
	if site.Delivery.Mode != "" && !slices.Contains(site.Delivery.DomainTools(actions.CanUseFileManager), tool) {
		return "overview"
	}
	return tool
}

func domainToolURL(siteID int64, tool string, view WorkspaceView) string {
	base := workspacePath(view, "/sites/"+formatJobID(siteID))
	switch tool {
	case "overview", "hosting", "php", "mail", "dns", "ssl", "databases", "backups":
		return base + "?tab=" + tool
	case "files":
		return fileBasePath(view, siteID)
	default:
		return base + "/" + tool
	}
}

func domainCustomerName(subscription types.SubscriptionSummary) string {
	for _, value := range []string{subscription.CustomerName, subscription.CustomerCompany, subscription.CustomerEmail} {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return "Not configured"
}

func deliveryLabel(d types.WebDelivery) string {
	switch d.Mode {
	case "static":
		return "Static HTML"
	case "spa":
		return "Single-page app"
	case "alias":
		return "Domain alias"
	case "forward":
		return "Forwarding"
	case "dns":
		return "DNS only"
	case "mail":
		return "Mail only"
	}
	return "PHP website"
}
func deliverySortLabel(item dashboard.Site) string {
	if item.Delivery.Mode == "" {
		return item.PHPVersion
	}
	return deliveryLabel(item.Delivery)
}

func deliveryIcon(tab string) string {
	return map[string]string{"overview": "home", "hosting": "server", "ssl": "shield-check", "files": "folder", "git": "git-branch", "logs": "activity", "backups": "archive", "dns": "network", "mail": "mail"}[tab]
}
func deliveryToolTitle(tab string) string {
	return map[string]string{"overview": "Overview", "hosting": "Hosting", "ssl": "SSL/TLS", "files": "Files", "git": "Git", "logs": "Logs", "backups": "Backups", "dns": "DNS", "mail": "Mail"}[tab]
}

func certificateDomains(sites []dashboard.Site) []dashboard.Site {
	var eligible []dashboard.Site
	for _, site := range sites {
		if !site.Delivery.NoWebsite() {
			eligible = append(eligible, site)
		}
	}
	return eligible
}

func inventoryCreatePath(view WorkspaceView) string {
	if view.SelectedSubscription > 0 {
		return siteCreateChoicePath(view, "php")
	}
	return siteCreateBasePath(view)
}
