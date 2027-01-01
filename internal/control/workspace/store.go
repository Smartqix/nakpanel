package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/lib/pq"
	"strings"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/types"
)

var ErrNotFound = errors.New("workspace object not found")

type Store struct {
	db *sql.DB
}

func NewStore(db *sql.DB) *Store { return &Store{db: db} }

func (s *Store) CanManageSubscription(ctx context.Context, actor auth.SessionUser, subscriptionID int64) (bool, error) {
	if actor.Role == auth.RoleAdmin {
		return true, nil
	}
	if (actor.Role != auth.RoleClient && actor.Role != auth.RoleReseller) || subscriptionID <= 0 {
		return false, nil
	}
	return s.exists(ctx, `SELECT EXISTS (
SELECT 1 FROM subscriptions sub
JOIN customers c ON c.id = sub.customer_id
LEFT JOIN reseller_accounts r ON r.id=c.reseller_id
LEFT JOIN reseller_subscriptions rs ON rs.reseller_id=r.id AND rs.status='active'
WHERE sub.id = $1
AND (( $3::text='client' AND c.login_user_id=$2) OR ($3::text='reseller' AND r.login_user_id=$2 AND r.status='active' AND rs.id IS NOT NULL))
)`, subscriptionID, actor.ID, string(actor.Role))
}

func (s *Store) CanManageDomain(ctx context.Context, actor auth.SessionUser, domain string) (bool, error) {
	if actor.Role == auth.RoleAdmin {
		return true, nil
	}
	if actor.Role != auth.RoleClient && actor.Role != auth.RoleReseller {
		return false, nil
	}
	return s.exists(ctx, `SELECT EXISTS (
SELECT 1 FROM sites r
JOIN subscriptions sub ON sub.id = r.subscription_id
JOIN customers c ON c.id = sub.customer_id
LEFT JOIN reseller_accounts ra ON ra.id=c.reseller_id
LEFT JOIN reseller_subscriptions rs ON rs.reseller_id=ra.id AND rs.status='active'
WHERE r.domain = $1 AND r.status <> 'failed' AND sub.status = 'active' AND c.status = 'active'
AND (($3::text='client' AND c.login_user_id=$2) OR ($3::text='reseller' AND ra.login_user_id=$2 AND ra.status='active' AND rs.id IS NOT NULL))
)`, strings.ToLower(strings.TrimSpace(domain)), actor.ID, string(actor.Role))
}

func (s *Store) CanManageDNS(ctx context.Context, actor auth.SessionUser, domain string) (bool, error) {
	if actor.Role == auth.RoleAdmin {
		return s.exists(ctx, `SELECT EXISTS (
SELECT 1 FROM sites r
JOIN subscriptions sub ON sub.id=r.subscription_id
JOIN customers c ON c.id=sub.customer_id
LEFT JOIN reseller_accounts ra ON ra.id=c.reseller_id
LEFT JOIN reseller_subscriptions rs ON rs.reseller_id=ra.id AND rs.status='active'
WHERE r.domain=$1 AND r.status<>'failed' AND sub.status='active' AND c.status='active'
AND (c.reseller_id IS NULL OR (ra.status='active' AND rs.id IS NOT NULL))
)`, strings.ToLower(strings.TrimSpace(domain)))
	}
	if actor.Role != auth.RoleClient && actor.Role != auth.RoleReseller {
		return false, nil
	}
	return s.exists(ctx, `SELECT EXISTS (
SELECT 1 FROM sites r
JOIN subscriptions sub ON sub.id = r.subscription_id
JOIN subscription_entitlements e ON e.subscription_id = sub.id
JOIN customers c ON c.id = sub.customer_id
LEFT JOIN reseller_accounts ra ON ra.id=c.reseller_id
LEFT JOIN reseller_subscriptions rs ON rs.reseller_id=ra.id AND rs.status='active'
WHERE r.domain = $1 AND r.status <> 'failed' AND sub.status = 'active' AND e.allow_dns = TRUE AND c.status = 'active'
AND (($3::text='client' AND c.login_user_id=$2) OR ($3::text='reseller' AND ra.login_user_id=$2 AND ra.status='active' AND rs.id IS NOT NULL))
)`, strings.ToLower(strings.TrimSpace(domain)), actor.ID, string(actor.Role))
}

