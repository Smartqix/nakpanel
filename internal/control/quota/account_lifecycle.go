package quota

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	controlpolicy "github.com/nakroteck/nakpanel/internal/control/policy"
	"github.com/nakroteck/nakpanel/internal/types"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

const (
	HeavyQueue     = "heavy"
	MigrationQueue = "migration"
	SystemQueue    = "system"
)

type ConvergeSubscriptionArgs struct {
	SubscriptionID int64 `json:"subscription_id" river:"unique"`
	Revision       int64 `json:"revision" river:"unique"`
}

type ConvergePendingSubscriptionsArgs struct{}
type SweepLegacyAccountMigrationsArgs struct{}
type SweepLegacyAccountCleanupArgs struct{}
type MigrateSubscriptionAccountArgs struct {
	SubscriptionID int64 `json:"subscription_id" river:"unique"`
}
type CleanupLegacyHomesArgs struct {
	SubscriptionID int64 `json:"subscription_id" river:"unique"`
}

func (SweepLegacyAccountCleanupArgs) Kind() string { return "sweep_legacy_account_cleanup" }
func (SweepLegacyAccountCleanupArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: "maintenance", UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: []rivertype.JobState{
		rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRetryable, rivertype.JobStateRunning, rivertype.JobStateScheduled,
	}}}
}
func (CleanupLegacyHomesArgs) Kind() string { return "cleanup_legacy_homes" }
func (CleanupLegacyHomesArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: "maintenance", MaxAttempts: 3, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: []rivertype.JobState{
		rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRetryable, rivertype.JobStateRunning, rivertype.JobStateScheduled,
	}}}
}

func (SweepLegacyAccountMigrationsArgs) Kind() string { return "sweep_legacy_account_migrations" }
func (SweepLegacyAccountMigrationsArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: MigrationQueue, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: []rivertype.JobState{
		rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRetryable, rivertype.JobStateRunning, rivertype.JobStateScheduled,
	}}}
}
func (MigrateSubscriptionAccountArgs) Kind() string { return "migrate_subscription_account" }
func (MigrateSubscriptionAccountArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: MigrationQueue, MaxAttempts: 3, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: []rivertype.JobState{
		rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRetryable, rivertype.JobStateRunning, rivertype.JobStateScheduled,
	}}}
}

func (ConvergePendingSubscriptionsArgs) Kind() string { return "converge_pending_subscriptions" }
func (ConvergePendingSubscriptionsArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: []rivertype.JobState{
		rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRetryable,
		rivertype.JobStateRunning, rivertype.JobStateScheduled,
	}}}
}

func (ConvergeSubscriptionArgs) Kind() string { return "converge_subscription" }
func (ConvergeSubscriptionArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: []rivertype.JobState{
		rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRetryable,
		rivertype.JobStateRunning, rivertype.JobStateScheduled,
	}}}
}

var mutationRevision atomic.Int64
var subscriptionConvergenceLocks sync.Map

func lockSubscriptionConvergence(subscriptionID int64) func() {
	return LockSubscriptionRuntime(subscriptionID)
}

// LockSubscriptionRuntime serializes account snapshots with integrated SSL
// installation, so a captured pre-certificate snapshot cannot win afterward.
func LockSubscriptionRuntime(subscriptionID int64) func() {
	value, _ := subscriptionConvergenceLocks.LoadOrStore(subscriptionID, &sync.Mutex{})
	mutex := value.(*sync.Mutex)
	mutex.Lock()
	return mutex.Unlock
}

func nextMutationRevision() int64 {
	for {
		previous := mutationRevision.Load()
		next := time.Now().UnixNano()
		if next <= previous {
			next = previous + 1
		}
		if mutationRevision.CompareAndSwap(previous, next) {
			return next
		}
	}
}

func newConvergeSubscriptionArgs(subscriptionID, revision int64) ConvergeSubscriptionArgs {
	return ConvergeSubscriptionArgs{
		SubscriptionID: subscriptionID,
		Revision:       revision,
	}
}

// NewConvergeSubscriptionArgs remains available to older callers. Mutating
// database paths should use EnqueueSubscriptionConvergenceTx so the revision is
// durable and committed atomically with the desired state.
func NewConvergeSubscriptionArgs(subscriptionID int64) ConvergeSubscriptionArgs {
	return newConvergeSubscriptionArgs(subscriptionID, nextMutationRevision())
}

// ConfigureMailArgs reconciles Stalwart with every enabled mail domain: the
// worker lives in the provision package. River's unique gate must include
// the Running state, so a bare singleton would silently drop a change made
// while a reconciliation is already running — the revision gives every
// mutation its own job, and the idempotent worker makes extra runs free.
type ConfigureMailArgs struct {
	Revision int64 `json:"revision" river:"unique"`
}

func (ConfigureMailArgs) Kind() string { return "configure_mail" }
func (ConfigureMailArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: SystemQueue, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: []rivertype.JobState{
		rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRetryable,
		rivertype.JobStateRunning, rivertype.JobStateScheduled,
	}}}
}

// NewConfigureMailArgs stamps the job with the mutation moment.
func NewConfigureMailArgs() ConfigureMailArgs {
	return ConfigureMailArgs{Revision: nextMutationRevision()}
}

type SubscriptionConvergenceAgent interface {
	EnsureSubscriptionAccount(context.Context, types.EnsureSubscriptionAccountReq) (types.Response, error)
	ApplyScheduledTasks(context.Context, types.ApplyScheduledTasksReq) (types.Response, error)
	MigrateSubscriptionAccount(context.Context, types.MigrateSubscriptionAccountReq) (types.Response, error)
	CleanupLegacyHomes(context.Context, types.CleanupLegacyHomesReq) (types.Response, error)
	EnsureFTPS(context.Context, types.EnsureFTPSReq) (types.EnsureFTPSResult, error)
	EnsureValkey(context.Context, types.EnsureValkeyReq) (types.EnsureValkeyResult, error)
}

type GitConvergenceAgent interface {
	EnsureGitRepository(context.Context, types.EnsureGitRepositoryReq) (types.EnsureGitRepositoryResult, error)
}

type ProtectedDirectoryConvergenceAgent interface {
	EnsureProtectedDirectories(context.Context, types.EnsureProtectedDirectoriesReq) (types.EnsureProtectedDirectoriesResult, error)
}

type ConvergeSubscriptionWorker struct {
	river.WorkerDefaults[ConvergeSubscriptionArgs]
	db                    *sql.DB
	agent                 SubscriptionConvergenceAgent
	river                 *river.Client[*sql.Tx]
	applicationReconciler SiteApplicationReconciler
	dnsServiceReconciler  interface {
		ReconcileSubscriptionDNS(context.Context, int64) error
	}
}

