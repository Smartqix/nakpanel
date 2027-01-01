package web

import (
	"net/netip"
	"slices"
	"strings"

	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	controlpolicy "github.com/nakroteck/nakpanel/internal/control/policy"
	controlquota "github.com/nakroteck/nakpanel/internal/control/quota"
	controlwordpress "github.com/nakroteck/nakpanel/internal/control/wordpress"
	"github.com/nakroteck/nakpanel/internal/types"
)

// The overview uses the scoped snapshot. Public DNS and HTTPS probes remain
// explicit actions on the relevant tool, never a side effect of opening a site.
func domainAddressReadiness(site dashboard.Site, data dashboard.Data) (string, string) {
	if data.Phase6Error != "" {
		return "Status unavailable", ""
	}
	z, found := dnsZoneForSiteWorkspace(data.Phase6.DNSZones, data.Phase6.DNSRecords, site)
	switch {
	case !found || z.Mode != "primary":
		return "Check public DNS", "No local primary zone"
	case z.Status == "failed" || z.LastError != "":
		return "Zone update failed", ""
	case z.Status != "active" || z.AppliedRevision < z.DesiredRevision || z.AppliedRevision == 0:
		return "Zone update pending", ""
	case site.Delivery.NoWebsite():
		return "Zone applied locally", "Verify delegation with your registrar"
	}

	host := "@"
	if site.Domain != z.Domain {
		host = strings.TrimSuffix(site.Domain, "."+z.Domain)
		if host == site.Domain || host == "" {
			return "Check zone assignment", ""
		}
	}
	var addresses []string
	var a, aaaa, mismatch bool
	v4, _ := netip.ParseAddr(z.Address)
	v6, _ := netip.ParseAddr(z.IPv6Address)
	for _, r := range data.Phase6.DNSRecords {
		if r.ZoneID != z.ID || r.Host != host || (r.Type != "A" && r.Type != "AAAA") {
			continue
		}
		ip, err := netip.ParseAddr(r.Value)
		if err != nil {
			mismatch = true
			continue
		}
		addresses = append(addresses, ip.String())
		switch {
		case r.Type == "A" && ip.Is4() && ip == v4:
			a = true
		case r.Type == "AAAA" && ip.Is6() && ip == v6:
			aaaa = true
		default:
			mismatch = true
		}
	}
	if len(addresses) == 0 {
		return "Check address records", "No A or AAAA record for this name"
	}
	detail := strings.Join(addresses, " · ")
	if mismatch || v4.IsValid() && !a || v6.IsValid() && !aaaa {
		return "Review hosting IPs", detail
	}
	return "Addresses match locally", detail
}

func domainMailReadiness(site dashboard.Site, sub types.SubscriptionSummary, data dashboard.Data) (string, string) {
	if data.ServiceLoadError != "" {
		return "Status unavailable", ""
	}
	if !subscriptionMailEnabled(sub, data.SubscriptionServices) {
		return "Outside subscription", ""
	}
	domain, ok := mailDomainForSite(data.SubscriptionServices.MailDomains, site)
	if !ok {
		return "Not configured", ""
	}
	label := stateLabel(mailDomainState(domain))
	if label != "Active" {
		return label, ""
	}
	if data.Phase6Error != "" {
		return label, "DNS status unavailable"
	}
	return label, mailDNSReadiness(site, domain, data).Label
}

func domainRuntimeReadiness(site dashboard.Site, data dashboard.Data) (string, string) {
	version := site.PHPVersion
	if p, ok := sitePolicyView(data.SubscriptionServices.SitePolicies, site.ID); ok && p.ManagedPHPVersion != "" {
		version = p.ManagedPHPVersion
	}
	if version == "" {
		return "Not configured", ""
	}
	label := "PHP " + version
	switch {
	case data.CapabilityLoadError != "":
		return label, "Runtime status unavailable"
	case !slices.Contains(controlquota.ReadyPHPVersions(data.Capabilities), version):
		return label, "Runtime not ready"
	case site.SettingsStatus == "failed":
		return label, "Settings failed"
	case site.SettingsStatus == "pending" || site.SettingsStatus == "applying":
		return label, "Applying settings"
	default:
		return label, "Runtime ready"
	}
}

func domainWordPressReadiness(wp *controlwordpress.Workspace, data dashboard.Data) (string, string) {
	if wp == nil {
		return "Status unavailable", ""
	}
	if !wp.Available {
		switch wp.Reason {
		case controlwordpress.ErrDisabled.Error():
			return "Disabled by subscription", "Review Toolkit access and installation limits"
		case controlwordpress.ErrNotClassic.Error():
			return "Requires Classic PHP", ""
		case controlwordpress.ErrInactive.Error():
			return "Hosting inactive", ""
		default:
			return "Toolkit unavailable", ""
		}
	}
	state := siteOverviewWordPressState(wp)
	if state != "" && state != "removed" {
		if state == "ready" {
			if wp.Instance.ConvergenceStatus == "failed" {
				return "Needs attention", ""
			}
			return "Installed", wp.Instance.InstalledVersion
		}
		return stateLabel(state), ""
	}
	if wp.Reason != "" {
		return "Review failed setup", ""
	}
	if !controlpolicy.WordPressDatabaseAllowed(wp.Policy) {
		return "Check database limits", ""
	}
	if data.CapabilityLoadError != "" {
		return "Runtime status unavailable", ""
	}
	if !data.Capabilities.WPCLIAvailable {
		return "WP-CLI unavailable", ""
	}
	return "Not installed", "Install or discover WordPress"
}
