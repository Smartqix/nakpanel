package quota

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/lib/pq"
	"github.com/nakroteck/nakpanel/internal/types"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

type StagingOperationArgs struct {
	OperationID int64 `json:"operation_id" river:"unique"`
}

func (StagingOperationArgs) Kind() string { return "run_staging_operation" }

func (StagingOperationArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		Queue:       HeavyQueue,
		MaxAttempts: 5,
		UniqueOpts: river.UniqueOpts{
			ByArgs: true,
			ByState: []rivertype.JobState{
				rivertype.JobStateAvailable,
				rivertype.JobStatePending,
				rivertype.JobStateRetryable,
				rivertype.JobStateRunning,
				rivertype.JobStateScheduled,
			},
		},
	}
}

type StagingStore interface {
	QueueStagingOperation(context.Context, int64, types.StagingOperationInput) (int64, error)
}

const queueStagingAuditSQL = `INSERT INTO audit_events(actor_user_id,subscription_id,action,target_type,target_id,metadata)
VALUES(NULLIF($1,0),$2,'staging.queued','staging_operation',$3,
jsonb_build_object('source_site_id',$4::bigint,'target_site_id',$5::bigint,'direction',$6::text,'include_database',$7::boolean))`

func (s *SQLStore) QueueStagingOperation(ctx context.Context, actorID int64, input types.StagingOperationInput) (int64, error) {
	if s == nil || s.db == nil || s.river == nil {
		return 0, errors.New("staging jobs are not configured")
	}
	if input.SourceSiteID <= 0 || input.TargetSiteID <= 0 || input.SourceSiteID == input.TargetSiteID {
		return 0, errors.New("two different domains are required")
	}
	if actorID <= 0 {
		return 0, errors.New("a user actor is required")
	}
	if input.Direction != "copy_to_staging" && input.Direction != "promote" {
		return 0, errors.New("unsupported staging direction")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	var subscriptionID, targetSubscriptionID int64
	err = tx.QueryRowContext(ctx, `SELECT source.subscription_id,target.subscription_id
FROM sites source
JOIN sites target ON target.id=$2
WHERE source.id=$1`, input.SourceSiteID, input.TargetSiteID).
		Scan(&subscriptionID, &targetSubscriptionID)
	if err != nil {
		return 0, err
	}
	if subscriptionID != targetSubscriptionID {
		return 0, errors.New("staging domains must belong to the same subscription")
	}
	if err = LockSubscriptionMutationTx(ctx, tx, subscriptionID); err != nil {
		return 0, err
	}
	lockedSubscriptionID := subscriptionID

	var subscriptionStatus, customerStatus, targetDomain string
	err = tx.QueryRowContext(ctx, `SELECT source.subscription_id,target.subscription_id,account.username,
source.domain,target.domain,subscription.status,customer.status
FROM sites source
JOIN sites target ON target.id=$2
JOIN subscriptions subscription ON subscription.id=source.subscription_id
JOIN customers customer ON customer.id=subscription.customer_id
JOIN subscription_system_accounts account ON account.subscription_id=source.subscription_id
WHERE source.id=$1 AND `+stagingEligibleSQL+`
FOR UPDATE OF source,target,subscription,account`,
		input.SourceSiteID, input.TargetSiteID,
	).Scan(&subscriptionID, &targetSubscriptionID, new(string), new(string), &targetDomain, &subscriptionStatus, &customerStatus)
	if err != nil {
		return 0, err
	}
	if subscriptionID != targetSubscriptionID {
		return 0, errors.New("staging domains must belong to the same subscription")
	}
	if targetDomain != input.ConfirmDomain {
		return 0, errors.New("the confirmation must match the destination domain")
	}
	if subscriptionID != lockedSubscriptionID {
		return 0, errors.New("staging domain ownership changed while acquiring its mutation lock")
	}
	if err = lockActiveSubscriptionTx(ctx, tx, subscriptionID); err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(2424,$1)`, input.TargetSiteID); err != nil {
		return 0, err
	}
	var targetBusy bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(
    SELECT 1 FROM staging_operations
    WHERE (source_site_id IN ($1,$2) OR target_site_id IN ($1,$2)) AND status IN ('pending','running')
)`, input.TargetSiteID, input.SourceSiteID).Scan(&targetBusy); err != nil {
		return 0, err
	}
	if targetBusy {
		return 0, errors.New("another staging operation is using a selected domain")
	}
	if subscriptionStatus != "active" || customerStatus != "active" {
		return 0, errors.New("staging requires an active customer and subscription")
	}
	effective, err := EffectiveSitePolicyTx(ctx, tx, input.SourceSiteID)
	if err != nil {
		return 0, err
	}
	if !effective.Permissions.Staging {
		return 0, errors.New("staging is disabled by the subscription policy")
	}
	targetPolicy, err := EffectiveSitePolicyTx(ctx, tx, input.TargetSiteID)
	if err != nil {
		return 0, err
	}
	if !targetPolicy.Permissions.Staging {
		return 0, errors.New("staging is disabled for the target domain")
	}

	var operationID int64
	err = tx.QueryRowContext(ctx, `INSERT INTO staging_operations(source_site_id,target_site_id,direction,include_database)
VALUES($1,$2,$3,$4) RETURNING id`,
		input.SourceSiteID, input.TargetSiteID, input.Direction, input.IncludeDatabase,
	).Scan(&operationID)
	if err != nil {
		return 0, err
	}
	if _, err = s.river.InsertTx(ctx, tx, StagingOperationArgs{OperationID: operationID}, nil); err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, queueStagingAuditSQL,
		actorID, subscriptionID, operationID, input.SourceSiteID, input.TargetSiteID, input.Direction, input.IncludeDatabase,
	); err != nil {
		return 0, err
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	return operationID, nil
}