func (w *ConvergeSubscriptionWorker) SetDNSServiceReconciler(reconciler interface {
	ReconcileSubscriptionDNS(context.Context, int64) error
}) {
	w.dnsServiceReconciler = reconciler
}

func (w *ConvergeSubscriptionWorker) SetRiverClient(client *river.Client[*sql.Tx]) { w.river = client }

func (w *ConvergeSubscriptionWorker) SetApplicationReconciler(reconciler SiteApplicationReconciler) {
	w.applicationReconciler = reconciler
}

func (w *ConvergeSubscriptionWorker) reconcileManagedDomains(ctx context.Context, domains []types.SubscriptionDomain) error {
	var handoffErr error
	for _, domain := range domains {
		if domain.HostingMode != types.PHPHostingModeManaged {
			continue
		}
		if w.applicationReconciler == nil {
			return errors.New("managed PHP application reconciliation is not configured")
		}
		if err := w.applicationReconciler.ReconcileSiteApplication(ctx, domain.SiteID); err != nil {
			handoffErr = errors.Join(handoffErr, fmt.Errorf("reconcile managed domain %q: %w", domain.Domain, err))
		}
	}
	return handoffErr
}

func (w *ConvergeSubscriptionWorker) reconcileSuspendedManagedDomains(ctx context.Context, account types.EnsureSubscriptionAccountReq) error {
	var domains []types.SubscriptionDomain
	for _, domain := range account.Domains {
		if account.State == "suspended" || domain.State == "suspended" {
			domains = append(domains, domain)
		}
	}
	return w.reconcileManagedDomains(ctx, domains)
}

func NewConvergeSubscriptionWorker(db *sql.DB, agent SubscriptionConvergenceAgent) *ConvergeSubscriptionWorker {
	return &ConvergeSubscriptionWorker{db: db, agent: agent}
}

type ConvergePendingSubscriptionsWorker struct {
	river.WorkerDefaults[ConvergePendingSubscriptionsArgs]
	db    *sql.DB
	river *river.Client[*sql.Tx]
}

func NewConvergePendingSubscriptionsWorker(db *sql.DB) *ConvergePendingSubscriptionsWorker {
	return &ConvergePendingSubscriptionsWorker{db: db}
}

type SweepLegacyAccountMigrationsWorker struct {
	river.WorkerDefaults[SweepLegacyAccountMigrationsArgs]
	db    *sql.DB
	river *river.Client[*sql.Tx]
}

type SweepLegacyAccountCleanupWorker struct {
	river.WorkerDefaults[SweepLegacyAccountCleanupArgs]
	db    *sql.DB
	river *river.Client[*sql.Tx]
}

func NewSweepLegacyAccountCleanupWorker(db *sql.DB) *SweepLegacyAccountCleanupWorker {
	return &SweepLegacyAccountCleanupWorker{db: db}
}
func (w *SweepLegacyAccountCleanupWorker) SetRiverClient(client *river.Client[*sql.Tx]) {
	w.river = client
}
func (w *SweepLegacyAccountCleanupWorker) Work(ctx context.Context, _ *river.Job[SweepLegacyAccountCleanupArgs]) error {
	if w.db == nil || w.river == nil {
		return errors.New("legacy account cleanup sweep is not configured")
	}
	rows, err := w.db.QueryContext(ctx, `SELECT subscription_id FROM subscription_system_accounts WHERE cleanup_after<=now() AND jsonb_array_length(legacy_homes)>0 ORDER BY id LIMIT 25`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var subscriptionID int64
		if err := rows.Scan(&subscriptionID); err != nil {
			return err
		}
		if _, err := w.river.Insert(ctx, CleanupLegacyHomesArgs{SubscriptionID: subscriptionID}, nil); err != nil {
			return err
		}
	}
	return rows.Err()
}

type CleanupLegacyHomesWorker struct {
	river.WorkerDefaults[CleanupLegacyHomesArgs]
	db    *sql.DB
	agent SubscriptionConvergenceAgent
}