func (s *Store) CanManagePHP(ctx context.Context, actor auth.SessionUser, domain string) (bool, error) {
	return s.canManageDomainCapability(ctx, actor, domain, "allow_php_settings")
}

func (s *Store) CanManageTLS(ctx context.Context, actor auth.SessionUser, domain string) (bool, error) {
	return s.canManageDomainCapability(ctx, actor, domain, "allow_tls")
}

func (s *Store) canManageDomainCapability(ctx context.Context, actor auth.SessionUser, domain, capability string) (bool, error) {
	if actor.Role == auth.RoleAdmin {
		return true, nil
	}
	if actor.Role != auth.RoleClient && actor.Role != auth.RoleReseller {
		return false, nil
	}
	column := map[string]string{"allow_php_settings": "e.allow_php_settings", "allow_tls": "e.allow_tls"}[capability]
	if column == "" {
		return false, nil
	}
	return s.exists(ctx, `SELECT EXISTS (
SELECT 1 FROM sites r
JOIN subscriptions sub ON sub.id=r.subscription_id
JOIN subscription_entitlements e ON e.subscription_id=sub.id
JOIN customers c ON c.id=sub.customer_id
LEFT JOIN reseller_accounts ra ON ra.id=c.reseller_id
LEFT JOIN reseller_subscriptions rs ON rs.reseller_id=ra.id AND rs.status='active'
WHERE r.domain=$1 AND r.status<>'failed' AND sub.status='active' AND c.status='active' AND `+column+`=TRUE
AND (($3::text='client' AND c.login_user_id=$2) OR ($3::text='reseller' AND ra.login_user_id=$2 AND ra.status='active' AND rs.id IS NOT NULL))
)`, strings.ToLower(strings.TrimSpace(domain)), actor.ID, string(actor.Role))
}

func (s *Store) CanManageBackup(ctx context.Context, actor auth.SessionUser, backupID int64) (bool, error) {
	if actor.Role == auth.RoleAdmin {
		return true, nil
	}
	if (actor.Role != auth.RoleClient && actor.Role != auth.RoleReseller) || backupID <= 0 {
		return false, nil
	}
	return s.exists(ctx, `SELECT EXISTS (
SELECT 1 FROM backups b
JOIN subscriptions sub ON sub.id = b.subscription_id
JOIN subscription_entitlements e ON e.subscription_id=sub.id
JOIN customers c ON c.id = sub.customer_id
LEFT JOIN reseller_accounts ra ON ra.id=c.reseller_id
LEFT JOIN reseller_subscriptions rs ON rs.reseller_id=ra.id AND rs.status='active'
WHERE b.id = $1 AND sub.status = 'active' AND e.allow_backups=TRUE AND c.status = 'active'
AND (($3::text='client' AND c.login_user_id=$2) OR ($3::text='reseller' AND ra.login_user_id=$2 AND ra.status='active' AND rs.id IS NOT NULL))
)`, backupID, actor.ID, string(actor.Role))
}

func (s *Store) CanManageCustomer(ctx context.Context, actor auth.SessionUser, customerID int64) (bool, error) {
	if actor.Role == auth.RoleAdmin {
		return true, nil
	}
	if actor.Role != auth.RoleReseller || customerID <= 0 {
		return false, nil
	}
	return s.exists(ctx, `SELECT EXISTS(SELECT 1 FROM customers c JOIN reseller_accounts r ON r.id=c.reseller_id JOIN reseller_subscriptions rs ON rs.reseller_id=r.id AND rs.status='active' WHERE c.id=$1 AND r.login_user_id=$2 AND r.status='active')`, customerID, actor.ID)
}

