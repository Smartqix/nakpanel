package dnstemplate

import (
	"context"
	"database/sql"
	"errors"
	"net/netip"
	"slices"

	"github.com/nakroteck/nakpanel/internal/control/provision"
	"github.com/nakroteck/nakpanel/internal/types"
)

const dedicatedSQL = `e.allow_dns AND COALESCE((e.hosting_policy->'dns'->>'dedicated_ip')::boolean,false)
 AND COALESCE(e.hosting_policy->'dns'->>'mode','authoritative')='authoritative' AND s.status='active'`
const addressUsesSQL = `(SELECT count(*) FROM dns_zones z WHERE host(a.address) IN (z.address,z.ipv6_address,z.service_address))`

func (m *Manager) hostingAddresses(ctx context.Context) (v types.HostingAddresses, err error) {
	local, err := provision.HostingInterfaces()
	if err != nil {
		return v, err
	}
	v.Available = slices.Clone(local)
	rows, err := m.db.QueryContext(ctx, `SELECT host(a.address),COALESCE(a.subscription_id,0),is_default,`+addressUsesSQL+` FROM hosting_addresses a ORDER BY family(address),address`)
	if err != nil {
		return v, err
	}
	defer rows.Close()
	for rows.Next() {
		var a types.HostingAddress
		if err = rows.Scan(&a.IP, &a.SubscriptionID, &a.Default, &a.Uses); err != nil {
			return v, err
		}
		a.Online = slices.Contains(local, a.IP)
		v.Pool = append(v.Pool, a)
		v.Available = slices.DeleteFunc(v.Available, func(ip string) bool { return ip == a.IP })
	}
	if err = rows.Err(); err != nil {
		return v, err
	}
	rows, err = m.db.QueryContext(ctx, `SELECT s.id,e.plan_name,COALESCE((SELECT min(domain) FROM sites WHERE subscription_id=s.id),'')
 FROM subscriptions s JOIN subscription_entitlements e ON e.subscription_id=s.id WHERE `+dedicatedSQL+` ORDER BY s.id`)
	if err != nil {
		return v, err
	}
	defer rows.Close()
	for rows.Next() {
		var sub types.HostingSubscriber
		if err = rows.Scan(&sub.ID, &sub.Plan, &sub.Domain); err != nil {
			return v, err
		}
		v.Subscriptions = append(v.Subscriptions, sub)
	}
	if err = rows.Err(); err != nil {
		return v, err
	}
	rows, err = m.db.QueryContext(ctx, `SELECT z.site_id,s.id,z.desired_revision,z.domain,z.address,z.ipv6_address,COALESCE(NULLIF(z.service_address,''),z.address),z.status,`+dedicatedSQL+`
 FROM dns_zones z JOIN sites w ON w.id=z.site_id JOIN subscriptions s ON s.id=w.subscription_id JOIN subscription_entitlements e ON e.subscription_id=s.id
 WHERE w.removal_state='none' AND z.mode='primary' AND s.status='active' AND e.allow_dns AND COALESCE(e.hosting_policy->'dns'->>'mode','authoritative')='authoritative' ORDER BY z.domain`)
	if err != nil {
		return v, err
	}
	defer rows.Close()
	for rows.Next() {
		var z types.HostingZone
		if err = rows.Scan(&z.SiteID, &z.SubscriptionID, &z.Revision, &z.Domain, &z.IPv4, &z.IPv6, &z.ServiceIP, &z.Status, &z.Dedicated); err != nil {
			return v, err
		}
		v.Zones = append(v.Zones, z)
	}
	return v, rows.Err()
}

func validIP(value string, v6 bool) bool {
	ip, err := netip.ParseAddr(value)
	return err == nil && ip.Zone() == "" && ip.IsGlobalUnicast() && !ip.Is4In6() && ip.Is6() == v6 && ip.String() == value
}

