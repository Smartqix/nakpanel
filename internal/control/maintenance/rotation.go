package maintenance

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	controlquota "github.com/nakroteck/nakpanel/internal/control/quota"
	"github.com/nakroteck/nakpanel/internal/types"
)

const rotationEnabled = `SELECT desired_revision FROM server_settings WHERE category='website_rotation'
 AND convergence_status='applied' AND desired_revision=applied_revision AND applied='{"enabled":true}'::jsonb`

// The maintenance sweep expires old scheduled points. Immediately before a
// scheduled run, reserve one slot and the previous full archive's byte size.
// Neither path authorizes deletion of a manual backup.
func (s *Service) rotateBackups(ctx context.Context, subscription, requestSite int64) error {
	rows, err := s.db.QueryContext(ctx, `SELECT b.id,b.site_id,b.subscription_id FROM backups b
 JOIN subscription_entitlements e ON e.subscription_id=b.subscription_id
 WHERE EXISTS(`+rotationEnabled+`) AND b.status='active' AND b.scheduled_for IS NOT NULL AND b.completed_at IS NOT NULL AND b.site_id IS NOT NULL
 AND e.allow_backups AND e.backup_retention_days>0 AND NOT nakpanel_subscription_ending(b.subscription_id)
 AND (($1::bigint=0 AND EXTRACT(EPOCH FROM (now()-b.completed_at))>=86400::bigint*e.backup_retention_days)
 OR ($1<>0 AND b.subscription_id=$1))
 AND EXISTS(SELECT 1 FROM backups newer WHERE newer.site_id=b.site_id AND newer.subscription_id=b.subscription_id AND newer.scheduled_for IS NOT NULL AND newer.status='active' AND newer.completed_at>b.completed_at)
 ORDER BY b.completed_at,b.id`, subscription)
	if err != nil {
		return err
	}
	type point struct{ id, site, sub int64 }
	var points []point
	for rows.Next() {
		var p point
		if err = rows.Scan(&p.id, &p.site, &p.sub); err != nil {
			rows.Close()
			return err
		}
		points = append(points, p)
	}
	err = rows.Err()
	rows.Close()
	if err != nil || len(points) == 0 {
		return err
	}
	actor, err := s.schedulerID(ctx)
	if err != nil {
		return err
	}
	var failures error
	for _, p := range points {
		done, err := s.rotatePoint(ctx, actor, p.sub, p.site, p.id, requestSite)
		if err != nil {
			failures = errors.Join(failures, fmt.Errorf("rotate scheduled backup %d: %w", p.id, err))
		}
		if done || ctx.Err() != nil {
			break
		}
	}
	return failures
}

func scheduledBackupsAllowed(policy types.HostingPolicy) bool {
	return policy.Permissions.Backups && policy.Backups.Enabled && policy.Backups.Schedule != "manual" && policy.Backups.Schedule != "disabled"
}

type rotationReader interface {
	ReadBackupChunk(context.Context, types.ReadBackupChunkReq) (types.ReadBackupChunkResult, error)
}