func (s *Store) CanManagePlan(ctx context.Context, actor auth.SessionUser, planID int64) (bool, error) {
	if actor.Role == auth.RoleAdmin {
		return true, nil
	}
	if actor.Role != auth.RoleReseller || planID <= 0 {
		return false, nil
	}
	return s.exists(ctx, `SELECT EXISTS(SELECT 1 FROM plans p JOIN reseller_accounts r ON r.id=p.reseller_id JOIN reseller_subscriptions rs ON rs.reseller_id=r.id AND rs.status='active' WHERE p.id=$1 AND r.login_user_id=$2 AND r.status='active')`, planID, actor.ID)
}

func (s *Store) exists(ctx context.Context, query string, args ...any) (bool, error) {
	if s == nil || s.db == nil {
		return false, errors.New("workspace database is not configured")
	}
	var ok bool
	if err := s.db.QueryRowContext(ctx, query, args...).Scan(&ok); err != nil {
		return false, err
	}
	return ok, nil
}

func (s *Store) ListSitesForUser(ctx context.Context, userID int64) ([]dashboard.Site, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.id, r.username, r.domain, r.php_version, r.status, r.last_error,
	       r.tls_status, r.tls_issuer, r.tls_expires_at, r.tls_last_error, r.tls_cert_path, r.tls_key_path,
		       COALESCE(r.subscription_id, 0), COALESCE(r.customer_id, 0), r.desired_status, r.desired_php_version,
		       r.https_redirect, r.desired_https_redirect, r.settings_status, r.settings_error, r.tls_auto_renew, r.document_root,
		       COALESCE(r.parent_site_id,0), r.dns_zone_mode,r.removal_state,checks.last_successful_at,r.web_mode,r.web_target
FROM sites r JOIN customers c ON c.id = r.customer_id
LEFT JOIN site_website_checks checks ON checks.site_id = r.id AND checks.domain = r.domain
WHERE c.login_user_id = $1 OR c.reseller_id=(SELECT id FROM reseller_accounts WHERE login_user_id=$1) ORDER BY r.domain`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []dashboard.Site
	for rows.Next() {
		var item dashboard.Site
		var expires, checkedAt sql.NullTime
		if err := rows.Scan(&item.ID, &item.Username, &item.Domain, &item.PHPVersion, &item.Status, &item.LastError,
			&item.TLSStatus, &item.TLSIssuer, &expires, &item.TLSLastError, &item.TLSCertPath, &item.TLSKeyPath,
			&item.SubscriptionID, &item.CustomerID, &item.DesiredStatus, &item.DesiredPHPVersion,
			&item.HTTPSRedirect, &item.DesiredHTTPSRedirect, &item.SettingsStatus, &item.SettingsError, &item.TLSAutoRenew,
			&item.DocumentRoot, &item.ParentSiteID, &item.DNSZoneMode, &item.RemovalState, &checkedAt, &item.Delivery.Mode, &item.Delivery.Target); err != nil {
			return nil, err
		}
		item.LastSuccessfulWebsiteCheck = dashboard.NullableTime(checkedAt)
		item.TLSExpiresAt = dashboard.NullableTime{Time: expires.Time, Valid: expires.Valid}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) ListDatabasesForUser(ctx context.Context, userID int64) ([]dashboard.Database, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.id, r.engine, r.db_name, r.db_user, r.status, r.last_error,
	       COALESCE(r.subscription_id, 0), COALESCE(r.customer_id, 0), COALESCE(r.site_id,0)
FROM databases r JOIN customers c ON c.id = r.customer_id
WHERE c.login_user_id = $1 OR c.reseller_id=(SELECT id FROM reseller_accounts WHERE login_user_id=$1) ORDER BY r.db_name`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []dashboard.Database
	for rows.Next() {
		var item dashboard.Database
		if err := rows.Scan(&item.ID, &item.Engine, &item.Name, &item.User, &item.Status, &item.LastError, &item.SubscriptionID, &item.CustomerID, &item.SiteID); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) GetPhase6ForUser(ctx context.Context, userID int64) (dashboard.Phase6Data, error) {
	data := dashboard.Phase6Data{}
	rows, err := s.db.QueryContext(ctx, `SELECT b.id, b.target_name, b.status, b.archive_path, b.size_bytes, b.last_error, b.created_at, COALESCE(b.site_id,0), COALESCE(b.subscription_id,0), b.database_names
FROM backups b JOIN customers c ON c.id = b.customer_id WHERE (c.login_user_id = $1 OR c.reseller_id=(SELECT id FROM reseller_accounts WHERE login_user_id=$1))
AND ($2::bigint = 0 OR b.site_id = $2) ORDER BY b.created_at DESC, b.id DESC LIMIT 50`, userID, dashboard.BackupSiteID(ctx))
	if err != nil {
		return data, err
	}
	for rows.Next() {
		var b dashboard.Backup
		if err := rows.Scan(&b.ID, &b.TargetName, &b.Status, &b.ArchivePath, &b.SizeBytes, &b.LastError, &b.CreatedAt, &b.SiteID, &b.SubscriptionID, pq.Array(&b.Databases)); err != nil {
			rows.Close()
			return data, err
		}
		data.Backups = append(data.Backups, b)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return data, err
	}
	if err := rows.Close(); err != nil {
		return data, err
	}
	data.Restores, err = dashboard.RestoreRuns(ctx, s.db, dashboard.RestoreScope{LoginUserID: userID, SiteID: dashboard.BackupSiteID(ctx)})
	if err != nil {
		return data, err
	}
	rows, err = s.db.QueryContext(ctx, `SELECT z.id,z.domain,z.address,z.ipv6_address,COALESCE(NULLIF(z.service_address,''),z.address),z.serial,z.status,z.zone_path,
z.last_error,z.created_at,z.site_id,COALESCE(z.parent_zone_id,0),z.mode,z.dnssec_enabled,
array_to_string(z.upstream_primaries,E'\n'),
array_to_string(COALESCE(z.transfer_cidrs,revision.transfer_cidrs),E'\n'),
COALESCE(z.template_revision,0),z.template_status,z.desired_revision,z.applied_revision,
(SELECT active.revision FROM dns_template_state state JOIN dns_template_revisions active ON active.id=state.active_revision_id),
COALESCE(z.soa_override->>'primary_nameserver',replace(revision.primary_nameserver,'<domain>',z.domain)),
COALESCE(z.soa_override->>'responsible_mailbox',replace(revision.responsible_mailbox,'<domain>',z.domain)),
COALESCE(z.soa_override->>'serial_format',revision.serial_format),
COALESCE((z.soa_override->>'default_ttl')::int,revision.default_ttl),
COALESCE((z.soa_override->>'refresh_seconds')::int,revision.refresh_seconds),
COALESCE((z.soa_override->>'retry_seconds')::int,revision.retry_seconds),
COALESCE((z.soa_override->>'expire_seconds')::int,revision.expire_seconds),
COALESCE((z.soa_override->>'minimum_ttl')::int,revision.minimum_ttl)
	FROM dns_zones z
	JOIN sites r ON r.id=z.site_id JOIN customers c ON c.id=r.customer_id
	JOIN dns_template_revisions revision ON revision.revision=z.template_revision
WHERE c.login_user_id=$1 OR c.reseller_id=(SELECT id FROM reseller_accounts WHERE login_user_id=$1)
ORDER BY z.created_at DESC LIMIT 100`, userID)
	if err != nil {
		return data, err
	}
	defer rows.Close()
	for rows.Next() {
		var z dashboard.DNSZone
		if err := rows.Scan(&z.ID, &z.Domain, &z.Address, &z.IPv6Address, &z.ServiceAddress, &z.Serial,
			&z.Status, &z.ZonePath, &z.LastError, &z.CreatedAt, &z.SiteID, &z.ParentZoneID,
			&z.Mode, &z.DNSSEC, &z.UpstreamPrimaries, &z.TransferCIDRs, &z.TemplateRevision,
			&z.TemplateStatus, &z.DesiredRevision, &z.AppliedRevision,
			&z.CurrentTemplateRevision,
			&z.SOA.PrimaryNameserver, &z.SOA.ResponsibleMailbox, &z.SOA.SerialFormat,
			&z.SOA.DefaultTTL, &z.SOA.RefreshSeconds, &z.SOA.RetrySeconds,
			&z.SOA.ExpireSeconds, &z.SOA.MinimumTTL); err != nil {
			return data, err
		}
		data.DNSZones = append(data.DNSZones, z)
	}
	if err := rows.Err(); err != nil {
		return data, err
	}
	if err := rows.Close(); err != nil {
		return data, err
	}
	recordRows, err := s.db.QueryContext(ctx, `SELECT dr.id,dr.zone_id,COALESCE(dr.owner_site_id,0),dr.host,
dr.record_type,dr.value,COALESCE(dr.priority,0),COALESCE(dr.weight,0),COALESCE(dr.port,0),dr.ttl,
dr.origin,COALESCE(dr.template_record_key,''),COALESCE(dr.template_revision,0),dr.locally_modified
FROM dns_records dr JOIN dns_zones z ON z.id=dr.zone_id JOIN sites r ON r.id=z.site_id JOIN customers c ON c.id=r.customer_id
WHERE c.login_user_id=$1 OR c.reseller_id=(SELECT id FROM reseller_accounts WHERE login_user_id=$1)
ORDER BY dr.zone_id,dr.host,dr.record_type,dr.id`, userID)
	if err != nil {
		return data, err
	}
	defer recordRows.Close()
	for recordRows.Next() {
		var record types.DNSRecord
		if err := recordRows.Scan(&record.ID, &record.ZoneID, &record.OwnerSiteID, &record.Host,
			&record.Type, &record.Value, &record.Priority, &record.Weight, &record.Port,
			&record.TTL, &record.Origin, &record.TemplateRecordKey, &record.TemplateRevision,
			&record.LocallyModified); err != nil {
			return data, err
		}
		data.DNSRecords = append(data.DNSRecords, record)
	}
	return data, recordRows.Err()
}

// Search returns at most perKind matches of each kind, so many matching websites
// cannot hide the customer someone typed. Kinds are ordered by their best match.
func (s *Store) Search(ctx context.Context, actor auth.SessionUser, query string, perKind int, customerID int64) ([]types.SearchResult, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return []types.SearchResult{}, nil
	}
	if perKind <= 0 || perKind > 20 {
		perKind = 5
	}
	pattern := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(query)
	rows, err := s.db.QueryContext(ctx, `
WITH actor_reseller AS (
  SELECT id FROM reseller_accounts WHERE login_user_id=$3
), visible_customers AS (
  SELECT c.id FROM customers c WHERE ($5::bigint=0 OR c.id=$5)
  AND ($2::text='admin' OR c.login_user_id=$3
       OR ($2::text='reseller' AND c.reseller_id=(SELECT id FROM actor_reseller)))
), found AS (
  SELECT 'customer'::text kind, c.id, COALESCE(NULLIF(c.display_name,''),c.email) label,
    concat_ws(' · ',NULLIF(c.company,''),c.email) detail, '/customers/' || c.id url, 1 rank, c.email || ' ' || c.company other
  FROM customers c WHERE $5::bigint=0 AND ($2::text='admin' OR ($2::text='reseller' AND c.reseller_id=(SELECT id FROM actor_reseller)))
  UNION ALL
  SELECT 'site', r.id, r.domain, r.status, '/sites/' || r.id, 2, ''
  FROM sites r WHERE r.customer_id IN (SELECT id FROM visible_customers)
  UNION ALL
  SELECT 'subscription', sub.id, COALESCE(NULLIF(sub.name,''),'Subscription ' || sub.id), e.plan_name, '/subscriptions/' || sub.id, 3, e.plan_name
  FROM subscriptions sub JOIN subscription_entitlements e ON e.subscription_id=sub.id WHERE sub.customer_id IN (SELECT id FROM visible_customers)
  UNION ALL
  SELECT 'reseller', ra.id, COALESCE(NULLIF(ra.display_name,''),ra.email), concat_ws(' · ',NULLIF(ra.company,''),ra.email), '/resellers/' || ra.id, 4, ra.email || ' ' || ra.company
  FROM reseller_accounts ra WHERE $2::text='admin' AND $5::bigint=0
  UNION ALL
  SELECT 'plan', p.id, p.name, p.description, '/service-plans/' || p.id, 5, ''
  FROM plans p WHERE $5::bigint=0 AND ($2::text='admin' OR ($2::text='reseller' AND p.reseller_id=(SELECT id FROM actor_reseller)))
  UNION ALL
  SELECT 'database', d.id, d.db_name, d.engine || ' / ' || d.status, CASE WHEN d.site_id IS NULL THEN '/databases' ELSE '/sites/' || d.site_id || '?tab=databases' END, 6, ''
  FROM databases d WHERE d.customer_id IN (SELECT id FROM visible_customers)
  UNION ALL
  SELECT 'mailbox', mb.id, lower(mb.local_part)||'@'||md.domain, COALESCE(NULLIF(sub.name,''),'Subscription ' || sub.id),
    CASE WHEN site.id IS NULL THEN '/subscriptions/' || sub.id || '?tab=mail' ELSE '/sites/' || site.id || '?tab=mail' END, 7, ''
  FROM mailboxes mb JOIN mail_domains md ON md.id=mb.mail_domain_id JOIN subscriptions sub ON sub.id=md.subscription_id
  LEFT JOIN sites site ON site.id=md.site_id OR (md.site_id IS NULL AND site.subscription_id=md.subscription_id AND lower(site.domain)=lower(md.domain))
  WHERE sub.customer_id IN (SELECT id FROM visible_customers)
  UNION ALL
  SELECT 'mail_domain', md.id, md.domain, COALESCE(NULLIF(sub.name,''),'Subscription ' || sub.id),
    CASE WHEN site.id IS NULL THEN '/subscriptions/' || sub.id || '?tab=mail' ELSE '/sites/' || site.id || '?tab=mail' END, 8, ''
  FROM mail_domains md JOIN subscriptions sub ON sub.id=md.subscription_id
  LEFT JOIN sites site ON site.id=md.site_id OR (md.site_id IS NULL AND site.subscription_id=md.subscription_id AND lower(site.domain)=lower(md.domain))
  WHERE sub.customer_id IN (SELECT id FROM visible_customers)
), scored AS (
  SELECT *, CASE WHEN label ILIKE $1 THEN 0 WHEN label ILIKE $1 || '%' THEN 1 WHEN label ILIKE '%' || $1 || '%' THEN 2 ELSE 3 END closeness
  FROM found WHERE label ILIKE '%' || $1 || '%' OR other ILIKE '%' || $1 || '%'
), numbered AS (
  SELECT *, row_number() OVER (PARTITION BY kind ORDER BY closeness,label,id) place, min(closeness) OVER (PARTITION BY kind) best FROM scored
)
SELECT kind,id,label,detail,url,COALESCE((SELECT web_mode FROM sites s WHERE numbered.kind='site' AND s.id=numbered.id),'')
FROM numbered WHERE place <= $4 ORDER BY best,rank,place`, pattern, string(actor.Role), actor.ID, perKind, customerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	results := make([]types.SearchResult, 0)
	for rows.Next() {
		var item types.SearchResult
		var delivery types.WebDelivery
		if err := rows.Scan(&item.Kind, &item.ID, &item.Label, &item.Detail, &item.URL, &delivery.Mode); err != nil {
			return nil, err
		}
		if item.Kind == "site" {
			item.Tools = delivery.DomainTools(true)
		}
		results = append(results, item)
	}
	return results, rows.Err()
}

func (s *Store) RecordAudit(ctx context.Context, event types.AuditEvent) error {
	if event.Metadata == nil {
		event.Metadata = json.RawMessage(`{}`)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO audit_events(actor_user_id,customer_id,subscription_id,action,target_type,target_id,metadata)
VALUES($1,NULLIF($2,0),NULLIF($3,0),$4,$5,NULLIF($6,0),$7)`, event.ActorUserID, event.CustomerID, event.SubscriptionID, event.Action, event.TargetType, event.TargetID, event.Metadata)
	return err
}

// ListAudit returns recent audit events, newest first. A subscription ID narrows
// them to that subscription. Customers and resellers see only subscriptions they
// own, and events recorded by someone else on the provider side are attributed
// to "Your provider" instead of exposing a staff address.
func (s *Store) ListAudit(ctx context.Context, actor auth.SessionUser, subscriptionID int64, limit int) ([]types.AuditEvent, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if actor.Role != auth.RoleAdmin && subscriptionID <= 0 {
		return []types.AuditEvent{}, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT e.id,COALESCE(e.actor_user_id,0),
  CASE WHEN $2::text='admin' OR e.actor_user_id=$3 OR u.role='client' THEN COALESCE(u.email,e.actor_label,'operator') ELSE 'Your provider' END,
  COALESCE(e.customer_id,0),COALESCE(e.subscription_id,0),e.action,e.target_type,COALESCE(e.target_id,0),
  CASE WHEN $2::text='admin' THEN e.metadata ELSE '{}'::jsonb END,e.created_at
FROM audit_events e LEFT JOIN users u ON u.id=e.actor_user_id
WHERE ($4::bigint=0 OR e.subscription_id=$4)
  AND ($2::text='admin' OR e.subscription_id IN (
    SELECT s.id FROM subscriptions s JOIN customers c ON c.id=s.customer_id
    WHERE c.login_user_id=$3 OR ($2::text='reseller' AND c.reseller_id=(SELECT id FROM reseller_accounts WHERE login_user_id=$3))))
ORDER BY e.created_at DESC,e.id DESC LIMIT $1`, limit, string(actor.Role), actor.ID, subscriptionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []types.AuditEvent
	for rows.Next() {
		var e types.AuditEvent
		if err := rows.Scan(&e.ID, &e.ActorUserID, &e.ActorEmail, &e.CustomerID, &e.SubscriptionID, &e.Action, &e.TargetType, &e.TargetID, &e.Metadata, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) CustomerIDForSubscription(ctx context.Context, subscriptionID int64) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT customer_id FROM subscriptions WHERE id=$1`, subscriptionID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

func (s *Store) CustomerIDForDomain(ctx context.Context, domain string) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT customer_id FROM sites WHERE domain=$1`, strings.ToLower(strings.TrimSpace(domain))).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

func (s *Store) CustomerIDForBackup(ctx context.Context, backupID int64) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT customer_id FROM backups WHERE id=$1`, backupID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

func (s *Store) String() string { return fmt.Sprintf("workspace.Store(%p)", s.db) }

// SetupHint returns only a navigation hint for an already authorized site.
// Scope it to its current subscription and stop suggesting native setup after deployment.
func (s *Store) SetupHint(ctx context.Context, siteID, subscriptionID int64) string {
	var hint string
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(NULLIF(metadata->>'source',''),metadata->>'website_type','')
 FROM audit_events WHERE target_type='site' AND target_id=$1 AND action='site.queued' AND subscription_id=$2
 AND NOT EXISTS (SELECT 1 FROM audit_events a WHERE a.target_type='site' AND a.target_id=$1
 AND a.action='native.application.deploy' AND a.metadata->>'success'='true')
 ORDER BY id DESC LIMIT 1`, siteID, subscriptionID).Scan(&hint)
	if err != nil {
		return ""
	}
	return hint
}