func NewCleanupLegacyHomesWorker(db *sql.DB, agent SubscriptionConvergenceAgent) *CleanupLegacyHomesWorker {
	return &CleanupLegacyHomesWorker{db: db, agent: agent}
}
func (w *CleanupLegacyHomesWorker) Work(ctx context.Context, job *river.Job[CleanupLegacyHomesArgs]) error {
	if w.db == nil || w.agent == nil {
		return errors.New("legacy account cleanup is not configured")
	}
	var homePath string
	var homesRaw []byte
	if err := w.db.QueryRowContext(ctx, `SELECT home_path,legacy_homes FROM subscription_system_accounts WHERE subscription_id=$1 AND cleanup_after<=now() FOR UPDATE`, job.Args.SubscriptionID).Scan(&homePath, &homesRaw); err != nil {
		return err
	}
	var homes []string
	if err := json.Unmarshal(homesRaw, &homes); err != nil {
		return err
	}
	resp, err := w.agent.CleanupLegacyHomes(ctx, types.CleanupLegacyHomesReq{SubscriptionID: job.Args.SubscriptionID, ActiveHome: homePath, LegacyHomes: homes})
	if err != nil || !resp.OK {
		if err == nil {
			err = errors.New(resp.Error)
		}
		_, markErr := w.db.ExecContext(ctx, `UPDATE subscription_system_accounts SET migration_error=$2,updated_at=now() WHERE subscription_id=$1`, job.Args.SubscriptionID, err.Error())
		return errors.Join(err, markErr)
	}
	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `UPDATE subscription_system_accounts SET legacy_homes='[]'::jsonb,cleanup_after=NULL,migration_error='',updated_at=now() WHERE subscription_id=$1`, job.Args.SubscriptionID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO audit_events(actor_user_id,customer_id,subscription_id,action,target_type,target_id,metadata)
SELECT scheduler.id,sub.customer_id,sub.id,'subscription.legacy_homes_deleted','subscription',sub.id,jsonb_build_object('homes',$2::jsonb)
FROM subscriptions sub CROSS JOIN LATERAL(SELECT id FROM users WHERE email='scheduler@nakpanel.internal') scheduler WHERE sub.id=$1`, job.Args.SubscriptionID, homesRaw); err != nil {
		return err
	}
	return tx.Commit()
}

func NewSweepLegacyAccountMigrationsWorker(db *sql.DB) *SweepLegacyAccountMigrationsWorker {
	return &SweepLegacyAccountMigrationsWorker{db: db}
}
func (w *SweepLegacyAccountMigrationsWorker) SetRiverClient(client *river.Client[*sql.Tx]) {
	w.river = client
}
func (w *SweepLegacyAccountMigrationsWorker) Work(ctx context.Context, _ *river.Job[SweepLegacyAccountMigrationsArgs]) error {
	if w.db == nil || w.river == nil {
		return errors.New("legacy account migration sweep is not configured")
	}
	rows, err := w.db.QueryContext(ctx, `SELECT subscription_id FROM subscription_system_accounts
WHERE migration_status='legacy' OR (migration_status='failed' AND updated_at<now()-interval '15 minutes') ORDER BY id LIMIT 10`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return err
		}
		if _, err := w.river.Insert(ctx, MigrateSubscriptionAccountArgs{SubscriptionID: id}, nil); err != nil {
			return err
		}
	}
	return rows.Err()
}

type MigrateSubscriptionAccountWorker struct {
	river.WorkerDefaults[MigrateSubscriptionAccountArgs]
	db    *sql.DB
	agent SubscriptionConvergenceAgent
	river *river.Client[*sql.Tx]
}

func NewMigrateSubscriptionAccountWorker(db *sql.DB, agent SubscriptionConvergenceAgent) *MigrateSubscriptionAccountWorker {
	return &MigrateSubscriptionAccountWorker{db: db, agent: agent}
}
func (w *MigrateSubscriptionAccountWorker) SetRiverClient(client *river.Client[*sql.Tx]) {
	w.river = client
}
func (w *MigrateSubscriptionAccountWorker) Work(ctx context.Context, job *river.Job[MigrateSubscriptionAccountArgs]) error {
	if w.db == nil || w.agent == nil || w.river == nil {
		return errors.New("legacy account migration is not configured")
	}
	snapshot, err := loadSubscriptionConvergence(ctx, w.db, job.Args.SubscriptionID)
	if err != nil {
		return err
	}
	rows, err := w.db.QueryContext(ctx, `SELECT id,domain,username,php_version FROM sites WHERE subscription_id=$1 ORDER BY id`, job.Args.SubscriptionID)
	if err != nil {
		return err
	}
	request := types.MigrateSubscriptionAccountReq{SubscriptionID: job.Args.SubscriptionID, Username: snapshot.Account.Username, HomePath: snapshot.Account.HomePath, Policy: snapshot.Account.Policy}
	for rows.Next() {
		var item types.LegacySiteMigration
		if err := rows.Scan(&item.SiteID, &item.Domain, &item.LegacyUsername, &item.PHPVersion); err != nil {
			rows.Close()
			return err
		}
		item.LegacyHome = "/home/" + item.LegacyUsername
		item.LegacyDocroot = item.LegacyHome + "/public_html"
		item.TargetDocroot = snapshot.Account.HomePath + "/domains/" + item.Domain + "/public_html"
		request.Sites = append(request.Sites, item)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if len(request.Sites) == 0 {
		tx, txErr := w.db.BeginTx(ctx, nil)
		if txErr != nil {
			return txErr
		}
		defer tx.Rollback()
		if _, err = tx.ExecContext(ctx, `UPDATE subscription_system_accounts SET migration_status='complete',migrated_at=now(),updated_at=now() WHERE subscription_id=$1`, job.Args.SubscriptionID); err != nil {
			return err
		}
		if _, err = EnqueueSubscriptionConvergenceTx(ctx, tx, w.river, job.Args.SubscriptionID); err != nil {
			return err
		}
		return tx.Commit()
	}
	if _, err = w.db.ExecContext(ctx, `UPDATE subscription_system_accounts SET migration_status='preflight',migration_error='',updated_at=now() WHERE subscription_id=$1 AND migration_status IN('legacy','failed','preflight')`, job.Args.SubscriptionID); err != nil {
		return err
	}
	if _, err = w.db.ExecContext(ctx, `UPDATE subscription_system_accounts SET migration_status='copying',updated_at=now() WHERE subscription_id=$1`, job.Args.SubscriptionID); err != nil {
		return err
	}
	resp, err := w.agent.MigrateSubscriptionAccount(ctx, request)
	if err != nil || !resp.OK {
		if err == nil {
			err = errors.New(resp.Error)
		}
		_, markErr := w.db.ExecContext(ctx, `UPDATE subscription_system_accounts SET migration_status='failed',migration_error=$2,updated_at=now() WHERE subscription_id=$1`, job.Args.SubscriptionID, err.Error())
		return errors.Join(err, markErr)
	}
	var result types.MigrateSubscriptionAccountResult
	if err := json.Unmarshal(resp.Data, &result); err != nil {
		return err
	}
	legacy, _ := json.Marshal(result.LegacyHomes)
	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `UPDATE sites site SET username=account.username,document_root=account.home_path||'/domains/'||site.domain||'/public_html',updated_at=now() FROM subscription_system_accounts account WHERE site.subscription_id=$1 AND account.subscription_id=site.subscription_id`, job.Args.SubscriptionID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE subscription_system_accounts SET migration_status='complete',migration_error='',legacy_homes=$2,migrated_at=now(),cleanup_after=now()+interval '7 days',updated_at=now() WHERE subscription_id=$1`, job.Args.SubscriptionID, legacy); err != nil {
		return err
	}
	if _, err = EnqueueSubscriptionConvergenceTx(ctx, tx, w.river, job.Args.SubscriptionID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO audit_events(actor_user_id,customer_id,subscription_id,action,target_type,target_id,metadata)
SELECT scheduler.id,sub.customer_id,sub.id,'subscription.account_migrated','subscription',sub.id,jsonb_build_object('snapshot_path',$2::text)
FROM subscriptions sub CROSS JOIN LATERAL(SELECT id FROM users WHERE email='scheduler@nakpanel.internal') scheduler WHERE sub.id=$1`, job.Args.SubscriptionID, result.SnapshotPath); err != nil {
		return err
	}
	return tx.Commit()
}

func (w *ConvergePendingSubscriptionsWorker) SetRiverClient(client *river.Client[*sql.Tx]) {
	w.river = client
}

func (w *ConvergePendingSubscriptionsWorker) Work(ctx context.Context, _ *river.Job[ConvergePendingSubscriptionsArgs]) error {
	if w.db == nil || w.river == nil {
		return errors.New("pending subscription convergence is not configured")
	}
	rows, err := w.db.QueryContext(ctx, `SELECT subscription_id,desired_revision FROM subscription_system_accounts
WHERE convergence_status='pending' AND migration_status IN('pending','complete') AND NOT nakpanel_subscription_ending(subscription_id) ORDER BY id LIMIT 100`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, revision int64
		if err := rows.Scan(&id, &revision); err != nil {
			return err
		}
		if _, err := w.river.Insert(ctx, newConvergeSubscriptionArgs(id, revision), nil); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (w *ConvergeSubscriptionWorker) Work(ctx context.Context, job *river.Job[ConvergeSubscriptionArgs]) error {
	if w.db == nil || w.agent == nil || w.river == nil {
		return errors.New("subscription convergence is not configured")
	}
	unlock := lockSubscriptionConvergence(job.Args.SubscriptionID)
	defer unlock()

	var migrationStatus string
	if err := w.db.QueryRowContext(ctx, `SELECT migration_status FROM subscription_system_accounts WHERE subscription_id=$1`, job.Args.SubscriptionID).Scan(&migrationStatus); err != nil {
		return err
	}
	if migrationStatus != "pending" && migrationStatus != "complete" {
		return nil
	}
	snapshot, err := loadSubscriptionConvergence(ctx, w.db, job.Args.SubscriptionID)
	if err != nil {
		return err
	}
	// Shutdown is independent of provisioning: account, PHP, cron, or FTPS
	// failures must not leave a revoked/suspended cache running.
	if snapshot.Valkey != nil && snapshot.Valkey.State != "enabled" {
		if err := convergeValkeyAllocation(ctx, w.db, w.agent, *snapshot.Valkey, snapshot.DesiredRevision, snapshot.ValkeyAllocationError); err != nil {
			if snapshot.Account.State == "suspended" {
				// Both shutdowns are independent. The suspended agent path
				// stops FPM before setup and never publishes active hosting.
				response, hostingErr := w.agent.EnsureSubscriptionAccount(ctx, snapshot.Account)
				if hostingErr == nil && !response.OK {
					hostingErr = fmt.Errorf("agent suspended hosting convergence failed: %s", response.Error)
				}
				err = errors.Join(err, hostingErr, w.reconcileSuspendedManagedDomains(ctx, snapshot.Account))
			}
			return errors.Join(err, w.markAccountConvergence(ctx, job.Args.SubscriptionID, snapshot.DesiredRevision, "failed", err.Error(), 0, snapshot.Account.State))
		}
		snapshot.Valkey = nil
	}
	runtimeCandidates, err := prepareRuntimeGenerations(ctx, w.db, snapshot.Account.Domains)
	if err != nil {
		return err
	}
	resp, err := w.agent.EnsureSubscriptionAccount(ctx, snapshot.Account)
	if err != nil {
		err = errors.Join(err, w.reconcileSuspendedManagedDomains(ctx, snapshot.Account))
		_ = failRuntimeGenerations(ctx, w.db, runtimeCandidates, err.Error())
		return errors.Join(err, w.markAccountConvergence(ctx, job.Args.SubscriptionID, snapshot.DesiredRevision, "failed", err.Error(), 0, snapshot.Account.State))
	}
	if !resp.OK {
		err = fmt.Errorf("agent account convergence failed: %s", resp.Error)
		err = errors.Join(err, w.reconcileSuspendedManagedDomains(ctx, snapshot.Account))
		_ = failRuntimeGenerations(ctx, w.db, runtimeCandidates, err.Error())
		return errors.Join(err, w.markAccountConvergence(ctx, job.Args.SubscriptionID, snapshot.DesiredRevision, "failed", err.Error(), 0, snapshot.Account.State))
	}
	if err = w.reconcileManagedDomains(ctx, snapshot.Account.Domains); err != nil {
		_ = failRuntimeGenerations(ctx, w.db, runtimeCandidates, err.Error())
		return errors.Join(err, w.markAccountConvergence(ctx, job.Args.SubscriptionID, snapshot.DesiredRevision, "failed", err.Error(), 0, snapshot.Account.State))
	}
	if err = activateRuntimeGenerations(ctx, w.db, runtimeCandidates); err != nil {
		return errors.Join(err, w.markAccountConvergence(ctx, job.Args.SubscriptionID, snapshot.DesiredRevision, "failed", err.Error(), 0, snapshot.Account.State))
	}
	var result types.EnsureSubscriptionAccountResult
	if err = json.Unmarshal(resp.Data, &result); err != nil {
		return errors.Join(err, w.markAccountConvergence(ctx, job.Args.SubscriptionID, snapshot.DesiredRevision, "failed", err.Error(), 0, snapshot.Account.State))
	}
	resp, err = w.agent.ApplyScheduledTasks(ctx, types.ApplyScheduledTasksReq{
		SubscriptionID: job.Args.SubscriptionID, Username: snapshot.Account.Username,
		HomePath: snapshot.Account.HomePath, Tasks: snapshot.Account.Tasks,
	})
	if err != nil || !resp.OK {
		if err == nil {
			err = errors.New(resp.Error)
		}
		_, _ = w.db.ExecContext(ctx, `UPDATE scheduled_tasks SET convergence_status='failed',last_error=$2,updated_at=now() WHERE subscription_id=$1`, job.Args.SubscriptionID, err.Error())
		return errors.Join(err, w.markAccountConvergence(ctx, job.Args.SubscriptionID, snapshot.DesiredRevision, "failed", err.Error(), result.LinuxUID, snapshot.Account.State))
	}
	if _, err = w.db.ExecContext(ctx, `UPDATE scheduled_tasks SET convergence_status='in_sync',last_error='',updated_at=now() WHERE subscription_id=$1`, job.Args.SubscriptionID); err != nil {
		return errors.Join(err, w.markAccountConvergence(ctx, job.Args.SubscriptionID, snapshot.DesiredRevision, "failed", err.Error(), result.LinuxUID, snapshot.Account.State))
	}
	if err = convergeFTPSAccounts(ctx, w.db, w.agent); err != nil {
		return errors.Join(err, w.markAccountConvergence(ctx, job.Args.SubscriptionID, snapshot.DesiredRevision, "failed", err.Error(), result.LinuxUID, snapshot.Account.State))
	}
	if w.dnsServiceReconciler != nil {
		if err = w.dnsServiceReconciler.ReconcileSubscriptionDNS(ctx, job.Args.SubscriptionID); err != nil {
			return errors.Join(err, w.markAccountConvergence(ctx, job.Args.SubscriptionID, snapshot.DesiredRevision, "failed", err.Error(), result.LinuxUID, snapshot.Account.State))
		}
	}
	if snapshot.Valkey != nil {
		if valkeyErr := convergeValkeyAllocation(ctx, w.db, w.agent, *snapshot.Valkey, snapshot.DesiredRevision, snapshot.ValkeyAllocationError); valkeyErr != nil {
			return errors.Join(valkeyErr, w.markAccountConvergence(ctx, job.Args.SubscriptionID, snapshot.DesiredRevision, "failed", valkeyErr.Error(), result.LinuxUID, snapshot.Account.State))
		}
	}
	if len(snapshot.Git) > 0 {
		gitAgent, ok := w.agent.(GitConvergenceAgent)
		if !ok {
			err = errors.New("Git convergence is not configured")
			return errors.Join(err, w.markAccountConvergence(ctx, job.Args.SubscriptionID, snapshot.DesiredRevision, "failed", err.Error(), result.LinuxUID, snapshot.Account.State))
		}
		for _, repository := range snapshot.Git {
			var deploymentID sql.NullInt64
			repository.Action = "prepare"
			deploymentErr := w.db.QueryRowContext(ctx, `WITH next AS (
    SELECT id FROM git_deployments WHERE repository_id=$1 AND status IN ('pending','running') AND operation_revision=$2 ORDER BY id LIMIT 1
)
UPDATE git_deployments deployment SET status='running',rollback_revision=repository.deployed_revision
FROM next,git_repositories repository
WHERE deployment.id=next.id AND repository.id=$1
RETURNING deployment.id,deployment.action,deployment.revision,deployment.confirm_overwrite`, repository.RepositoryID, repository.OperationRevision).Scan(&deploymentID, &repository.Action, &repository.Revision, &repository.ConfirmOverwrite)
			if deploymentErr != nil && !errors.Is(deploymentErr, sql.ErrNoRows) {
				return deploymentErr
			}
			if run, _ := gitConvergenceAction(repository.Mode, repository.Automatic, deploymentID.Valid); !run {
				continue
			}
			repository.Deploy = false
			if repository.State != "active" && deploymentID.Valid && repository.Action != "disconnect" {
				_, err = w.db.ExecContext(ctx, `UPDATE git_deployments SET status='failed',output='Git operations are suspended by policy.',finished_at=now() WHERE id=$1`, deploymentID.Int64)
				if err != nil {
					return err
				}
				if _, err = w.db.ExecContext(ctx, `UPDATE git_repositories SET convergence_status='failed',last_error='Git operations are suspended by policy.',updated_at=now() WHERE id=$1 AND operation_revision=$2`, repository.RepositoryID, repository.OperationRevision); err != nil {
					return err
				}
				continue
			}
			gitResult, gitErr := gitAgent.EnsureGitRepository(ctx, gitAgentWorkspaceRequest(repository))
			if gitErr == nil && repository.Action == "fetch" && repository.Automatic && gitResult.FetchedRevision != "" {
				previewReq := repository
				previewReq.Action = "preview"
				previewReq.Revision = gitResult.FetchedRevision
				previewReq.ConfirmOverwrite = false
				preview, previewErr := gitAgent.EnsureGitRepository(ctx, previewReq)
				if previewErr != nil {
					gitErr = previewErr
				} else if len(preview.Conflicts) > 0 || preview.Status == "conflicts" {
					gitResult.Conflicts = preview.Conflicts
					gitResult.Status = "conflicts"
				} else {
					previewReq.Action = "deploy"
					if deploymentID.Valid {
						if _, err = w.db.ExecContext(ctx, `UPDATE git_deployments SET action='deploy',revision=$2 WHERE id=$1 AND operation_revision=$3`, deploymentID.Int64, previewReq.Revision, repository.OperationRevision); err != nil {
							return err
						}
					}
					deployed, deployErr := gitAgent.EnsureGitRepository(ctx, previewReq)
					if deployErr != nil {
						gitErr = deployErr
					} else {
						gitResult.DeployedRevision = deployed.DeployedRevision
						gitResult.PreviousRevision = deployed.PreviousRevision
						gitResult.Revision = deployed.Revision
						gitResult.Conflicts = deployed.Conflicts
						gitResult.Status = deployed.Status
					}
				}
			}
			if gitErr != nil {
				_, _ = w.db.ExecContext(ctx, `UPDATE git_repositories SET convergence_status='failed',last_error=$2,updated_at=now() WHERE id=$1`, repository.RepositoryID, gitErr.Error())
				if deploymentID.Valid {
					_, _ = w.db.ExecContext(ctx, `UPDATE git_deployments SET status='failed',output=$2,finished_at=now() WHERE id=$1`, deploymentID.Int64, truncateConvergenceOutput(gitErr.Error()))
				}
				return errors.Join(gitErr, w.markAccountConvergence(ctx, job.Args.SubscriptionID, snapshot.DesiredRevision, "failed", gitErr.Error(), result.LinuxUID, snapshot.Account.State))
			}
			conflicts, _ := json.Marshal(gitResult.Conflicts)
			if err = persistGitWorkspaceResult(ctx, w.db, repository, gitResult); err != nil {
				return err
			}
			if deploymentID.Valid {
				status := "succeeded"
				if gitResult.Status == "conflicts" {
					status = "failed"
				}
				if _, err = w.db.ExecContext(ctx, `UPDATE git_deployments SET revision=COALESCE(NULLIF($2,''),revision),status=$4,output=$3,finished_at=now() WHERE id=$1`, deploymentID.Int64, gitResult.Revision, string(conflicts), status); err != nil {
					return err
				}
			}
		}
	}
	if len(snapshot.ProtectedDirectories) > 0 {
		protectedAgent, ok := w.agent.(ProtectedDirectoryConvergenceAgent)
		if !ok {
			err = errors.New("protected-directory convergence is not configured")
			return errors.Join(err, w.markAccountConvergence(ctx, job.Args.SubscriptionID, snapshot.DesiredRevision, "failed", err.Error(), result.LinuxUID, snapshot.Account.State))
		}
		for _, siteConfig := range snapshot.ProtectedDirectories {
			if _, protectedErr := protectedAgent.EnsureProtectedDirectories(ctx, siteConfig); protectedErr != nil {
				return errors.Join(protectedErr, w.markAccountConvergence(ctx, job.Args.SubscriptionID, snapshot.DesiredRevision, "failed", protectedErr.Error(), result.LinuxUID, snapshot.Account.State))
			}
		}
	}
	if snapshot.MailDomainCount > 0 {
		// Mail is reconciled node-wide (one Stalwart config covers every
		// hosted domain), so hand off to the configure_mail singleton.
		if _, err = w.river.Insert(ctx, NewConfigureMailArgs(), nil); err != nil {
			return errors.Join(err, w.markAccountConvergence(ctx, job.Args.SubscriptionID, snapshot.DesiredRevision, "failed", err.Error(), result.LinuxUID, snapshot.Account.State))
		}
	}
	return w.markAccountConvergence(ctx, job.Args.SubscriptionID, snapshot.DesiredRevision, "in_sync", "", result.LinuxUID, snapshot.Account.State)
}

func gitConvergenceAction(mode string, automatic, hasPendingDeployment bool) (runAgent, deploy bool) {
	deploy = hasPendingDeployment
	return (mode == "hosted" || mode == "remote") && hasPendingDeployment, deploy
}

func truncateConvergenceOutput(value string) string {
	value = strings.TrimSpace(value)
	if len(value) > 8192 {
		return value[:8192]
	}
	return value
}

type convergenceSnapshot struct {
	DesiredRevision       int64
	Account               types.EnsureSubscriptionAccountReq
	MailDomainCount       int
	Valkey                *types.EnsureValkeyReq
	ValkeyAllocationError error
	Git                   []types.EnsureGitRepositoryReq
	ProtectedDirectories  []types.EnsureProtectedDirectoriesReq
}

func effectiveValkeyState(accountState, desiredState string, policy types.HostingPolicy) string {
	if valkeyDisabledByPolicy(policy) {
		return "disabled"
	}
	if desiredState != "enabled" {
		return "disabled"
	}
	if accountState == "active" {
		return "enabled"
	}
	return "suspended"
}

func effectiveFTPSAccountEnabled(lifecycleEnabled bool, policy types.HostingPolicy) bool {
	return lifecycleEnabled && policy.Permissions.FTPS && policy.Access.FTPSEnabled
}

func loadSubscriptionConvergence(ctx context.Context, db *sql.DB, subscriptionID int64) (convergenceSnapshot, error) {
	if subscriptionID <= 0 {
		return convergenceSnapshot{}, errors.New("subscription id is required")
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return convergenceSnapshot{}, err
	}
	defer tx.Rollback()
	snapshot := convergenceSnapshot{}
	var account types.EnsureSubscriptionAccountReq
	var desiredState string
	err = tx.QueryRowContext(ctx, `SELECT account.subscription_id,account.username,account.home_path,account.desired_revision,
CASE WHEN sub.status='active' AND customer.status='active'
          AND (customer.reseller_id IS NULL OR (
              reseller.status='active' AND EXISTS (
                  SELECT 1 FROM reseller_subscriptions allocation
                  WHERE allocation.reseller_id=customer.reseller_id AND allocation.status='active'
              )
          ))
     THEN account.desired_state ELSE 'suspended' END
FROM subscription_system_accounts account
JOIN subscriptions sub ON sub.id=account.subscription_id
JOIN customers customer ON customer.id=sub.customer_id
LEFT JOIN reseller_accounts reseller ON reseller.id=customer.reseller_id
	WHERE account.subscription_id=$1`, subscriptionID).Scan(&account.SubscriptionID, &account.Username, &account.HomePath, &snapshot.DesiredRevision, &desiredState)
	if err != nil {
		return convergenceSnapshot{}, err
	}
	account.State = desiredState
	entitlements, err := readSubscriptionEntitlementsTx(ctx, tx, subscriptionID)
	if err != nil {
		return convergenceSnapshot{}, err
	}
	base := controlpolicy.DefaultFromEntitlements(entitlements)
	var storedPolicy, subscriptionPatch []byte
	err = tx.QueryRowContext(ctx, `SELECT e.hosting_policy,COALESCE(o.policy_patch,'{}'::jsonb)
FROM subscription_entitlements e LEFT JOIN subscription_policy_overrides o ON o.subscription_id=e.subscription_id
WHERE e.subscription_id=$1`, subscriptionID).Scan(&storedPolicy, &subscriptionPatch)
	if err != nil {
		return convergenceSnapshot{}, err
	}
	if hasConfiguredPolicy(storedPolicy) {
		var configured types.HostingPolicy
		if err := json.Unmarshal(storedPolicy, &configured); err != nil {
			return convergenceSnapshot{}, err
		}
		base = configured
	}
	account.Policy, err = controlpolicy.Resolve(base, subscriptionPatch, nil)
	if err != nil {
		return convergenceSnapshot{}, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT site.id,site.domain,site.document_root,
CASE WHEN $2='active' AND site.desired_status='active' THEN 'active' ELSE 'suspended' END,
COALESCE(o.policy_patch,'{}'::jsonb),
CASE WHEN site.tls_status='active' THEN site.tls_cert_path ELSE '' END,
CASE WHEN site.tls_status='active' THEN site.tls_key_path ELSE '' END,
(site.tls_status='active' AND site.desired_https_redirect),site.php_version,site.desired_php_version,
COALESCE(application.hosting_mode,'classic'),COALESCE(application.active_deployment_id,0),site.web_mode,site.web_target
FROM sites site LEFT JOIN site_policy_overrides o ON o.site_id=site.id
LEFT JOIN php_applications application ON application.site_id=site.id AND application.subscription_id=site.subscription_id
WHERE site.subscription_id=$1 AND site.removal_state='none' ORDER BY site.id`, subscriptionID, desiredState)
	if err != nil {
		return convergenceSnapshot{}, err
	}
	for rows.Next() {
		var domain types.SubscriptionDomain
		var sitePatch []byte
		if err := rows.Scan(&domain.SiteID, &domain.Domain, &domain.DocumentRoot, &domain.State, &sitePatch, &domain.TLSCertPath, &domain.TLSKeyPath, &domain.HTTPSRedirect, &domain.CurrentPHPVersion, &domain.DesiredPHPVersion, &domain.HostingMode, &domain.ActiveDeploymentID, &domain.Delivery.Mode, &domain.Delivery.Target); err != nil {
			rows.Close()
			return convergenceSnapshot{}, err
		}
		domain.Policy, err = controlpolicy.Resolve(account.Policy, nil, sitePatch)
		if err != nil {
			rows.Close()
			return convergenceSnapshot{}, fmt.Errorf("site %d policy: %w", domain.SiteID, err)
		}
		if !domain.Policy.Permissions.Hosting {
			domain.State = "suspended"
		}
		account.Domains = append(account.Domains, domain)
	}
	if err := rows.Close(); err != nil {
		return convergenceSnapshot{}, err
	}
	rows, err = tx.QueryContext(ctx, `SELECT id,name,public_key,relative_root,enabled FROM sftp_access_identities WHERE subscription_id=$1 ORDER BY id`, subscriptionID)
	if err != nil {
		return convergenceSnapshot{}, err
	}
	for rows.Next() {
		var identity types.SFTPAccessIdentity
		if err := rows.Scan(&identity.ID, &identity.Name, &identity.PublicKey, &identity.RelativeRoot, &identity.Enabled); err != nil {
			rows.Close()
			return convergenceSnapshot{}, err
		}
		identity.Enabled = identity.Enabled && desiredState == "active" && account.Policy.Permissions.SFTP
		if strings.HasPrefix(identity.RelativeRoot, "domains/") {
			domain := strings.Split(strings.TrimPrefix(identity.RelativeRoot, "domains/"), "/")[0]
			for _, current := range account.Domains {
				if current.Domain == domain {
					identity.SiteID = current.SiteID
					break
				}
			}
		}
		account.SFTPIdentities = append(account.SFTPIdentities, identity)
	}
	rows.Close()
	rows, err = tx.QueryContext(ctx, `SELECT task.id,COALESCE(task.site_id,0),COALESCE(site.domain,''),task.name,task.schedule,task.command,task.working_directory,task.timeout_seconds,task.enabled,task.kind,task.url,task.script_path,task.timezone
FROM scheduled_tasks task LEFT JOIN sites site ON site.id=task.site_id WHERE task.subscription_id=$1 AND (task.site_id IS NULL OR site.removal_state='none') ORDER BY task.id`, subscriptionID)
	if err != nil {
		return convergenceSnapshot{}, err
	}
	for rows.Next() {
		var task types.ScheduledTask
		if err := rows.Scan(&task.ID, &task.SiteID, &task.Domain, &task.Name, &task.Schedule, &task.Command, &task.WorkingDirectory, &task.TimeoutSeconds, &task.Enabled, &task.Kind, &task.URL, &task.Script, &task.Timezone); err != nil {
			rows.Close()
			return convergenceSnapshot{}, err
		}
		task.Enabled = task.Enabled && desiredState == "active" && account.Policy.Permissions.ScheduledTasks
		account.Tasks = append(account.Tasks, task)
	}
	rows.Close()
	snapshot.Account = account
	var valkey types.EnsureValkeyReq
	err = tx.QueryRowContext(ctx, `SELECT instance.subscription_id,account.username,instance.desired_state,
instance.memory_mb,instance.max_clients,instance.idle_timeout_seconds,instance.cpu_percent,instance.process_limit,instance.acl_hash,instance.flush_requested
FROM valkey_instances instance JOIN subscription_system_accounts account ON account.subscription_id=instance.subscription_id
WHERE instance.subscription_id=$1`, subscriptionID).Scan(
		&valkey.SubscriptionID, &valkey.Username, &valkey.State, &valkey.MemoryMB, &valkey.MaxClients,
		&valkey.IdleTimeout, &valkey.CPUPercent, &valkey.ProcessLimit, &valkey.ACLHash, &valkey.Flush,
	)
	if err == nil {
		var capacity, committed int
		if err = tx.QueryRowContext(ctx, `SELECT valkey_capacity_mb FROM settings WHERE id`).Scan(&capacity); err != nil {
			return convergenceSnapshot{}, err
		}
		headroom := -1
		if capacity > 0 {
			if err = tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(memory_mb),0) FROM valkey_instances WHERE desired_state='enabled' AND subscription_id<>$1`, subscriptionID).Scan(&committed); err != nil {
				return convergenceSnapshot{}, err
			}
			headroom = max(0, capacity-committed)
		}
		valkey, snapshot.ValkeyAllocationError = boundedValkeyRequest(desiredState, valkey, account.Policy, headroom)
		snapshot.Valkey = &valkey
	} else if !errors.Is(err, sql.ErrNoRows) {
		return convergenceSnapshot{}, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM mail_domains WHERE subscription_id=$1`, subscriptionID).Scan(&snapshot.MailDomainCount); err != nil {
		return convergenceSnapshot{}, err
	}
	rows, err = tx.QueryContext(ctx, `SELECT repository.id,site.id,account.username,site.domain,repository.mode,
repository.remote_url,repository.branch,repository.deploy_target,repository.automatic,repository.known_host_key,repository.operation_revision,
CASE WHEN $2='active' AND site.desired_status='active' THEN 'active' ELSE 'suspended' END
FROM git_repositories repository
JOIN sites site ON site.id=repository.site_id
JOIN subscription_system_accounts account ON account.subscription_id=site.subscription_id
WHERE site.subscription_id=$1 AND site.removal_state='none' AND (repository.connection_status<>'disconnected' OR EXISTS(SELECT 1 FROM git_deployments operation WHERE operation.repository_id=repository.id AND operation.status IN ('pending','running'))) ORDER BY repository.id`, subscriptionID, desiredState)
	if err != nil {
		return convergenceSnapshot{}, err
	}
	for rows.Next() {
		var item types.EnsureGitRepositoryReq
		if err := rows.Scan(&item.RepositoryID, &item.SiteID, &item.Username, &item.Domain, &item.Mode,
			&item.RemoteURL, &item.Branch, &item.DeployTarget, &item.Automatic, &item.KnownHostKey, &item.OperationRevision, &item.State); err != nil {
			rows.Close()
			return convergenceSnapshot{}, err
		}
		if !account.Policy.Permissions.Git {
			item.State = "suspended"
		}
		snapshot.Git = append(snapshot.Git, item)
	}
	if err := rows.Close(); err != nil {
		return convergenceSnapshot{}, err
	}
	for _, domain := range account.Domains {
		item := types.EnsureProtectedDirectoriesReq{
			SiteID: domain.SiteID, Username: account.Username, Domain: domain.Domain,
		}
		protectedRows, queryErr := tx.QueryContext(ctx, `SELECT id,relative_path,realm,username,password_hash,enabled
FROM protected_directories WHERE site_id=$1 ORDER BY id`, domain.SiteID)
		if queryErr != nil {
			return convergenceSnapshot{}, queryErr
		}
		for protectedRows.Next() {
			var directory types.EnsureProtectedDirectory
			if scanErr := protectedRows.Scan(&directory.ID, &directory.Path, &directory.Realm, &directory.Username, &directory.PasswordHash, &directory.Enabled); scanErr != nil {
				protectedRows.Close()
				return convergenceSnapshot{}, scanErr
			}
			item.Directories = append(item.Directories, directory)
		}
		if rowsErr := protectedRows.Close(); rowsErr != nil {
			return convergenceSnapshot{}, rowsErr
		}
		snapshot.ProtectedDirectories = append(snapshot.ProtectedDirectories, item)
	}
	if err := tx.Commit(); err != nil {
		return convergenceSnapshot{}, err
	}
	return snapshot, nil
}