// Revalidate ownership, references, the applied setting and the replacement
// under the same subscription fence as manual removals and restore requests.
func (s *Service) rotatePoint(ctx context.Context, actor, sub, site, id, requestSite int64) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	// Full-server snapshots take the exclusive side of this gate.
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock_shared(hashtextextended('nakpanel:server-snapshot',0))"); err != nil {
		return false, err
	}
	if err = controlquota.LockSubscriptionMutationTx(ctx, tx, sub); err != nil {
		if errors.Is(err, controlquota.ErrSubscriptionTerminating) {
			return false, nil
		}
		return false, err
	}
	var revision int64
	if err = tx.QueryRowContext(ctx, rotationEnabled+" FOR SHARE").Scan(&revision); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return true, nil
		}
		return false, err
	}
	var days int
	var path, domain string
	var customer int64
	var expired bool
	err = tx.QueryRowContext(ctx, `SELECT b.archive_path,b.target_name,b.customer_id,e.backup_retention_days,
 EXTRACT(EPOCH FROM (now()-b.completed_at))>=86400::bigint*e.backup_retention_days
 FROM backups b JOIN sites s ON s.id=b.site_id AND s.subscription_id=b.subscription_id AND s.customer_id=b.customer_id AND s.owner_user_id=b.owner_user_id AND s.domain=b.target_name
 JOIN subscriptions sub ON sub.id=s.subscription_id AND sub.customer_id=b.customer_id
 JOIN customers c ON c.id=b.customer_id JOIN subscription_entitlements e ON e.subscription_id=sub.id
 WHERE b.id=$1 AND b.subscription_id=$2 AND b.site_id=$3 AND b.status='active' AND b.target_kind='site' AND b.scheduled_for IS NOT NULL AND b.completed_at IS NOT NULL
 AND s.status='active' AND s.desired_status='active' AND s.removal_state='none' AND sub.status='active' AND c.status='active'
 AND (c.reseller_id IS NULL OR EXISTS(SELECT 1 FROM reseller_accounts r JOIN reseller_subscriptions rs ON rs.reseller_id=r.id WHERE r.id=c.reseller_id AND r.status='active' AND rs.status='active'))
 AND e.allow_backups AND e.backup_retention_days>0 AND e.max_backups<>0 AND e.backup_storage_mb<>0
 FOR UPDATE OF b,s,sub,c,e`, id, sub, site).Scan(&path, &domain, &customer, &days, &expired)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	reason := "retention"
	if requestSite != 0 {
		// Recheck the requesting site too when freeing a slot from a sibling.
		requestPolicy, err := controlquota.EffectiveSitePolicyTx(ctx, tx, requestSite)
		if err != nil || !scheduledBackupsAllowed(requestPolicy) {
			return true, err
		}
		var needs bool
		err = tx.QueryRowContext(ctx, `SELECT
 (e.overuse_policy='block' AND e.max_backups>0 AND used.n>=e.max_backups)
 OR (e.backup_storage_mb>0 AND used.bytes+estimate.bytes>e.backup_storage_mb::bigint*1048576)
 FROM subscription_entitlements e JOIN sites s ON s.subscription_id=e.subscription_id
 CROSS JOIN LATERAL (SELECT count(*) FILTER(WHERE status<>'failed') n,coalesce(sum(size_bytes),0) bytes FROM backups WHERE subscription_id=e.subscription_id) used
 CROSS JOIN LATERAL (SELECT coalesce((SELECT size_bytes FROM backups WHERE site_id=s.id AND subscription_id=e.subscription_id AND status='active' ORDER BY completed_at DESC NULLS LAST,id DESC LIMIT 1),1) bytes) estimate
 WHERE e.subscription_id=$1 AND s.id=$2 AND s.status='active' AND s.desired_status='active' AND s.removal_state='none'
 AND (e.backup_storage_mb<0 OR estimate.bytes<=e.backup_storage_mb::bigint*1048576)
 AND NOT EXISTS(SELECT 1 FROM backups WHERE site_id=s.id AND (scheduled_for=current_date OR status='pending' OR (status='active' AND created_at>=current_date)))`, sub, requestSite).Scan(&needs)
		if errors.Is(err, sql.ErrNoRows) {
			return true, nil
		}
		if err != nil || !needs {
			return true, err
		}
		reason = "capacity"
	} else if !expired {
		return false, nil
	}
	if !strings.HasPrefix(filepath.Base(path), domain+"-") || !strings.HasSuffix(path, ".tar.gz") || filepath.Clean(path) != path {
		return false, nil
	}
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('backup-archive:'||$1,0))`, path); err != nil {
		return false, err
	}
	var protected bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM backups WHERE archive_path=$2 AND id<>$1)
 OR EXISTS(SELECT 1 FROM wordpress_operations WHERE backup_id=$1)
 OR EXISTS(SELECT 1 FROM staging_operations WHERE backup_id=$1)
 OR EXISTS(SELECT 1 FROM php_deployments WHERE migration_backup_id=$1)
 OR EXISTS(SELECT 1 FROM restore_runs WHERE backup_id=$1 AND status='pending')
 OR EXISTS(SELECT 1 FROM river_job WHERE kind IN('restore_backup','create_backup') AND args->>'backup_id'=$1::bigint::text AND state IN('available','pending','retryable','running','scheduled'))
 OR EXISTS(SELECT 1 FROM site_removal_operations WHERE state<>'completed' AND snapshot->'backups' @> jsonb_build_array(jsonb_build_object('id',$1::bigint)))`, id, path).Scan(&protected)
	if err != nil || protected {
		return false, err
	}
	policy, err := controlquota.EffectiveSitePolicyTx(ctx, tx, site)
	if err != nil {
		return false, err
	}
	if !scheduledBackupsAllowed(policy) {
		return false, nil
	}

	// Verify the newest scheduled archive itself, even when a more recent
	// manual point is the one displayed in operations readiness.
	var replacement types.ReadBackupChunkReq
	var size int64
	err = tx.QueryRowContext(ctx, `SELECT newer.id,newer.archive_path,newer.checksum_sha256,newer.size_bytes
 FROM backups old JOIN backups newer ON newer.site_id=old.site_id AND newer.subscription_id=old.subscription_id
 AND newer.owner_user_id=old.owner_user_id AND newer.customer_id=old.customer_id AND newer.target_name=old.target_name
 WHERE old.id=$1 AND newer.status='active' AND newer.scheduled_for IS NOT NULL AND newer.completed_at>old.completed_at
 AND newer.completed_at<=now() AND newer.archive_path<>old.archive_path
 AND NOT EXISTS(SELECT 1 FROM backups later WHERE later.site_id=old.site_id AND later.subscription_id=old.subscription_id AND later.status='active' AND later.scheduled_for IS NOT NULL AND (later.completed_at,later.id)>(newer.completed_at,newer.id))
 AND newer.database_names @> old.database_names
 AND newer.database_names @> ARRAY(SELECT db_name FROM databases WHERE subscription_id=old.subscription_id AND status='active')
 ORDER BY newer.completed_at DESC,newer.id DESC LIMIT 1 FOR SHARE OF newer`, id).Scan(&replacement.BackupID, &replacement.ArchivePath, &replacement.SHA256, &size)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	replacement.SubscriptionID = sub
	replacement.Domain = domain
	replacement.Limit = 1
	reader, ok := s.agent.(rotationReader)
	if !ok {
		return false, errors.New("archive verification unavailable")
	}
	receipt, err := reader.ReadBackupChunk(ctx, replacement)
	if err != nil || receipt.BackupID != replacement.BackupID || receipt.SHA256 != replacement.SHA256 || size <= 0 || receipt.Size != size || len(receipt.Data) != 1 {
		return false, errors.New("replacement archive could not be verified")
	}
	if err = s.auditTx(ctx, tx, actor, customer, sub, "backup.rotated", "backup", id, map[string]any{"domain": domain, "reason": reason, "replacement_id": replacement.BackupID, "retention_days": days, "policy_revision": revision}); err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM backups WHERE id=$1", id); err != nil {
		return false, err
	}
	resp, err := s.agent.DeleteBackup(ctx, types.DeleteBackupReq{ArchivePath: path})
	if err != nil || !resp.OK {
		return false, errors.New("scheduled archive removal failed")
	}
	return false, tx.Commit()
}
