package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/policy"
	"github.com/nakroteck/nakpanel/internal/types"
)

// SiteStatus is the shared allowlist for status and signed webhooks. Never
// serialize dashboard records, diagnostic strings or configuration objects.
type SiteStatus struct {
	subscriptionID, customerID int64
	limits                     SiteLimits
	backupAllowed              bool
	SiteID                     int64             `json:"site_id"`
	Domain                     string            `json:"domain"`
	Mode                       string            `json:"mode"`
	State                      string            `json:"state"`
	Desired                    string            `json:"desired_state"`
	Settings                   string            `json:"settings_state"`
	PHPVersion                 string            `json:"php_version,omitempty"`
	LastSuccessfulCheck        *time.Time        `json:"last_successful_check,omitempty"`
	TLS                        *TLSStatus        `json:"tls,omitempty"`
	Deployment                 *DeploymentStatus `json:"deployment,omitempty"`
	Backup                     *BackupStatus     `json:"backup,omitempty"`
	Mail                       *MailStatus       `json:"mail,omitempty"`
	Tasks                      *TaskStatus       `json:"scheduled_tasks,omitempty"`
}

type TLSStatus struct {
	State         string     `json:"state"`
	ExpiresAt     *time.Time `json:"expires_at,omitempty"`
	AutoRenew     bool       `json:"auto_renew"`
	HTTPSRedirect bool       `json:"https_redirect"`
}

type DeploymentStatus struct {
	ActiveID  int64      `json:"active_id,omitempty"`
	LatestID  int64      `json:"latest_id,omitempty"`
	State     string     `json:"latest_state,omitempty"`
	CreatedAt *time.Time `json:"created_at,omitempty"`
}

type BackupStatus struct {
	ID        int64     `json:"id"`
	State     string    `json:"state"`
	CreatedAt time.Time `json:"created_at"`
	Size      int64     `json:"size_bytes"`
}

type MailStatus struct {
	Enabled          bool   `json:"enabled"`
	Effective        bool   `json:"effective_enabled"`
	State            string `json:"state"`
	Mailboxes        int64  `json:"mailboxes"`
	EnabledMailboxes int64  `json:"enabled_mailboxes"`
	Aliases          int64  `json:"aliases"`
}

type TaskStatus struct {
	Total               int64      `json:"total"`
	Enabled             int64      `json:"enabled"`
	ConfigurationFailed int64      `json:"configuration_failed"`
	Running             int64      `json:"running"`
	LastRunFailed       int64      `json:"last_run_failed"`
	LastRunAt           *time.Time `json:"last_run_at,omitempty"`
}

// Keep authorization and inventory in one statement snapshot. A queued
// webhook cannot rely on the user's role or ownership at configuration time.
func (s *Store) ReadSiteStatus(ctx context.Context, actor auth.SessionUser, id int64) (SiteStatus, error) {
	if s == nil || s.db == nil {
		return SiteStatus{}, errorsNewWorkspaceDB()
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return SiteStatus{}, err
	}
	defer tx.Rollback()
	status, err := readSiteStatus(ctx, tx, actor, id)
	if err != nil {
		return SiteStatus{}, err
	}
	if err = tx.Commit(); err != nil {
		return SiteStatus{}, err
	}
	return status, nil
}