type StagingOperationAgent interface {
	RunStagingOperation(context.Context, types.RunStagingOperationReq) (types.RunStagingOperationResult, error)
}

const completeStagingSQL = `UPDATE staging_operations
SET status='succeeded',snapshot_path=$2,database_snapshot_paths=COALESCE($3,'{}'::text[]),copied_bytes=$4,last_error='',finished_at=now()
WHERE id=$1 AND status='running'`

type stagingInventory interface {
	RefreshStagedWordPress(context.Context, int64, string, string) error
}

type StagingOperationWorker struct {
	inventory stagingInventory
	river.WorkerDefaults[StagingOperationArgs]
	db    *sql.DB
	agent StagingOperationAgent
}

func NewStagingOperationWorker(db *sql.DB, agent StagingOperationAgent, inventory stagingInventory) *StagingOperationWorker {
	return &StagingOperationWorker{db: db, agent: agent, inventory: inventory}
}

func (w *StagingOperationWorker) Work(ctx context.Context, job *river.Job[StagingOperationArgs]) error {
	if w == nil || w.db == nil || w.agent == nil {
		return errors.New("staging worker is not configured")
	}
	claim, err := w.db.ExecContext(ctx, `UPDATE staging_operations
SET status='running',last_error=''
WHERE id=$1 AND (status='pending' OR (status='running' AND $2>1))`,
		job.Args.OperationID, stagingAttempt(job))
	if err != nil {
		return err
	}
	if err = requireOneStagingRow(claim); err != nil {
		return err
	}
	req, err := loadStagingOperation(ctx, w.db, job.Args.OperationID)
	if err != nil {
		return errors.Join(err, w.markAttemptFailure(ctx, job, err))
	}
	result, runErr := w.agent.RunStagingOperation(ctx, req)
	if runErr != nil {
		return errors.Join(runErr, w.markAttemptFailure(ctx, job, runErr))
	}
	return w.complete(ctx, req, result)
}

func (w *StagingOperationWorker) complete(ctx context.Context, req types.RunStagingOperationReq, result types.RunStagingOperationResult) error {
	query := completeStagingSQL
	if req.WordPress != nil {
		// Mark the inventory due in the same commit. The sweep can recover
		// if the panel stops before the immediate refresh is queued.
		query = `WITH dirty AS (
UPDATE wordpress_instances SET last_scanned_at=NULL
WHERE site_id=(SELECT target_site_id FROM staging_operations WHERE id=$1 AND status='running')
)` + completeStagingSQL
	}
	updated, err := w.db.ExecContext(ctx, query, req.OperationID, result.SnapshotPath, pq.Array(result.DatabaseSnapshots), result.CopiedBytes)
	if err != nil {
		return err
	}
	if err = requireOneStagingRow(updated); err != nil {
		return err
	}
	if req.WordPress != nil && w.inventory != nil {
		// Never retry a completed database copy on a queue failure.
		if err = w.inventory.RefreshStagedWordPress(ctx, req.TargetSiteID, req.TargetDomain, req.WordPress.Target.Database); err != nil {
			slog.Warn("WordPress refresh deferred to the next inventory sweep", "staging_operation_id", req.OperationID)
		}
	}
	return nil
}