func (m *Manager) ChangeHostingAddress(ctx context.Context, c types.HostingAddressChange) error {
	if !validIP(c.IP, false) && !validIP(c.IP, true) {
		return errors.New("select a server IP address")
	}
	// A default must remain clearable after the provider removes its IP.
	if c.Action != "remove" && c.Action != "clear" {
		online, err := provision.HostingInterfaces()
		if err != nil {
			return err
		}
		if !slices.Contains(online, c.IP) || c.IPv6 != "" && !slices.Contains(online, c.IPv6) {
			return errors.New("select an address currently bound to this server")
		}
	}
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = provision.LockHostingAddresses(ctx, tx); err != nil {
		return err
	}
	var result sql.Result
	switch c.Action {
	case "register":
		if c.SubscriptionID != 0 {
			var ok bool
			err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM subscriptions s JOIN subscription_entitlements e ON e.subscription_id=s.id WHERE s.id=$1 AND `+dedicatedSQL+`)
 AND NOT EXISTS(SELECT 1 FROM dns_zones WHERE $2 IN (address,ipv6_address,service_address))`, c.SubscriptionID, c.IP).Scan(&ok)
			if err != nil {
				return err
			}
			if !ok {
				return errors.New("choose an unused address and an active subscription with dedicated IPs enabled")
			}
		}
		result, err = tx.ExecContext(ctx, `INSERT INTO hosting_addresses(address,subscription_id) VALUES($1::inet,NULLIF($2::bigint,0)) ON CONFLICT DO NOTHING`, c.IP, c.SubscriptionID)
	case "default":
		if _, err = tx.ExecContext(ctx, `UPDATE hosting_addresses SET is_default=false WHERE is_default AND family(address)=family($1::inet)`, c.IP); err != nil {
			return err
		}
		result, err = tx.ExecContext(ctx, `UPDATE hosting_addresses SET is_default=true WHERE address=$1::inet AND subscription_id IS NULL`, c.IP)
	case "clear":
		result, err = tx.ExecContext(ctx, `UPDATE hosting_addresses SET is_default=false WHERE address=$1::inet AND is_default`, c.IP)
	case "remove":
		result, err = tx.ExecContext(ctx, `DELETE FROM hosting_addresses a WHERE a.address=$1::inet AND NOT is_default AND `+addressUsesSQL+`=0`, c.IP)
	case "assign":
		if c.SiteID <= 0 || c.Revision <= 0 || !validIP(c.IP, false) || c.IPv6 != "" && !validIP(c.IPv6, true) {
			return errors.New("choose an IPv4 address and optionally an IPv6 address")
		}
		return m.assignZone(ctx, tx, c)
	default:
		return errors.New("unknown IP address operation")
	}
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("check address availability, existing reservations and default assignments, then refresh")
	}
	return tx.Commit()
}

func (m *Manager) assignZone(ctx context.Context, tx *sql.Tx, c types.HostingAddressChange) error {
	var id int64
	err := tx.QueryRowContext(ctx, `SELECT z.id FROM dns_zones z JOIN sites w ON w.id=z.site_id
 JOIN subscriptions s ON s.id=w.subscription_id JOIN subscription_entitlements e ON e.subscription_id=s.id
 WHERE z.site_id=$1 AND w.removal_state='none' AND w.status='active' AND z.mode='primary' AND s.status='active'
 AND z.desired_revision=$2 AND z.status='active' AND e.allow_dns AND COALESCE(e.hosting_policy->'dns'->>'mode','authoritative')='authoritative'
 AND (SELECT count(*) FROM hosting_addresses a WHERE host(a.address) IN ($3,$4)
 AND (a.subscription_id IS NULL OR (a.subscription_id=s.id AND `+dedicatedSQL+`)))=CASE WHEN $4='' THEN 1 ELSE 2 END
 FOR UPDATE OF z,w,s,e`, c.SiteID, c.Revision, c.IP, c.IPv6).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("check the current zone revision, active hosting plan and IP reservation before retrying")
	}
	if err != nil {
		return err
	}
	z, err := m.zoneByID(ctx, tx, id, false)
	if err != nil {
		return err
	}
	if z.Address == c.IP && z.IPv6Address == c.IPv6 {
		return errors.New("these addresses are already assigned")
	}
	template, err := m.templateByRevision(ctx, tx, z.TemplateRevision)
	if err != nil {
		return err
	}
	change, err := websiteAddressPlan(z, template, c.IP, c.IPv6)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE dns_zones SET service_address=COALESCE(NULLIF(service_address,''),address),address=$2,ipv6_address=$3 WHERE id=$1`, id, c.IP, c.IPv6); err != nil {
		return err
	}
	for recordID, record := range change.update {
		if record.Origin != "system" {
			continue
		}
		if _, err = tx.ExecContext(ctx, `UPDATE dns_records SET value=$1,updated_at=now() WHERE id=$2 AND zone_id=$3 AND origin='system' AND locally_modified=false`, record.Value, recordID, id); err != nil {
			return err
		}
		delete(change.update, recordID)
	}
	if err = applyZonePlanMutationsTx(ctx, tx, id, z.TemplateRevision, change); err != nil {
		return err
	}
	return m.enqueueZoneTx(ctx, tx, id, false)
}