func hasConfiguredPolicy(raw []byte) bool {
	var value map[string]json.RawMessage
	return json.Unmarshal(raw, &value) == nil && (len(value) > 1 || value["resources"] != nil)
}

func (w *ConvergeSubscriptionWorker) markAccountConvergence(ctx context.Context, subscriptionID, desiredRevision int64, status, message string, uid int, effectiveState string) error {
	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	applied, err := updateAccountConvergenceTx(ctx, tx, subscriptionID, desiredRevision, status, message, uid, effectiveState)
	if err != nil {
		return err
	}
	if !applied {
		var currentRevision int64
		if err = tx.QueryRowContext(ctx, `SELECT desired_revision FROM subscription_system_accounts WHERE subscription_id=$1 FOR UPDATE`, subscriptionID).Scan(&currentRevision); err != nil {
			return err
		}
		if _, err = w.river.InsertTx(ctx, tx, newConvergeSubscriptionArgs(subscriptionID, currentRevision), nil); err != nil {
			return err
		}
		if err = wakeSubscriptionConvergenceTx(ctx, tx, subscriptionID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func updateAccountConvergenceTx(ctx context.Context, tx *sql.Tx, subscriptionID, desiredRevision int64, status, message string, uid int, effectiveState string) (bool, error) {
	appliedState := "failed"
	if status == "in_sync" {
		if effectiveState != "active" && effectiveState != "suspended" {
			return false, fmt.Errorf("unsupported applied account state %q", effectiveState)
		}
		appliedState = effectiveState
	}
	result, err := tx.ExecContext(ctx, `UPDATE subscription_system_accounts
SET linux_uid=CASE WHEN $5>0 THEN $5 ELSE linux_uid END,applied_state=$3,convergence_status=$4,
    applied_revision=$2,last_error=$6,updated_at=now()
WHERE subscription_id=$1 AND desired_revision=$2`,
		subscriptionID, desiredRevision, appliedState, status, uid, strings.TrimSpace(message))
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	return affected == 1, err
}

// EnqueueSubscriptionConvergenceTx advances desired state and queues that exact
// revision in the same transaction. A worker may only acknowledge this revision.
func EnqueueSubscriptionConvergenceTx(ctx context.Context, tx *sql.Tx, client *river.Client[*sql.Tx], subscriptionID int64) (int64, error) {
	var revision int64
	err := tx.QueryRowContext(ctx, `UPDATE subscription_system_accounts
SET desired_revision=desired_revision+1,convergence_status='pending',last_error='',updated_at=now()
WHERE subscription_id=$1
RETURNING desired_revision`, subscriptionID).Scan(&revision)
	if err != nil {
		return 0, err
	}
	if client == nil {
		return revision, nil
	}
	if _, err = client.InsertTx(ctx, tx, newConvergeSubscriptionArgs(subscriptionID, revision), nil); err != nil {
		return 0, err
	}
	if err = wakeSubscriptionConvergenceTx(ctx, tx, subscriptionID); err != nil {
		return 0, err
	}
	return revision, nil
}

func prepareRuntimeGenerations(ctx context.Context, db *sql.DB, domains []types.SubscriptionDomain) ([]int64, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	candidates := make([]int64, 0, len(domains))
	for _, domain := range domains {
		if domain.HostingMode == types.PHPHostingModeManaged {
			continue
		}
		version, versionErr := domain.RuntimePHPVersion()
		if versionErr != nil {
			return nil, versionErr
		}
		runtimePolicy := domain.Policy
		runtimePolicy.PHP.DefaultVersion = version
		policyJSON, marshalErr := json.Marshal(runtimePolicy)
		if marshalErr != nil {
			return nil, marshalErr
		}
		webJSON, marshalErr := json.Marshal(domain.Policy.Web)
		if marshalErr != nil {
			return nil, marshalErr
		}
		phpJSON, marshalErr := json.Marshal(runtimePolicy.PHP)
		if marshalErr != nil {
			return nil, marshalErr
		}
		nginxHash := fmt.Sprintf("%x", sha256.Sum256(webJSON))
		phpHash := fmt.Sprintf("%x", sha256.Sum256(phpJSON))
		var id int64
		err = tx.QueryRowContext(ctx, `SELECT id FROM site_runtime_generations
WHERE site_id=$1 AND nginx_sha256=$2 AND php_sha256=$3 AND status IN ('candidate','active')
ORDER BY CASE status WHEN 'active' THEN 0 ELSE 1 END,id DESC LIMIT 1`,
			domain.SiteID, nginxHash, phpHash,
		).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			err = tx.QueryRowContext(ctx, `INSERT INTO site_runtime_generations(
site_id,generation,php_version,policy,nginx_sha256,php_sha256,status)
SELECT $1,COALESCE(MAX(generation),0)+1,$2,$3,$4,$5,'candidate'
FROM site_runtime_generations WHERE site_id=$1
RETURNING id`, domain.SiteID, version, policyJSON, nginxHash, phpHash).Scan(&id)
		}
		if err != nil {
			return nil, err
		}
		var status string
		if err = tx.QueryRowContext(ctx, `SELECT status FROM site_runtime_generations WHERE id=$1`, id).Scan(&status); err != nil {
			return nil, err
		}
		if status == "candidate" {
			candidates = append(candidates, id)
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return candidates, nil
}

func activateRuntimeGenerations(ctx context.Context, db *sql.DB, candidates []int64) error {
	if len(candidates) == 0 {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, id := range candidates {
		var siteID int64
		if err = tx.QueryRowContext(ctx, `SELECT site_id FROM site_runtime_generations WHERE id=$1 AND status='candidate' FOR UPDATE`, id).Scan(&siteID); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE site_runtime_generations SET status='retired' WHERE site_id=$1 AND status='active'`, siteID); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE site_runtime_generations SET status='active',last_error='',activated_at=now() WHERE id=$1`, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func failRuntimeGenerations(ctx context.Context, db *sql.DB, candidates []int64, message string) error {
	for _, id := range candidates {
		if _, err := db.ExecContext(ctx, `UPDATE site_runtime_generations SET status='failed',last_error=$2 WHERE id=$1 AND status='candidate'`, id, truncateConvergenceOutput(message)); err != nil {
			return err
		}
	}
	return nil
}

func wakeSubscriptionConvergenceTx(ctx context.Context, tx *sql.Tx, subscriptionID int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE river_job SET state='available',scheduled_at=now()
WHERE kind='converge_subscription' AND args->>'subscription_id'=CAST($1 AS bigint)::text AND state IN ('retryable','scheduled')`, subscriptionID)
	return err
}