func (w *StagingOperationWorker) markAttemptFailure(ctx context.Context, job *river.Job[StagingOperationArgs], cause error) error {
	status := "pending"
	finishedAt := "NULL"
	if stagingAttemptIsTerminal(job) {
		status = "failed"
		finishedAt = "now()"
	}
	updated, err := w.db.ExecContext(ctx, `UPDATE staging_operations
SET status=$2,last_error=$3,finished_at=`+finishedAt+`
WHERE id=$1 AND status='running'`, job.Args.OperationID, status, truncateError(cause))
	if err != nil {
		return err
	}
	return requireOneStagingRow(updated)
}

func stagingAttemptIsTerminal(job *river.Job[StagingOperationArgs]) bool {
	return job != nil && job.JobRow != nil && job.MaxAttempts > 0 && job.Attempt >= job.MaxAttempts
}

func stagingAttempt(job *river.Job[StagingOperationArgs]) int {
	if job != nil && job.JobRow != nil && job.Attempt > 0 {
		return job.Attempt
	}
	return 1
}

func requireOneStagingRow(result sql.Result) error {
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return sql.ErrNoRows
	}
	return nil
}

const stagingEligibleSQL = `
source.status='active' AND target.status='active'
AND source.desired_status='active' AND target.desired_status='active'
AND source.web_mode IN ('','static','spa') AND target.web_mode IN ('','static','spa')
AND NOT EXISTS (SELECT 1 FROM php_applications a WHERE a.site_id IN (source.id,target.id)
                AND (a.hosting_mode='managed' OR a.native_reserved))`

func loadStagingOperation(ctx context.Context, db *sql.DB, operationID int64) (types.RunStagingOperationReq, error) {
	var req types.RunStagingOperationReq
	var includeDatabase bool
	var sourceSubscriptionID, targetSubscriptionID int64
	var lifecycleActive, sourceAllowed, targetAllowed bool
	err := db.QueryRowContext(ctx, `SELECT operation.id,operation.source_site_id,operation.target_site_id,
account.username,source.domain,target.domain,operation.direction,operation.include_database,
source.subscription_id,target.subscription_id,
subscription.status='active' AND customer.status='active' AND (
    customer.reseller_id IS NULL OR (
        reseller.status='active' AND EXISTS (
            SELECT 1 FROM reseller_subscriptions allocation
            WHERE allocation.reseller_id=customer.reseller_id AND allocation.status='active'
        )
    )
),
COALESCE((source_override.policy_patch #>> '{permissions,staging}')::boolean,
         (subscription_override.policy_patch #>> '{permissions,staging}')::boolean,
         (entitlement.hosting_policy #>> '{permissions,staging}')::boolean,false),
COALESCE((target_override.policy_patch #>> '{permissions,staging}')::boolean,
         (subscription_override.policy_patch #>> '{permissions,staging}')::boolean,
         (entitlement.hosting_policy #>> '{permissions,staging}')::boolean,false)
FROM staging_operations operation
JOIN sites source ON source.id=operation.source_site_id
JOIN sites target ON target.id=operation.target_site_id
JOIN subscription_system_accounts account ON account.subscription_id=source.subscription_id
JOIN subscriptions subscription ON subscription.id=source.subscription_id
JOIN customers customer ON customer.id=subscription.customer_id
JOIN subscription_entitlements entitlement ON entitlement.subscription_id=subscription.id
LEFT JOIN reseller_accounts reseller ON reseller.id=customer.reseller_id
LEFT JOIN subscription_policy_overrides subscription_override ON subscription_override.subscription_id=subscription.id
LEFT JOIN site_policy_overrides source_override ON source_override.site_id=source.id
LEFT JOIN site_policy_overrides target_override ON target_override.site_id=target.id
WHERE operation.id=$1 AND operation.status='running' AND `+stagingEligibleSQL,
		operationID,
	).Scan(&req.OperationID, &req.SourceSiteID, &req.TargetSiteID, &req.Username, &req.SourceDomain,
		&req.TargetDomain, &req.Direction, &includeDatabase, &sourceSubscriptionID, &targetSubscriptionID,
		&lifecycleActive, &sourceAllowed, &targetAllowed)
	if err != nil {
		return types.RunStagingOperationReq{}, err
	}
	if sourceSubscriptionID != targetSubscriptionID {
		return types.RunStagingOperationReq{}, errors.New("staging ownership changed before execution")
	}
	if !lifecycleActive {
		return types.RunStagingOperationReq{}, errors.New("staging customer, provider, or subscription was suspended before execution")
	}
	if !sourceAllowed || !targetAllowed {
		return types.RunStagingOperationReq{}, errors.New("staging entitlement was revoked before execution")
	}
	if !includeDatabase {
		return req, nil
	}
	sourceNames, err := stagingDatabaseNames(ctx, db, req.SourceSiteID)
	if err != nil {
		return types.RunStagingOperationReq{}, err
	}
	targetNames, err := stagingDatabaseNames(ctx, db, req.TargetSiteID)
	if err != nil {
		return types.RunStagingOperationReq{}, err
	}
	if len(sourceNames) == 0 || len(sourceNames) != len(targetNames) {
		return types.RunStagingOperationReq{}, fmt.Errorf("database copy requires matching non-empty source and target database counts")
	}
	for index := range sourceNames {
		req.Databases = append(req.Databases, types.StagingDatabaseCopy{SourceName: sourceNames[index], TargetName: targetNames[index]})
	}
	if len(req.Databases) == 1 {
		pair, err := stagingWordPressPair(ctx, db, req)
		if err != nil {
			return types.RunStagingOperationReq{}, err
		}
		req.WordPress = pair
	}
	return req, nil
}

