package quota

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	controlpolicy "github.com/nakroteck/nakpanel/internal/control/policy"
	"github.com/nakroteck/nakpanel/internal/site"
	"github.com/nakroteck/nakpanel/internal/types"
	"github.com/robfig/cron/v3"
)

type AccountServiceStore interface {
	SetSubscriptionPolicy(context.Context, int64, int64, json.RawMessage, bool) error
	SetSitePolicy(context.Context, int64, int64, json.RawMessage) error
	ResetSitePolicy(context.Context, int64, int64, string) error
	UpsertSFTPIdentity(context.Context, int64, int64, types.SFTPIdentityInput) (int64, error)
	DeleteSFTPIdentity(context.Context, int64, int64) error
	UpsertScheduledTask(context.Context, int64, int64, types.ScheduledTaskInput) (int64, error)
	DeleteScheduledTask(context.Context, int64, int64) error
	UpsertMailDomain(context.Context, int64, int64, types.MailDomainInput) (int64, error)
	DeleteMailDomain(context.Context, int64, int64) error
	UpsertMailbox(context.Context, int64, int64, types.MailboxInput) (int64, error)
	DeleteMailbox(context.Context, int64, int64) error
	UpsertMailAlias(context.Context, int64, int64, types.MailAliasInput) (int64, error)
	DeleteMailAlias(context.Context, int64, int64) error
	UpsertProtectedDirectory(context.Context, int64, int64, types.ProtectedDirectoryInput, string) (int64, error)
	DeleteProtectedDirectory(context.Context, int64, int64) error
	UpsertFTPAccount(context.Context, int64, int64, types.FTPAccountInput, string) (int64, error)
	DeleteFTPAccount(context.Context, int64, int64) error
	UpsertGitRepository(context.Context, int64, int64, int64, types.GitRepositoryInput) (int64, error)
	UpsertValkey(context.Context, int64, int64, types.ValkeyInput, string) error
}

// EffectiveSubscriptionPolicy returns the immutable entitlement snapshot plus
// the provider-controlled subscription override. Site-specific values are
// applied separately after a site exists.
func (s *SQLStore) EffectiveSubscriptionPolicy(ctx context.Context, subscriptionID int64) (types.HostingPolicy, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return types.HostingPolicy{}, err
	}
	defer tx.Rollback()
	return EffectiveSubscriptionPolicyTx(ctx, tx, subscriptionID)
}

func EffectiveSubscriptionPolicyTx(ctx context.Context, tx *sql.Tx, subscriptionID int64) (types.HostingPolicy, error) {
	base, patch, err := effectiveSubscriptionPolicyTx(ctx, tx, subscriptionID)
	if err != nil {
		return types.HostingPolicy{}, err
	}
	return controlpolicy.Resolve(base, patch, nil)
}

func (s *SQLStore) EffectiveSitePolicy(ctx context.Context, siteID int64) (types.HostingPolicy, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return types.HostingPolicy{}, err
	}
	defer tx.Rollback()
	return EffectiveSitePolicyTx(ctx, tx, siteID)
}

var (
	protectedUsernameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{1,63}$`)
	bcryptHashRE        = regexp.MustCompile(`^\$2[aby]\$`)
)

func (s *SQLStore) SetSubscriptionPolicy(ctx context.Context, subscriptionID, actorID int64, patch json.RawMessage, unrestricted bool) error {
	if len(patch) == 0 {
		patch = json.RawMessage(`{}`)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = lockActiveSubscriptionTx(ctx, tx, subscriptionID); err != nil {
		return err
	}
	base, _, err := effectiveSubscriptionPolicyTx(ctx, tx, subscriptionID)
	if err != nil {
		return err
	}
	effective, err := controlpolicy.Resolve(base, patch, nil)
	if err != nil {
		return err
	}
	if !unrestricted {
		ceiling, ok, err := resellerPolicyCeilingTx(ctx, tx, subscriptionID)
		if err != nil {
			return err
		}
		if ok {
			if err := controlpolicy.ValidateWithin(effective, ceiling); err != nil {
				return err
			}
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO subscription_policy_overrides(subscription_id,policy_patch,updated_by)
VALUES($1,$2,$3) ON CONFLICT(subscription_id) DO UPDATE SET policy_patch=EXCLUDED.policy_patch,updated_by=EXCLUDED.updated_by,updated_at=now()`, subscriptionID, []byte(patch), nullableInt64(actorID)); err != nil {
		return err
	}
	if err = revokeDisallowedMailTx(ctx, tx, subscriptionID, effective); err != nil {
		return err
	}
	if err = s.markSubscriptionPendingTx(ctx, tx, subscriptionID); err != nil {
		return err
	}
	if err = s.enqueueSubscriptionHostingStateTx(ctx, tx, subscriptionID); err != nil {
		return err
	}
	return tx.Commit()
}

