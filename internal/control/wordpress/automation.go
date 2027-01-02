package wordpress

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	controlpolicy "github.com/nakroteck/nakpanel/internal/control/policy"
	"github.com/nakroteck/nakpanel/internal/types"
)

const (
	PolicyManual      = "manual"
	PolicyMaintenance = "maintenance"
)

// SetAutomationManager is called before starting River. Scheduled updates use
// the same ownership, quota and safety backup paths as interactive requests.
func (s *SQLStore) SetAutomationManager(m *Manager) { s.automation = m }

func (m *Manager) SetUpdatePolicy(ctx context.Context, actor auth.SessionUser, siteID int64, mode string) error {
	if actor.ID <= 0 || (mode != PolicyManual && mode != PolicyMaintenance) {
		return ErrInvalidInput
	}
	id, err := m.authorize(ctx, actor, siteID)
	if err != nil {
		return err
	}
	return m.store.SetUpdatePolicy(ctx, actor.ID, id, mode)
}

func AllowsMaintenance(policy types.HostingPolicy) bool {
	p := policy.Permissions
	return p.Hosting && p.WordPressToolkit && p.WordPressAutoUpdates && p.Staging && policy.Resources.MaxWordPressSites != 0 && controlpolicy.WordPressUpdateBackupsAllowed(policy)
}

func maintenanceReady(i Instance) bool {
	return !i.Inventory.Multisite && i.DesiredState == "present" && i.ObservedState == "healthy" && i.ConvergenceStatus == "in_sync" && !i.MaintenanceMode &&
		i.DatabaseManaged && i.DatabaseID > 0 && i.ChecksumStatus == "valid" && i.InstalledVersion != "" && !i.LastScannedAt.IsZero()
}