// Keep the zone's installed template revision. Never apply unrelated pending
// template edits, customer overrides, mail records or nameserver changes.
func websiteAddressPlan(z zoneSnapshot, t types.DNSTemplateRevision, ip, v6 string) (zonePlan, error) {
	p := zonePlan{update: map[int64]types.DNSRecord{}}
	managed := map[string]bool{}
	records := provision.WithWebIPv6(t.Records)
	for _, r := range records {
		if (r.ValueTemplate == "<ip.web>" && r.Type == "A") || (r.ValueTemplate == "<ipv6.web>" && r.Type == "AAAA") {
			managed[r.StableKey] = true
		}
	}
	hosts := map[string]int64{"@": z.SiteID, "www": z.SiteID}
	for id, s := range z.SubdomainSite {
		hosts[s.Subdomain] = id
	}
	apex := false
	var aRecords []types.DNSRecord
	has6 := map[string]bool{}
	for _, r := range z.Records {
		owner, ok := hosts[r.Host]
		if !ok {
			continue
		}
		if r.Type == "CNAME" || r.Type == "AAAA" && v6 != z.IPv6Address && (r.LocallyModified || r.Origin == "custom") {
			return p, errors.New("review custom AAAA or CNAME records in DNS before reassigning this zone")
		}
		if r.Type != "A" && r.Type != "AAAA" {
			continue
		}
		if r.OwnerSiteID != owner || r.LocallyModified || !(r.Origin == "template" && managed[r.TemplateRecordKey] || r.Origin == "system" && r.Host != "www") {
			if r.Host == "@" || r.Host == "www" {
				return p, errors.New("website addresses contain overrides, review the DNS records first")
			}
			continue
		}
		if r.Type == "AAAA" {
			has6[r.Host] = true
			if r.Value != z.IPv6Address {
				return p, ErrConflict
			}
			if v6 == "" {
				p.remove = append(p.remove, r.ID)
				continue
			}
			r.Value = v6
		} else {
			if r.Value != z.Address {
				return p, ErrConflict
			}
			if r.Host == "@" {
				apex = true
			}
			r.Value = ip
			aRecords = append(aRecords, r)
		}
		p.update[r.ID] = r
	}
	if !apex {
		return p, errors.New("the zone needs a managed apex A record to change addresses")
	}
	for _, r := range aRecords {
		if v6 == "" || has6[r.Host] {
			continue
		}
		if r.Origin == "template" {
			// Use the same key and TTL as template creation and sync. A
			// manually defined companion takes precedence over a derived one.
			expansion := z.expansionForSite(r.OwnerSiteID)
			expansion.ipv6 = v6
			var companion types.DNSRecord
			for _, rule := range records {
				if rule.Type != "AAAA" || rule.ValueTemplate != "<ipv6.web>" {
					continue
				}
				expanded, omit, err := expandTemplateRecord(rule, expansion)
				if err != nil {
					return p, err
				}
				if !omit && expanded.Host == r.Host {
					if companion.TemplateRecordKey != "" {
						return p, errors.New("review duplicate website AAAA rules in the DNS template")
					}
					companion = expanded
				}
			}
			if companion.TemplateRecordKey == "" {
				return p, errors.New("review the website AAAA rule in the DNS template before assigning IPv6")
			}
			if z.SuppressedKeys[r.OwnerSiteID][companion.TemplateRecordKey] {
				return p, errors.New("restore the deleted website AAAA record before assigning IPv6")
			}
			companion.OwnerSiteID = r.OwnerSiteID
			r = companion
		} else {
			r.ID = 0
			r.TemplateRecordKey = ""
			r.Type = "AAAA"
			r.Value = v6
		}
		p.add = append(p.add, r)
	}
	return p, nil
}