func stagingWordPressPair(ctx context.Context, db *sql.DB, req types.RunStagingOperationReq) (*types.StagingWordPressPair, error) {
	rows, err := db.QueryContext(ctx, `SELECT s.id,s.php_version,s.tls_status='active',d.db_name,
	i.database_managed AND i.convergence_status='in_sync' AND i.observed_state='healthy'
	AND i.desired_state='present' AND NOT i.maintenance_mode AND d.status='active'
	AND COALESCE((so.policy_patch #>> '{permissions,wordpress_toolkit}')::boolean,
                  (su.policy_patch #>> '{permissions,wordpress_toolkit}')::boolean,
                  (e.hosting_policy #>> '{permissions,wordpress_toolkit}')::boolean,false)
	FROM sites s JOIN wordpress_instances i ON i.site_id=s.id
	JOIN databases d ON d.id=i.database_id AND d.site_id=s.id
	JOIN subscription_entitlements e ON e.subscription_id=s.subscription_id
	LEFT JOIN subscription_policy_overrides su ON su.subscription_id=s.subscription_id
	LEFT JOIN site_policy_overrides so ON so.site_id=s.id
	WHERE s.id IN ($1,$2)`, req.SourceSiteID, req.TargetSiteID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var pair types.StagingWordPressPair
	for rows.Next() {
		var id int64
		var site types.StagingWordPressSite
		var ready bool
		if err := rows.Scan(&id, &site.PHPVersion, &site.TLS, &site.Database, &ready); err != nil {
			return nil, err
		}
		if !ready {
			return nil, errors.New("WordPress staging requires two healthy Toolkit installations with maintenance mode off")
		}
		if id == req.SourceSiteID {
			pair.Source = site
		} else {
			pair.Target = site
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if pair.Source.Database == "" && pair.Target.Database == "" {
		return nil, nil
	}
	if pair.Source.Database != req.Databases[0].SourceName || pair.Target.Database != req.Databases[0].TargetName {
		return nil, errors.New("WordPress staging requires a separate managed database on both sites")
	}
	return &pair, nil
}

func stagingDatabaseNames(ctx context.Context, db *sql.DB, siteID int64) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT db_name FROM databases WHERE site_id=$1 AND status='active' AND engine IN ('mariadb','mysql') ORDER BY id`, siteID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		result = append(result, name)
	}
	return result, rows.Err()
}