func readSiteStatus(ctx context.Context, q *sql.Tx, actor auth.SessionUser, id int64) (SiteStatus, error) {
	if !actor.Role.Valid() || actor.ID <= 0 || id <= 0 {
		return SiteStatus{}, ErrNotFound
	}
	scope, args, err := subscriptionScope(actor)
	if err != nil {
		return SiteStatus{}, err
	}
	if actor.Role == auth.RoleAdmin {
		args = append(args, actor.ID)
	}
	args = append(args, string(actor.Role), id)
	// This lookup returns at most one site. PostgreSQL can spend more time
	// compiling its lateral aggregates than executing the entire request.
	// Keep the setting local to this read-only transaction and its snapshot.
	if _, err := q.ExecContext(ctx, "SET LOCAL jit = off"); err != nil {
		return SiteStatus{}, fmt.Errorf("configure site status read: %w", err)
	}
	var out SiteStatus
	var tls TLSStatus
	var deployment DeploymentStatus
	var backup BackupStatus
	var mail MailStatus
	var tasks TaskStatus
	var phpAllowed, tlsAllowed, backupsAllowed bool
	var base, subscriptionPatch, sitePatch []byte
	err = q.QueryRowContext(ctx, `SELECT site.id,sub.id,customer.id,site.domain,COALESCE(NULLIF(site.web_mode,''),'php'),site.status,site.desired_status,
 site.settings_status,site.php_version,checks.last_successful_at,
 site.tls_status,site.tls_expires_at,site.tls_auto_renew,site.https_redirect,
 e.allow_php_settings,e.allow_tls,e.allow_backups,e.hosting_policy,so.policy_patch,po.policy_patch,
 COALESCE(active.id,0),COALESCE(latest.id,0),COALESCE(latest.status,''),latest.created_at,
 COALESCE(b.id,0),COALESCE(b.status,''),COALESCE(b.created_at,'epoch'),COALESCE(b.size_bytes,0),
 COALESCE(md.enabled,false),COALESCE(md.effective_enabled,false),COALESCE(md.convergence_status,''),
 mb.total,mb.enabled,(SELECT count(*) FROM mail_aliases WHERE mail_domain_id=md.id),
 tasks.total,tasks.enabled,tasks.failed,tasks.running,tasks.run_failed,tasks.last_run
 FROM sites site JOIN subscriptions sub ON sub.id=site.subscription_id AND sub.customer_id=site.customer_id
 JOIN customers customer ON customer.id=sub.customer_id
 JOIN users viewer ON viewer.id=$1 AND viewer.role=$2 AND NOT viewer.login_disabled
 LEFT JOIN reseller_accounts reseller ON reseller.id=customer.reseller_id
 JOIN subscription_entitlements e ON e.subscription_id=sub.id
 LEFT JOIN subscription_policy_overrides so ON so.subscription_id=sub.id
 LEFT JOIN site_policy_overrides po ON po.site_id=site.id
 LEFT JOIN site_website_checks checks ON checks.site_id=site.id AND checks.domain=site.domain
 LEFT JOIN php_applications app ON app.site_id=site.id AND app.subscription_id=sub.id AND app.hosting_mode='managed'
 LEFT JOIN php_deployments active ON active.id=app.active_deployment_id AND active.application_id=app.id AND active.subscription_id=sub.id
 LEFT JOIN LATERAL (SELECT id,status,created_at FROM php_deployments WHERE application_id=app.id AND subscription_id=sub.id ORDER BY release_number DESC LIMIT 1) latest ON true
 LEFT JOIN LATERAL (SELECT id,status,created_at,size_bytes FROM backups WHERE target_kind='site' AND site_id=site.id AND subscription_id=sub.id AND customer_id=customer.id ORDER BY created_at DESC,id DESC LIMIT 1) b ON true
 LEFT JOIN mail_domains md ON md.site_id=site.id AND md.subscription_id=sub.id AND md.domain=site.domain
 CROSS JOIN LATERAL (SELECT count(*) total,count(*) FILTER (WHERE enabled) enabled FROM mailboxes WHERE mail_domain_id=md.id) mb
 CROSS JOIN LATERAL (
   SELECT count(*) total,count(*) FILTER (WHERE task.enabled) enabled,
   count(*) FILTER (WHERE task.convergence_status='failed') failed,
   count(*) FILTER (WHERE run.status='running') running,
   count(*) FILTER (WHERE run.status IN ('failed','timed_out')) run_failed,max(run.created_at) last_run
   FROM scheduled_tasks task LEFT JOIN LATERAL (
     SELECT status,created_at FROM scheduled_task_runs WHERE task_id=task.id ORDER BY created_at DESC,id DESC LIMIT 1
   ) run ON true WHERE task.site_id=site.id AND task.subscription_id=sub.id
 ) tasks
 WHERE site.id=$3 AND (`+scope+`) AND (viewer.role='admin' OR
 (sub.status='active' AND customer.status='active' AND (customer.reseller_id IS NULL OR
  (reseller.status='active' AND EXISTS (SELECT 1 FROM reseller_subscriptions rs WHERE rs.reseller_id=reseller.id AND rs.status='active')))))`, args...).Scan(
		&out.SiteID, &out.subscriptionID, &out.customerID, &out.Domain, &out.Mode, &out.State, &out.Desired, &out.Settings, &out.PHPVersion, &out.LastSuccessfulCheck,
		&tls.State, &tls.ExpiresAt, &tls.AutoRenew, &tls.HTTPSRedirect,
		&phpAllowed, &tlsAllowed, &backupsAllowed, &base, &subscriptionPatch, &sitePatch,
		&deployment.ActiveID, &deployment.LatestID, &deployment.State, &deployment.CreatedAt,
		&backup.ID, &backup.State, &backup.CreatedAt, &backup.Size,
		&mail.Enabled, &mail.Effective, &mail.State, &mail.Mailboxes, &mail.EnabledMailboxes, &mail.Aliases,
		&tasks.Total, &tasks.Enabled, &tasks.ConfigurationFailed, &tasks.Running, &tasks.LastRunFailed, &tasks.LastRunAt)
	if errors.Is(err, sql.ErrNoRows) {
		return SiteStatus{}, ErrNotFound
	}
	if err != nil {
		return SiteStatus{}, fmt.Errorf("read site status: %w", err)
	}
	var hosting types.HostingPolicy
	if err = json.Unmarshal(base, &hosting); err != nil {
		return SiteStatus{}, err
	}
	inherited, err := policy.Resolve(hosting, subscriptionPatch, nil)
	if err != nil {
		return SiteStatus{}, err
	}
	effective := inherited
	if len(sitePatch) != 0 {
		effective, err = policy.Resolve(inherited, nil, sitePatch)
		if err != nil {
			return SiteStatus{}, err
		}
		if err = policy.ValidateSiteWithin(effective, inherited); err != nil {
			return SiteStatus{}, err
		}
	}
	admin := actor.Role == auth.RoleAdmin
	perm := effective.Permissions
	if out.Mode != "php" || !(admin || phpAllowed && perm.PHPSettings) {
		out.PHPVersion = ""
	}
	if admin || tlsAllowed && perm.TLS {
		out.TLS = &tls
	}
	if out.Mode == "php" && deployment.LatestID > 0 && (admin || phpAllowed && perm.PHPSettings && perm.ManagedPHPDeployments && perm.Git) {
		out.Deployment = &deployment
	}
	out.backupAllowed = admin || backupsAllowed && perm.Backups && effective.Backups.Enabled && effective.Resources.MaxBackups != 0
	if out.backupAllowed && backup.ID > 0 {
		out.Backup = &backup
	}
	if admin || perm.Mail && effective.Mail.Enabled && effective.Resources.MaxMailboxes != 0 {
		if mail.State == "" {
			mail.State = "not_configured"
		}
		out.Mail = &mail
	}
	if admin || perm.ScheduledTasks && effective.Resources.MaxScheduledTasks != 0 {
		out.Tasks = &tasks
	}
	r := effective.Resources
	out.limits = SiteLimits{DiskMB: r.DiskMB, TrafficMB: r.TrafficMB, CPUPercent: r.CPUPercent, MemoryMB: r.MemoryMB, MaxProcesses: r.MaxTasks}
	if out.Mail != nil {
		out.limits.Mailboxes = &r.MaxMailboxes
		out.limits.MailAliases = &r.MaxMailAliases
	}
	if out.Tasks != nil {
		out.limits.ScheduledTasks = &r.MaxScheduledTasks
	}
	if out.backupAllowed {
		out.limits.Backups = &r.MaxBackups
		out.limits.BackupStorageMB = &r.BackupStorageMB
	}
	return out, nil
}
