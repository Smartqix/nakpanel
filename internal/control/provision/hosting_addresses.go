package provision

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"

	"github.com/nakroteck/nakpanel/internal/types"
)

// Candidates must already be configured by the operator on this machine.
// Include private networks for LAN deployments. Never infer the public DNS
// address from interface order or publish temporary addresses automatically.
func HostingInterfaces() ([]string, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var ips []string
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			return nil, err
		}
		for _, a := range addrs {
			p, err := netip.ParsePrefix(a.String())
			if err != nil {
				continue
			}
			ip := p.Addr().Unmap()
			if ip.IsGlobalUnicast() && !seen[ip.String()] {
				ips = append(ips, ip.String())
				seen[ip.String()] = true
			}
		}
	}
	slices.Sort(ips)
	return ips, nil
}

// Serialize reservations with new zones and operator changes. The server
// default IPv4 remains the service endpoint even for a dedicated website.
func LockHostingAddresses(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(715,151)")
	return err
}

func (r *SQLPhase6Repository) initializeHostingDNS(ctx context.Context, tx *sql.Tx, siteID int64, domain string) error {
	var owner, sub int64
	var enabled, exists, dedicated bool
	err := tx.QueryRowContext(ctx, `SELECT s.owner_user_id,s.subscription_id,
 e.allow_dns AND COALESCE(e.hosting_policy->'dns'->>'mode','authoritative')='authoritative' AND rev.zone_status='active',
 EXISTS(SELECT 1 FROM dns_zones z WHERE z.site_id=s.id),
 COALESCE((e.hosting_policy->'dns'->>'dedicated_ip')::bool,false)
 FROM sites s JOIN subscription_entitlements e ON e.subscription_id=s.subscription_id
 CROSS JOIN dns_template_state st JOIN dns_template_revisions rev ON rev.id=st.active_revision_id
 WHERE s.id=$1`, siteID).Scan(&owner, &sub, &enabled, &exists, &dedicated)
	if err != nil || !enabled || exists {
		return err
	}
	if err = LockHostingAddresses(ctx, tx); err != nil {
		return err
	}
	var shared, web, v6 string
	err = tx.QueryRowContext(ctx, `SELECT
 COALESCE(max(host(address)) FILTER (WHERE family(address)=4 AND is_default),''),
 COALESCE(max(host(address)) FILTER (WHERE family(address)=4 AND subscription_id=$1 AND $2),''),
 COALESCE(max(host(address)) FILTER (WHERE family(address)=6 AND subscription_id=$1 AND $2),
 max(host(address)) FILTER (WHERE family(address)=6 AND is_default),'') FROM hosting_addresses`, sub, dedicated).Scan(&shared, &web, &v6)
	if err != nil || shared == "" {
		return err
	}
	if web == "" {
		web = shared
	}
	online, err := HostingInterfaces()
	if err != nil {
		return err
	}
	for _, ip := range []string{web, shared, v6} {
		if ip != "" && !slices.Contains(online, ip) {
			return errors.New("a hosting address is offline, review IP addresses in Tools & Settings")
		}
	}
	_, err = r.configureSiteDNS(ctx, tx, owner, phase6Site{id: siteID, domain: domain}, web, v6, shared)
	return err
}

// Derive AAAA companions from the managed web A records. Explicit template
// records win. Preserving the stable key makes subsequent sync reversible.
func WithWebIPv6(records []types.DNSTemplateRecord) []types.DNSTemplateRecord {
	out := append([]types.DNSTemplateRecord(nil), records...)
	for _, a := range records {
		if a.Type != "A" || a.ValueTemplate != "<ip.web>" || (a.HostTemplate != "@" && a.HostTemplate != "www") {
			continue
		}
		key := "web6-" + a.StableKey
		if len(key) > 96 {
			continue
		}
		duplicate := false
		for _, other := range records {
			if other.StableKey == key || other.Type == "AAAA" && other.HostTemplate == a.HostTemplate && (other.Scope == a.Scope || other.Scope == "all" || a.Scope == "all") {
				duplicate = true
				break
			}
		}
		if !duplicate {
			a.ID = 0
			a.Type = "AAAA"
			a.StableKey = key
			a.ValueTemplate = "<ipv6.web>"
			out = append(out, a)
		}
	}
	return out
}

func ExpandServiceAddress(value, service string) string {
	if service == "" {
		return value
	}
	return strings.NewReplacer("<ip.dns>", service, "<ip.mail>", service, "<ip.webmail>", service, "<ip.ftp>", service).Replace(value)
}