// Revoke directory access in the policy transaction. Granting access still
// requires a mail acknowledgement against the current account revision.
func revokeDisallowedMailTx(ctx context.Context, tx *sql.Tx, subscriptionID int64, policy types.HostingPolicy) error {
	if policy.Permissions.Mail && policy.Mail.Enabled {
		return nil
	}
	_, err := tx.ExecContext(ctx, `UPDATE mail_domains domain SET effective_enabled=false,convergence_status='pending',last_error='',updated_at=now()
WHERE subscription_id=$1 AND NOT EXISTS(SELECT 1 FROM sites site WHERE site.id=domain.site_id AND site.removal_state<>'none')`, subscriptionID)
	return err
}

func (s *SQLStore) SetSitePolicy(ctx context.Context, siteID, actorID int64, patch json.RawMessage) error {
	var scopes map[string]json.RawMessage
	if err := json.Unmarshal(patch, &scopes); err != nil {
		return err
	}
	_, writesPHP := scopes["php"]
	if writesPHP && len(scopes) == 1 {
		return s.changeSitePHPSettings(ctx, types.UpdateSitePHPSettingsReq{SiteID: siteID, ActorUserID: actorID, PolicyPatch: patch}, false)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var subscriptionID int64
	if err = tx.QueryRowContext(ctx, `SELECT subscription_id FROM sites WHERE id=$1`, siteID).Scan(&subscriptionID); err != nil {
		return err
	}
	if err = LockSubscriptionMutationTx(ctx, tx, subscriptionID); err != nil {
		return err
	}
	var lockedSubscriptionID int64
	if err = tx.QueryRowContext(ctx, `SELECT subscription_id FROM sites WHERE id=$1 FOR UPDATE`, siteID).Scan(&lockedSubscriptionID); err != nil {
		return err
	}
	if lockedSubscriptionID != subscriptionID {
		return errors.New("domain ownership changed while acquiring its mutation lock")
	}
	if err = lockActiveSubscriptionTx(ctx, tx, subscriptionID); err != nil {
		return err
	}
	if writesPHP {
		var mode types.PHPHostingMode
		if err := tx.QueryRowContext(ctx, `SELECT hosting_mode FROM php_applications WHERE site_id=$1 AND subscription_id=$2`, siteID, subscriptionID).Scan(&mode); err != nil {
			return err
		}
		if mode == types.PHPHostingModeManaged {
			return errors.New("use PHP settings to change managed application limits separately")
		}
	}
	base, subscriptionPatch, err := effectiveSubscriptionPolicyTx(ctx, tx, subscriptionID)
	if err != nil {
		return err
	}
	subscriptionPolicy, err := controlpolicy.Resolve(base, subscriptionPatch, nil)
	if err != nil {
		return err
	}
	existingPatch, err := sitePolicyPatchTx(ctx, tx, siteID)
	if err != nil {
		return err
	}
	if err = controlpolicy.ValidateSitePatchPermissions(subscriptionPolicy, patch); err != nil {
		return err
	}
	patch, err = mergeSitePolicyPatch(existingPatch, patch)
	if err != nil {
		return err
	}
	effective, err := controlpolicy.Resolve(base, subscriptionPatch, patch)
	if err != nil {
		return err
	}
	if err = controlpolicy.ValidateSiteWithin(effective, subscriptionPolicy); err != nil {
		return fmt.Errorf("site policy exceeds subscription: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO site_policy_overrides(site_id,policy_patch,updated_by)
VALUES($1,$2,$3) ON CONFLICT(site_id) DO UPDATE SET policy_patch=EXCLUDED.policy_patch,updated_by=EXCLUDED.updated_by,updated_at=now()`, siteID, []byte(patch), nullableInt64(actorID)); err != nil {
		return err
	}
	if err = s.markSubscriptionPendingTx(ctx, tx, subscriptionID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE sites SET settings_status='pending',settings_error='',updated_at=now() WHERE id=$1`, siteID); err != nil {
		return err
	}
	if err = s.enqueueSubscriptionHostingStateTx(ctx, tx, subscriptionID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLStore) ResetSitePolicy(ctx context.Context, siteID, actorID int64, scope string) error {
	scope = strings.ToLower(strings.TrimSpace(scope))
	if scope == "php" {
		return s.changeSitePHPSettings(ctx, types.UpdateSitePHPSettingsReq{SiteID: siteID, ActorUserID: actorID}, true)
	}
	if scope != "web" && scope != "logs" && scope != "all" {
		return errors.New("reset scope must be web, php, logs, or all")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var subscriptionID int64
	if err = tx.QueryRowContext(ctx, `SELECT subscription_id FROM sites WHERE id=$1`, siteID).Scan(&subscriptionID); err != nil {
		return err
	}
	if err = LockSubscriptionMutationTx(ctx, tx, subscriptionID); err != nil {
		return err
	}
	if err = tx.QueryRowContext(ctx, `SELECT subscription_id FROM sites WHERE id=$1 FOR UPDATE`, siteID).Scan(&subscriptionID); err != nil {
		return err
	}
	if err = lockActiveSubscriptionTx(ctx, tx, subscriptionID); err != nil {
		return err
	}
	patch, err := sitePolicyPatchTx(ctx, tx, siteID)
	if err != nil {
		return err
	}
	if scope == "all" {
		patch = json.RawMessage(`{}`)
	} else {
		patch, err = removeSitePolicyScope(patch, scope)
		if err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO site_policy_overrides(site_id,policy_patch,updated_by)
VALUES($1,$2,$3) ON CONFLICT(site_id) DO UPDATE SET policy_patch=EXCLUDED.policy_patch,updated_by=EXCLUDED.updated_by,updated_at=now()`, siteID, []byte(patch), nullableInt64(actorID)); err != nil {
		return err
	}
	if err = s.markSubscriptionPendingTx(ctx, tx, subscriptionID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE sites SET settings_status='pending',settings_error='',updated_at=now() WHERE id=$1`, siteID); err != nil {
		return err
	}
	if err = s.enqueueSubscriptionHostingStateTx(ctx, tx, subscriptionID); err != nil {
		return err
	}
	return tx.Commit()
}

func sitePolicyPatchTx(ctx context.Context, tx *sql.Tx, siteID int64) (json.RawMessage, error) {
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(policy_patch,'{}'::jsonb) FROM site_policy_overrides WHERE site_id=$1`, siteID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return json.RawMessage(`{}`), nil
	}
	return json.RawMessage(raw), err
}

func mergeSitePolicyPatch(existing, incoming json.RawMessage) (json.RawMessage, error) {
	var current, update map[string]json.RawMessage
	if len(existing) == 0 {
		existing = json.RawMessage(`{}`)
	}
	if len(incoming) == 0 {
		incoming = json.RawMessage(`{}`)
	}
	if err := json.Unmarshal(existing, &current); err != nil {
		return nil, fmt.Errorf("decode current site policy: %w", err)
	}
	if err := json.Unmarshal(incoming, &update); err != nil {
		return nil, fmt.Errorf("decode site policy update: %w", err)
	}
	if current == nil {
		current = make(map[string]json.RawMessage)
	}
	for key, value := range update {
		current[key] = value
	}
	encoded, err := json.Marshal(current)
	return json.RawMessage(encoded), err
}

func removeSitePolicyScope(existing json.RawMessage, scope string) (json.RawMessage, error) {
	var patch map[string]json.RawMessage
	if len(existing) == 0 {
		existing = json.RawMessage(`{}`)
	}
	if err := json.Unmarshal(existing, &patch); err != nil {
		return nil, fmt.Errorf("decode current site policy: %w", err)
	}
	delete(patch, scope)
	encoded, err := json.Marshal(patch)
	return json.RawMessage(encoded), err
}

func effectiveSubscriptionPolicyTx(ctx context.Context, tx *sql.Tx, subscriptionID int64) (types.HostingPolicy, json.RawMessage, error) {
	entitlements, err := readSubscriptionEntitlementsTx(ctx, tx, subscriptionID)
	if err != nil {
		return types.HostingPolicy{}, nil, err
	}
	base := controlpolicy.DefaultFromEntitlements(entitlements)
	var stored, patch []byte
	if err = tx.QueryRowContext(ctx, `SELECT e.hosting_policy,COALESCE(o.policy_patch,'{}'::jsonb)
FROM subscription_entitlements e LEFT JOIN subscription_policy_overrides o ON o.subscription_id=e.subscription_id
WHERE e.subscription_id=$1`, subscriptionID).Scan(&stored, &patch); err != nil {
		return types.HostingPolicy{}, nil, err
	}
	if hasConfiguredPolicy(stored) {
		if err := json.Unmarshal(stored, &base); err != nil {
			return types.HostingPolicy{}, nil, err
		}
	}
	return base, patch, nil
}

// EffectiveSitePolicyTx resolves the immutable entitlement snapshot,
// subscription override, and domain override in the caller's transaction.
func EffectiveSitePolicyTx(ctx context.Context, tx *sql.Tx, siteID int64) (types.HostingPolicy, error) {
	var subscriptionID int64
	var sitePatch []byte
	var delivery types.WebDelivery
	if err := tx.QueryRowContext(ctx, `SELECT site.subscription_id,COALESCE(override.policy_patch,'{}'::jsonb),site.web_mode,site.web_target
FROM sites site LEFT JOIN site_policy_overrides override ON override.site_id=site.id
WHERE site.id=$1`, siteID).Scan(&subscriptionID, &sitePatch, &delivery.Mode, &delivery.Target); err != nil {
		return types.HostingPolicy{}, err
	}
	base, subscriptionPatch, err := effectiveSubscriptionPolicyTx(ctx, tx, subscriptionID)
	if err != nil {
		return types.HostingPolicy{}, err
	}
	effective, err := controlpolicy.Resolve(base, subscriptionPatch, sitePatch)
	if err != nil {
		return types.HostingPolicy{}, err
	}
	effective.Delivery = delivery
	return effective, nil
}

func EffectiveSiteResourceLimitsTx(ctx context.Context, tx *sql.Tx, siteID int64) (types.SiteResourceLimits, error) {
	effective, err := EffectiveSitePolicyTx(ctx, tx, siteID)
	if err != nil {
		return types.SiteResourceLimits{}, err
	}
	return SiteResourceLimitsFromPolicy(effective), nil
}

func IsSharedSiteDocumentRoot(username, domain, documentRoot string) bool {
	want := filepath.Join("/home", username, "domains", domain, "public_html")
	return filepath.Clean(documentRoot) == want
}

func SiteResourceLimitsFromPolicy(value types.HostingPolicy) types.SiteResourceLimits {
	return types.SiteResourceLimits{
		Delivery: value.Delivery, DiskQuotaMB: value.Resources.DiskMB, PHPFPMMaxChildren: value.PHP.FPMMaxChildren,
		PHPMemoryMB: value.PHP.MemoryLimitMB, PHPFPMMaxRequests: value.PHP.FPMMaxRequests,
		PHPMaxExecutionSeconds: value.PHP.MaxExecutionSeconds, PHPMaxInputSeconds: value.PHP.MaxInputSeconds,
		PHPPostMaxMB: value.PHP.PostMaxMB, PHPUploadMaxMB: value.PHP.UploadMaxMB,
		PHPDisplayErrors: value.PHP.DisplayErrors, PHPLogErrors: value.PHP.LogErrors,
		PHPAllowURLFOpen: value.PHP.AllowURLFOpen, PHPExecEnabled: value.PHP.ExecEnabled,
		RequestRatePerSecond: value.Web.RequestRatePerSecond, RequestBurst: value.Web.RequestBurst,
		MaxConnections: value.Web.MaxConnections, StaticCache: value.Web.StaticCache,
		FastCGIMicrocache: value.Web.FastCGIMicrocache, RequestBodyLimitMB: value.Web.RequestBodyLimitMB,
		Compression: value.Web.Compression, CacheTTLSeconds: value.Web.CacheTTLSeconds,
		ConnectTimeoutSeconds: value.Web.ConnectTimeoutSecs, ReadTimeoutSeconds: value.Web.ReadTimeoutSecs,
		SecurityHeaderPreset: value.Web.SecurityHeaderPreset, RequestFilter: value.Web.RequestFilter, IndexFiles: value.Web.IndexFiles,
		PreferredDomain: value.Web.PreferredDomain, AllowedCIDRs: strings.Join(value.Web.AllowedCIDRs, ","),
		ErrorDocument404: value.Web.ErrorDocument404, ErrorDocument50X: value.Web.ErrorDocument50X,
		PHPFPMMode: value.PHP.FPMMode, PHPFPMIdleTimeoutSecs: value.PHP.FPMIdleTimeoutSecs,
		PHPRequestTerminateSecs: value.PHP.RequestTerminateSecs,
		PHPOPcacheEnabled:       value.PHP.OPcacheEnabled, PHPOPcacheMemoryMB: value.PHP.OPcacheMemoryMB,
	}
}

func resellerPolicyCeilingTx(ctx context.Context, tx *sql.Tx, subscriptionID int64) (types.HostingPolicy, bool, error) {
	var raw []byte
	var legacy types.ResellerPlan
	err := tx.QueryRowContext(ctx, `SELECT rp.hosting_policy FROM subscriptions sub
JOIN customers customer ON customer.id=sub.customer_id
JOIN reseller_subscriptions rs ON rs.reseller_id=customer.reseller_id AND rs.status='active'
JOIN reseller_plans rp ON rp.id=rs.reseller_plan_id
WHERE sub.id=$1`, subscriptionID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return types.HostingPolicy{}, false, nil
	}
	if err != nil {
		return types.HostingPolicy{}, false, err
	}
	var ceiling types.HostingPolicy
	if hasConfiguredPolicy(raw) {
		if err := json.Unmarshal(raw, &ceiling); err != nil {
			return types.HostingPolicy{}, false, err
		}
	} else if err := tx.QueryRowContext(ctx, `SELECT rp.disk_mb,rp.max_sites,rp.max_subdomains,rp.max_domain_aliases,
rp.max_databases,rp.bandwidth_mb,rp.max_mailboxes,rp.max_ftp_accounts,rp.max_backups,rp.backup_storage_mb,
rp.allow_ssh,rp.allow_dns,rp.allow_tls,rp.allow_backups,rp.allow_php_settings
FROM subscriptions sub
JOIN customers customer ON customer.id=sub.customer_id
JOIN reseller_subscriptions allocation ON allocation.reseller_id=customer.reseller_id AND allocation.status='active'
JOIN reseller_plans rp ON rp.id=allocation.reseller_plan_id
WHERE sub.id=$1`, subscriptionID).Scan(
		&legacy.DiskMB, &legacy.MaxSites, &legacy.MaxSubdomains, &legacy.MaxDomainAliases,
		&legacy.MaxDatabases, &legacy.BandwidthMB, &legacy.MaxMailboxes, &legacy.MaxFTPAccounts,
		&legacy.MaxBackups, &legacy.BackupStorageMB, &legacy.AllowSSH, &legacy.AllowDNS,
		&legacy.AllowTLS, &legacy.AllowBackups, &legacy.AllowPHPSettings,
	); err != nil {
		return types.HostingPolicy{}, false, err
	} else {
		ceiling = resellerHostingPolicyFromLegacy(legacy)
	}
	return ceiling, true, controlpolicy.Validate(ceiling)
}

func (s *SQLStore) markSubscriptionPendingTx(ctx context.Context, tx *sql.Tx, subscriptionID int64) error {
	_, err := EnqueueSubscriptionConvergenceTx(ctx, tx, s.river, subscriptionID)
	return err
}

func (s *SQLStore) UpsertSFTPIdentity(ctx context.Context, subscriptionID, actorID int64, input types.SFTPIdentityInput) (int64, error) {
	name := strings.TrimSpace(input.Name)
	key := strings.TrimSpace(input.PublicKey)
	root := filepath.Clean(strings.TrimSpace(input.RelativeRoot))
	if root == "" {
		root = "."
	}
	if name == "" || strings.ContainsAny(name+key, "\r\n") || !(strings.HasPrefix(key, "ssh-ed25519 ") || strings.HasPrefix(key, "ssh-rsa ") || strings.HasPrefix(key, "ecdsa-sha2-")) {
		return 0, errors.New("valid SFTP name and public key are required")
	}
	if err := site.ValidateSFTPRelativeRoot(root); err != nil {
		return 0, err
	}
	return s.upsertAccountService(ctx, subscriptionID, func(tx *sql.Tx, policy types.HostingPolicy) (int64, error) {
		if !policy.Permissions.SFTP {
			return 0, errors.New("SFTP is disabled by the subscription policy")
		}
		if input.ID == 0 {
			if err := enforceServiceCountTx(ctx, tx, `sftp_access_identities`, subscriptionID, policy.Resources.MaxSFTPIdentities); err != nil {
				return 0, err
			}
		}
		var id int64
		err := tx.QueryRowContext(ctx, `INSERT INTO sftp_access_identities(id,subscription_id,name,public_key,relative_root,enabled)
VALUES(CASE WHEN $1=0 THEN nextval('sftp_access_identities_id_seq') ELSE $1 END,$2,$3,$4,$5,$6)
ON CONFLICT(id) DO UPDATE SET name=EXCLUDED.name,public_key=EXCLUDED.public_key,relative_root=EXCLUDED.relative_root,enabled=EXCLUDED.enabled,updated_at=now()
WHERE sftp_access_identities.subscription_id=EXCLUDED.subscription_id RETURNING id`, input.ID, subscriptionID, name, key, root, input.Enabled).Scan(&id)
		return id, err
	})
}

func (s *SQLStore) UpsertScheduledTask(ctx context.Context, subscriptionID, actorID int64, input types.ScheduledTaskInput) (int64, error) {
	if input.SiteID <= 0 {
		return 0, errors.New("a hosted domain is required for a scheduled task")
	}
	if _, err := cron.ParseStandard(strings.TrimSpace(input.Schedule)); err != nil {
		return 0, fmt.Errorf("invalid schedule: %w", err)
	}
	cronParts := strings.Fields(input.Schedule)
	if len(cronParts) != 5 || strings.ContainsAny(input.Schedule, "/?") || (cronParts[2] != "*" && cronParts[4] != "*") {
		return 0, errors.New("schedule must use fixed/list/range fields and cannot restrict both day-of-month and weekday")
	}
	if input.TimeoutSeconds == 0 {
		input.TimeoutSeconds = 300
	}
	if input.Kind == "" {
		input.Kind = "command"
	}
	if input.Timezone == "" {
		input.Timezone = "UTC"
	}
	if input.Kind != "command" && input.Kind != "url" && input.Kind != "php" {
		return 0, errors.New("invalid scheduled task kind")
	}
	if input.Kind == "command" && strings.TrimSpace(input.Command) == "" {
		return 0, errors.New("a command is required")
	}
	if input.Kind == "url" {
		parsed, parseErr := url.ParseRequestURI(input.URL)
		if parseErr != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return 0, errors.New("a valid HTTP or HTTPS URL is required")
		}
	}
	script := filepath.Clean(strings.TrimSpace(input.Script))
	if input.Kind == "php" && (script == "." || filepath.IsAbs(script) || script == ".." || strings.HasPrefix(script, ".."+string(filepath.Separator))) {
		return 0, errors.New("a site-relative PHP script is required")
	}
	working := filepath.Clean(strings.TrimSpace(input.WorkingDirectory))
	if filepath.IsAbs(working) || working == ".." || strings.HasPrefix(working, ".."+string(filepath.Separator)) {
		return 0, errors.New("a site-relative working directory is required")
	}
	if strings.TrimSpace(input.Name) == "" || strings.ContainsAny(input.Name+input.Command+input.URL+input.Script+input.WorkingDirectory+input.Timezone, "\x00\r\n") || input.TimeoutSeconds < 1 || input.TimeoutSeconds > 86400 {
		return 0, errors.New("invalid scheduled task")
	}
	return s.upsertAccountService(ctx, subscriptionID, func(tx *sql.Tx, policy types.HostingPolicy) (int64, error) {
		if !policy.Permissions.ScheduledTasks {
			return 0, errors.New("scheduled tasks are disabled by the subscription policy")
		}
		if err := ensureSiteBelongsTx(ctx, tx, subscriptionID, input.SiteID); err != nil {
			return 0, err
		}
		if input.ID == 0 {
			if err := enforceServiceCountTx(ctx, tx, `scheduled_tasks`, subscriptionID, policy.Resources.MaxScheduledTasks); err != nil {
				return 0, err
			}
		}
		var id int64
		err := tx.QueryRowContext(ctx, `INSERT INTO scheduled_tasks(id,subscription_id,site_id,name,schedule,command,working_directory,timeout_seconds,enabled,kind,url,script_path,timezone)
VALUES(CASE WHEN $1=0 THEN nextval('scheduled_tasks_id_seq') ELSE $1 END,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
ON CONFLICT(id) DO UPDATE SET site_id=EXCLUDED.site_id,name=EXCLUDED.name,schedule=EXCLUDED.schedule,command=EXCLUDED.command,working_directory=EXCLUDED.working_directory,timeout_seconds=EXCLUDED.timeout_seconds,enabled=EXCLUDED.enabled,kind=EXCLUDED.kind,url=EXCLUDED.url,script_path=EXCLUDED.script_path,timezone=EXCLUDED.timezone,convergence_status='pending',last_error='',updated_at=now()
WHERE scheduled_tasks.subscription_id=EXCLUDED.subscription_id RETURNING id`, input.ID, subscriptionID, input.SiteID, strings.TrimSpace(input.Name), strings.TrimSpace(input.Schedule), input.Command, working, input.TimeoutSeconds, input.Enabled, input.Kind, strings.TrimSpace(input.URL), script, input.Timezone).Scan(&id)
		return id, err
	})
}

func (s *SQLStore) UpsertMailDomain(ctx context.Context, subscriptionID, actorID int64, input types.MailDomainInput) (int64, error) {
	input.Domain = site.NormalizeDomain(input.Domain)
	if (input.SiteID == 0 && site.ValidateDomain(input.Domain) != nil) || (input.DMARCPolicy != "none" && input.DMARCPolicy != "quarantine" && input.DMARCPolicy != "reject") {
		return 0, errors.New("invalid mail domain settings")
	}
	return s.upsertAccountService(ctx, subscriptionID, func(tx *sql.Tx, policy types.HostingPolicy) (int64, error) {
		if !policy.Permissions.Mail || !policy.Mail.Enabled {
			return 0, errors.New("mail is disabled by the subscription policy")
		}
		// Both panelctl (name) and the dashboard (ID) must bind the same
		// hosted site. An explicit subscription never grants a domain by name.
		if err := tx.QueryRowContext(ctx, `SELECT site.id,site.domain FROM sites site
WHERE site.subscription_id=$1 AND site.removal_state='none'
AND (site.id=$2 OR ($2::bigint=0 AND lower(site.domain)=$3))
AND (site.status='active' OR EXISTS(SELECT 1 FROM mail_domains domain WHERE domain.site_id=site.id AND domain.subscription_id=site.subscription_id))
FOR SHARE OF site`, subscriptionID, input.SiteID, input.Domain).Scan(&input.SiteID, &input.Domain); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return 0, errors.New("active domain does not belong to the subscription")
			}
			return 0, err
		}
		// A repeated enable uses the same mail identity. An explicit edit may
		// change settings, but must never move mailboxes to another hosted site.
		var existingID int64
		var existingSite sql.NullInt64
		var existingDomain string
		err := tx.QueryRowContext(ctx, `SELECT id,site_id,domain FROM mail_domains
WHERE subscription_id=$1 AND (($2::bigint=0 AND domain=$3) OR id=$2)
FOR UPDATE`, subscriptionID, input.ID, input.Domain).Scan(&existingID, &existingSite, &existingDomain)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
		if errors.Is(err, sql.ErrNoRows) {
			if input.ID != 0 {
				return 0, errors.New("mail domain does not belong to the hosted site")
			}
		} else {
			if existingSite.Int64 != input.SiteID || existingDomain != input.Domain {
				return 0, errors.New("mail domain does not belong to the hosted site")
			}
			input.ID = existingID
		}
		var id int64
		err = tx.QueryRowContext(ctx, `INSERT INTO mail_domains(id,subscription_id,site_id,domain,enabled,dkim_enabled,dmarc_policy,catch_all)
VALUES(CASE WHEN $1=0 THEN nextval('mail_domains_id_seq') ELSE $1 END,$2,$3,$4,$5,$6,$7,$8)
ON CONFLICT(id) DO UPDATE SET site_id=EXCLUDED.site_id,domain=EXCLUDED.domain,enabled=EXCLUDED.enabled,effective_enabled=CASE WHEN NOT EXCLUDED.enabled THEN false ELSE mail_domains.effective_enabled END,dkim_enabled=EXCLUDED.dkim_enabled,dmarc_policy=EXCLUDED.dmarc_policy,catch_all=EXCLUDED.catch_all,delete_requested=false,convergence_status='pending',last_error='',updated_at=now()
WHERE mail_domains.subscription_id=EXCLUDED.subscription_id RETURNING id`, input.ID, subscriptionID, input.SiteID, input.Domain, input.Enabled, input.DKIM, input.DMARCPolicy, strings.TrimSpace(input.CatchAll)).Scan(&id)
		return id, err
	})
}

func (s *SQLStore) UpsertProtectedDirectory(ctx context.Context, subscriptionID, actorID int64, input types.ProtectedDirectoryInput, passwordHash string) (int64, error) {
	relativePath := path.Clean(strings.TrimSpace(strings.TrimPrefix(input.Path, "/")))
	input.Realm = strings.TrimSpace(input.Realm)
	input.Username = strings.TrimSpace(input.Username)
	if relativePath == "." || relativePath == ".." || strings.HasPrefix(relativePath, "../") ||
		strings.ContainsAny(relativePath+input.Realm+input.Username, "\x00\r\n") ||
		input.Realm == "" || len(input.Realm) > 128 || !protectedUsernameRE.MatchString(input.Username) ||
		(passwordHash != "" && !bcryptHashRE.MatchString(passwordHash)) {
		return 0, errors.New("valid protected path, realm, username, and password are required")
	}
	return s.upsertAccountService(ctx, subscriptionID, func(tx *sql.Tx, policy types.HostingPolicy) (int64, error) {
		if !policy.Permissions.Hosting {
			return 0, errors.New("hosting is disabled by the subscription policy")
		}
		if err := ensureSiteBelongsTx(ctx, tx, subscriptionID, input.SiteID); err != nil {
			return 0, err
		}
		if input.ID == 0 && passwordHash == "" {
			return 0, errors.New("a password is required for a new protected directory")
		}
		var id int64
		err := tx.QueryRowContext(ctx, `INSERT INTO protected_directories(id,site_id,relative_path,realm,username,password_hash,enabled)
VALUES(CASE WHEN $1=0 THEN nextval('protected_directories_id_seq') ELSE $1 END,$2,$3,$4,$5,$6,$7)
ON CONFLICT(id) DO UPDATE SET relative_path=EXCLUDED.relative_path,realm=EXCLUDED.realm,username=EXCLUDED.username,
password_hash=CASE WHEN EXCLUDED.password_hash='' THEN protected_directories.password_hash ELSE EXCLUDED.password_hash END,
enabled=EXCLUDED.enabled,updated_at=now()
WHERE protected_directories.site_id=EXCLUDED.site_id
RETURNING id`, input.ID, input.SiteID, relativePath, input.Realm, input.Username, passwordHash, input.Enabled).Scan(&id)
		return id, err
	})
}

func (s *SQLStore) DeleteProtectedDirectory(ctx context.Context, subscriptionID, id int64) error {
	return s.deleteAccountService(ctx, subscriptionID, `DELETE FROM protected_directories item
USING sites site WHERE item.id=$1 AND item.site_id=site.id AND site.subscription_id=$2`, id)
}

func ensureSiteBelongsTx(ctx context.Context, tx *sql.Tx, subscriptionID, siteID int64) error {
	if siteID == 0 {
		return nil
	}
	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sites WHERE id=$1 AND subscription_id=$2)`, siteID, subscriptionID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return errors.New("domain does not belong to the subscription")
	}
	return nil
}

func (s *SQLStore) upsertAccountService(ctx context.Context, subscriptionID int64, fn func(*sql.Tx, types.HostingPolicy) (int64, error)) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if err := lockActiveSubscriptionTx(ctx, tx, subscriptionID); err != nil {
		return 0, err
	}
	base, patch, err := effectiveSubscriptionPolicyTx(ctx, tx, subscriptionID)
	if err != nil {
		return 0, err
	}
	effective, err := controlpolicy.Resolve(base, patch, nil)
	if err != nil {
		return 0, err
	}
	id, err := fn(tx, effective)
	if err != nil {
		return 0, err
	}
	if err := s.markSubscriptionPendingTx(ctx, tx, subscriptionID); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

func enforceServiceCountTx(ctx context.Context, tx *sql.Tx, table string, subscriptionID int64, limit int) error {
	if limit == -1 {
		return nil
	}
	if limit == 0 {
		return ErrExceeded
	}
	allowed := map[string]bool{"ftp_accounts": true, "sftp_access_identities": true, "scheduled_tasks": true}
	if !allowed[table] {
		return errors.New("unsupported service count")
	}
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table+` WHERE subscription_id=$1`, subscriptionID).Scan(&count); err != nil {
		return err
	}
	if count >= limit {
		return ErrExceeded
	}
	return nil
}

func (s *SQLStore) DeleteSFTPIdentity(ctx context.Context, subscriptionID, id int64) error {
	return s.deleteAccountService(ctx, subscriptionID, `DELETE FROM sftp_access_identities WHERE id=$1 AND subscription_id=$2`, id)
}
func (s *SQLStore) DeleteScheduledTask(ctx context.Context, subscriptionID, id int64) error {
	return s.deleteAccountService(ctx, subscriptionID, `DELETE FROM scheduled_tasks WHERE id=$1 AND subscription_id=$2`, id)
}
func (s *SQLStore) DeleteMailDomain(ctx context.Context, subscriptionID, id int64) error {
	return s.deleteAccountService(ctx, subscriptionID, `UPDATE mail_domains SET enabled=false,delete_requested=true,convergence_status='pending',updated_at=now() WHERE id=$1 AND subscription_id=$2`, id)
}
func (s *SQLStore) deleteAccountService(ctx context.Context, subscriptionID int64, query string, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := lockActiveSubscriptionTx(ctx, tx, subscriptionID); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, query, id, subscriptionID)
	if err != nil {
		return err
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return sql.ErrNoRows
	}
	if err := s.markSubscriptionPendingTx(ctx, tx, subscriptionID); err != nil {
		return err
	}
	return tx.Commit()
}

func lockActiveSubscriptionTx(ctx context.Context, tx *sql.Tx, subscriptionID int64) error {
	if err := LockSubscriptionMutationTx(ctx, tx, subscriptionID); err != nil {
		return err
	}
	var subscriptionStatus, customerStatus string
	var resellerID sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT subscription.status,customer.status,customer.reseller_id
FROM subscriptions subscription
JOIN customers customer ON customer.id=subscription.customer_id
JOIN subscription_entitlements entitlement ON entitlement.subscription_id=subscription.id
WHERE subscription.id=$1
FOR UPDATE OF subscription,customer,entitlement`, subscriptionID).Scan(
		&subscriptionStatus, &customerStatus, &resellerID,
	); err != nil {
		return err
	}
	if subscriptionStatus != "active" || customerStatus != "active" {
		return errors.New("the customer or subscription is suspended")
	}
	if !resellerID.Valid {
		return nil
	}
	var resellerStatus string
	if err := tx.QueryRowContext(ctx, `SELECT reseller.status
FROM reseller_accounts reseller
JOIN reseller_subscriptions allocation ON allocation.reseller_id=reseller.id AND allocation.status='active'
WHERE reseller.id=$1
FOR UPDATE OF reseller,allocation`, resellerID.Int64).Scan(&resellerStatus); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("the owning reseller is suspended or has no active allocation")
		}
		return err
	}
	if resellerStatus != "active" {
		return errors.New("the owning reseller is suspended")
	}
	return nil
}