func (s *SQLStore) SetUpdatePolicy(ctx context.Context, actorID int64, id SiteIdentity, mode string) error {
	if actorID <= 0 || (mode != PolicyManual && mode != PolicyMaintenance) {
		return ErrInvalidInput
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	policy, err := s.lockAndValidateSite(ctx, tx, id)
	if err != nil {
		return err
	}
	if mode == PolicyMaintenance && !AllowsMaintenance(policy) {
		return ErrDisabled
	}
	instance, err := loadInstance(tx.QueryRowContext(ctx, instanceSelect+` WHERE instance.site_id=$1 AND instance.subscription_id=$2 FOR UPDATE OF instance`, id.SiteID, id.SubscriptionID))
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if mode == PolicyMaintenance && !maintenanceReady(instance) {
		return ErrBusy
	}
	_, err = tx.ExecContext(ctx, `UPDATE wordpress_instances SET update_policy=$2,update_actor_id=CASE WHEN $2='maintenance' THEN $3::bigint END,updated_at=now() WHERE id=$1`, instance.ID, mode, actorID)
	if err != nil {
		return err
	}
	if err = auditWordPressTx(ctx, tx, actorID, id.CustomerID, id.SubscriptionID, "wordpress.update_policy.changed", instance.ID, map[string]any{"site_id": id.SiteID, "policy": mode}); err != nil {
		return err
	}
	return tx.Commit()
}

// Queue a read-only refresh immediately, independently from the completed copy.
// The committed NULL last_scanned_at also lets the sweep recover a queue outage.
func (s *SQLStore) RefreshStagedWordPress(ctx context.Context, siteID int64, domain, database string) error {
	if s == nil || s.db == nil || s.river == nil {
		return errors.New("WordPress queue unavailable")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id, subscriptionID, rev int64
	err = tx.QueryRowContext(ctx, `SELECT i.id,i.subscription_id,i.desired_revision
 FROM wordpress_instances i JOIN sites s ON s.id=i.site_id AND s.subscription_id=i.subscription_id
 JOIN databases d ON d.id=i.database_id AND d.site_id=i.site_id
 WHERE s.id=$1 AND s.domain=$2 AND d.db_name=$3 AND i.database_managed
 AND i.desired_state='present' AND i.observed_state='healthy' AND i.last_scanned_at IS NULL
 AND NOT EXISTS (SELECT 1 FROM wordpress_operations o WHERE o.instance_id=i.id AND o.status IN ('pending','running','waiting_backup'))
 FOR UPDATE OF i`, siteID, domain, database).Scan(&id, &subscriptionID, &rev)
	if err != nil {
		return err
	}
	if err = s.enqueueRefreshTx(ctx, tx, id, subscriptionID, rev, false); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLStore) enqueueRefreshTx(ctx context.Context, tx *sql.Tx, id, subscriptionID, revision int64, scheduled bool) error {
	revision++
	if _, err := tx.ExecContext(ctx, `UPDATE wordpress_instances SET desired_revision=$2,convergence_status='pending',updated_at=now() WHERE id=$1`, id, revision); err != nil {
		return err
	}
	var operationID int64
	if err := tx.QueryRowContext(ctx, `INSERT INTO wordpress_operations(subscription_id,instance_id,kind,desired_revision)
VALUES($1,$2,'refresh',$3) RETURNING id`, subscriptionID, id, revision).Scan(&operationID); err != nil {
		return err
	}
	_, err := s.river.InsertTx(ctx, tx, OperationArgs{InstanceID: id, OperationID: operationID, DesiredRevision: revision, ScheduledRefresh: scheduled}, nil)
	return err
}

func maintenanceCandidate(inv types.WordPressInventory, revision int64) (OperationInput, bool) {
	if inv.Multisite {
		return OperationInput{}, false
	}
	for _, group := range []struct {
		kind  types.WordPressTargetType
		items []types.WordPressComponent
	}{{types.WordPressTargetPlugin, inv.Plugins}, {types.WordPressTargetTheme, inv.Themes}} {
		for _, item := range group.items {
			if item.MaintenanceEligible() {
				return OperationInput{Action: types.WordPressActionUpdate, TargetType: group.kind, TargetSlug: item.Slug, RequestedVersion: item.UpdateVersion, scheduledRevision: revision}, true
			}
		}
	}
	return OperationInput{}, false
}

func (s *SQLStore) maintenanceActor(ctx context.Context, instanceID int64) (auth.SessionUser, error) {
	var actor auth.SessionUser
	err := s.db.QueryRowContext(ctx, `SELECT u.id,u.role FROM wordpress_instances i JOIN users u ON u.id=i.update_actor_id
 WHERE i.id=$1 AND i.update_policy='maintenance' AND NOT u.login_disabled`, instanceID).Scan(&actor.ID, &actor.Role)
	if err != nil {
		return actor, err
	}
	if !actor.Role.Valid() {
		return actor, ErrDisabled
	}
	return actor, nil
}

func (s *SQLStore) scheduleMaintenance(ctx context.Context, loaded loadedOperation, result types.WordPressOperationResult) {
	if s.automation == nil || loaded.instance.UpdatePolicy != PolicyMaintenance || !AllowsMaintenance(loaded.policy) ||
		!result.Security.CoreChecksumsValid || !wordpressInventoryPresent(result.Inventory) {
		return
	}
	input, ok := maintenanceCandidate(result.Inventory, loaded.instance.DesiredRevision)
	if !ok {
		return
	}
	actor, err := s.maintenanceActor(ctx, loaded.instance.ID)
	if err != nil {
		return
	}
	id, err := s.automation.authorize(ctx, actor, loaded.instance.SiteID)
	if err != nil || id.SubscriptionID != loaded.instance.SubscriptionID {
		return
	}
	// A scheduling failure must never replay the already completed inventory job.
	if _, err = s.automation.queueAuthorizedOperation(ctx, actor, id, input); err != nil && !errors.Is(err, ErrBusy) {
		slog.Warn("WordPress automatic update could not be scheduled", "site_id", id.SiteID)
	}
}

// Recheck both before reserving a backup and immediately before execution.
// Only the newest clone may authorize an update. A later failure, a changed
// component or another copy of the staging site invalidates previous evidence.
func stagedUpdate(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, site int64, kind types.WordPressTargetType, slug, version string) error {
	var ok bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS(
 SELECT FROM staging_operations s
 JOIN production_staging a ON a.copy_id=s.id
 JOIN wordpress_instances w ON w.site_id=s.target_site_id
 JOIN wordpress_instances origin ON origin.site_id=s.source_site_id AND origin.subscription_id=w.subscription_id
 WHERE s.source_site_id=$1 AND s.direction='copy_to_staging' AND s.include_database AND s.status='succeeded'
 AND NOT EXISTS (SELECT FROM staging_operations newer WHERE newer.id>s.id AND (newer.source_site_id=$1 OR newer.target_site_id IN ($1,s.target_site_id)))
 AND a.result AND a.kind=$2 AND a.slug=$3 AND a.version=$4
 AND now()>=a.starts_at AND now()<a.starts_at+interval '6 hours'
 AND a.checked_at BETWEEN now()-interval '30 hours' AND now() AND s.finished_at<=a.checked_at
 AND EXISTS (SELECT FROM production_feed WHERE id AND published BETWEEN now()-interval '7 days' AND now())
 AND w.last_scanned_at BETWEEN now()-interval '24 hours' AND now()
 AND w.last_scanned_at>=s.finished_at AND w.observed_state='healthy' AND w.desired_state='present'
 AND w.convergence_status='in_sync' AND w.checksum_status='valid'
 AND EXISTS(SELECT FROM jsonb_array_elements(CASE WHEN $2='plugin' THEN w.plugins ELSE w.themes END) item WHERE item->>'slug'=$3 AND item->>'version'=$4 AND item->>'status'='active')
 AND NOT EXISTS (SELECT FROM production_advisories WHERE kind=$2 AND slug=$3 AND version=$4)
 )`, site, kind, slug, version).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return ErrBusy
	}
	return nil
}

func reserveAutomaticTx(ctx context.Context, tx *sql.Tx, i Instance, input OperationInput, actorID int64, policy types.HostingPolicy) error {
	if !AllowsMaintenance(policy) || i.UpdatePolicy != PolicyMaintenance {
		return ErrDisabled
	}
	candidate, ok := maintenanceCandidate(i.Inventory, i.DesiredRevision)
	if !maintenanceReady(i) || !ok || candidate != input {
		return ErrBusy
	}
	if err := stagedUpdate(ctx, tx, i.SiteID, input.TargetType, input.TargetSlug, input.RequestedVersion); err != nil {
		return err
	}
	// Apply the daily limit under the same row lock as the backup reservation.
	res, err := tx.ExecContext(ctx, `UPDATE wordpress_instances i SET last_automatic_update_at=now()
 WHERE i.id=$1 AND i.update_actor_id=$2 AND i.update_policy='maintenance'
 AND EXISTS(SELECT 1 FROM users u WHERE u.id=$2 AND NOT u.login_disabled)
 AND (i.last_automatic_update_at IS NULL OR i.last_automatic_update_at<=now()-interval '24 hours')
 AND i.last_scanned_at>=now()-interval '15 minutes'
 AND NOT EXISTS(SELECT 1 FROM staging_operations s WHERE i.site_id IN (s.source_site_id,s.target_site_id) AND s.status IN ('pending','running'))`, i.ID, actorID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrBusy
	}
	return nil
}

func (o Operation) Automatic() bool {
	return o.Kind == types.WordPressActionUpdate && o.RequestedVersion != ""
}

func (s *SQLStore) checkAutomaticActor(ctx context.Context, loaded loadedOperation) error {
	if s.automation == nil {
		return ErrDisabled
	}
	actor, err := s.maintenanceActor(ctx, loaded.instance.ID)
	if err != nil || actor.ID != loaded.operation.RequestedByUserID {
		return ErrDisabled
	}
	identity, err := s.automation.authorize(ctx, actor, loaded.instance.SiteID)
	if err != nil || identity.SubscriptionID != loaded.instance.SubscriptionID || identity.Domain != loaded.identity.Domain {
		return ErrDisabled
	}
	return stagedUpdate(ctx, s.db, identity.SiteID, loaded.operation.TargetType, loaded.operation.TargetSlug, loaded.operation.RequestedVersion)
}

func automaticPreflight(loaded loadedOperation, now time.Time) error {
	i, op := loaded.instance, loaded.operation
	if !AllowsMaintenance(loaded.policy) || i.UpdatePolicy != PolicyMaintenance {
		return ErrDisabled
	}
	if op.Status == "running" || op.CreatedAt.IsZero() || now.Sub(op.CreatedAt) > time.Hour || i.MaintenanceMode ||
		!i.DatabaseManaged || i.LastScannedAt.IsZero() || i.ChecksumStatus != "valid" || i.ObservedState != "healthy" || loaded.siteProvisionStatus != "active" {
		return errors.New("automatic update paused. Review the recovery point and refresh WordPress")
	}
	input, ok := maintenanceCandidate(i.Inventory, i.DesiredRevision)
	if !ok || input.TargetType != op.TargetType || input.TargetSlug != op.TargetSlug || input.RequestedVersion != op.RequestedVersion {
		return ErrInvalidInput
	}
	return nil
}

func pauseMaintenanceTx(ctx context.Context, tx *sql.Tx, instanceID, operationID int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE wordpress_instances i SET update_policy='manual',update_actor_id=NULL
 FROM wordpress_operations o WHERE i.id=$1 AND o.id=$2 AND o.instance_id=i.id
 AND o.kind='update' AND o.requested_version<>'' AND o.desired_revision=i.desired_revision AND o.status='failed'`, instanceID, operationID)
	return err
}
