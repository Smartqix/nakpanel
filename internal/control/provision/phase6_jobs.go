package provision

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/nakroteck/nakpanel/internal/hostpg"
	"time"

	controlquota "github.com/nakroteck/nakpanel/internal/control/quota"
	"github.com/nakroteck/nakpanel/internal/types"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

type CreateBackupArgs struct {
	MaxArchiveBytes int64           `json:"-"`
	HostingPG       []hostpg.Target `json:"hosting_postgresql,omitempty"`
	BackupID        int64           `json:"backup_id" river:"unique"`
	SiteID          int64           `json:"site_id,omitempty"`
	SubscriptionID  int64           `json:"subscription_id,omitempty"`
	CustomerID      int64           `json:"customer_id,omitempty"`
	ActorUserID     int64           `json:"actor_user_id,omitempty"`
	Automated       bool            `json:"automated,omitempty"`
	Domain          string          `json:"domain"`
	Username        string          `json:"username"`
	Docroot         string          `json:"docroot"`
	Databases       []string        `json:"databases"`
}

func (CreateBackupArgs) Kind() string { return "create_backup" }

func (CreateBackupArgs) InsertOpts() river.InsertOpts {
	opts := activeUniqueOpts()
	// Serialize archive creation so two jobs cannot spend the same storage budget.
	opts.Queue = "backup"
	return opts
}

type ConfigureWebmailArgs struct {
	WebmailID int64  `json:"webmail_id" river:"unique"`
	Domain    string `json:"domain"`
	Hostname  string `json:"hostname"`
}

func (ConfigureWebmailArgs) Kind() string { return "configure_webmail" }

func (ConfigureWebmailArgs) InsertOpts() river.InsertOpts { return activeUniqueOpts() }

type RestoreBackupArgs struct {
	SiteID         int64    `json:"site_id,omitempty"`
	SubscriptionID int64    `json:"subscription_id,omitempty"`
	RestoreID      int64    `json:"restore_id" river:"unique"`
	SafetyBackupID int64    `json:"safety_backup_id,omitempty"`
	BackupID       int64    `json:"backup_id"`
	Domain         string   `json:"domain"`
	Username       string   `json:"username"`
	Docroot        string   `json:"docroot"`
	ArchivePath    string   `json:"archive_path"`
	SHA256         string   `json:"sha256,omitempty"`
	Databases      []string `json:"databases"`
}

func (RestoreBackupArgs) Kind() string { return "restore_backup" }

func (RestoreBackupArgs) InsertOpts() river.InsertOpts {
	opts := activeUniqueOpts()
	opts.Queue = "heavy"
	// A restore replaces live files, so nothing may start it a second time: not
	// an error, and not a panel that stopped half way.
	opts.MaxAttempts = 1
	return opts
}

type ConfigureDNSZoneArgs struct {
	ZoneID          int64             `json:"zone_id" river:"unique"`
	DesiredRevision int64             `json:"desired_revision,omitempty" river:"unique"`
	Bulk            bool              `json:"bulk,omitempty"`
	Domain          string            `json:"domain,omitempty"`
	Address         string            `json:"address,omitempty"`
	Serial          int64             `json:"serial,omitempty"`
	Records         []types.DNSRecord `json:"records,omitempty"`
}

func (ConfigureDNSZoneArgs) Kind() string { return "configure_dns_zone" }

func (args ConfigureDNSZoneArgs) InsertOpts() river.InsertOpts {
	opts := activeUniqueOpts()
	if args.Bulk {
		opts.Queue = "system"
	}
	return opts
}

type ReconcileSystemArgs struct {
	RunID       int64                        `json:"run_id"`
	ScopeKey    string                       `json:"scope_key" river:"unique"`
	ActorUserID int64                        `json:"actor_user_id,omitempty"`
	Automated   bool                         `json:"automated,omitempty"`
	Sites       []types.ReconcileSiteReq     `json:"sites"`
	Databases   []types.ReconcileDatabaseReq `json:"databases,omitempty"`
}

func (ReconcileSystemArgs) Kind() string { return "reconcile_system" }

func (ReconcileSystemArgs) InsertOpts() river.InsertOpts { return activeUniqueOpts() }

func activeUniqueOpts() river.InsertOpts {
	return river.InsertOpts{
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

type AgentBackupClient interface {
	CreateBackup(ctx context.Context, req types.CreateBackupReq) (types.Response, error)
}

type AgentRestoreClient interface {
	RestoreBackup(ctx context.Context, req types.RestoreBackupReq) (types.Response, error)
}

type AgentWebmailClient interface {
	ConfigureWebmail(ctx context.Context, req types.ConfigureWebmailReq) (types.Response, error)
}

type AgentDNSClient interface {
	ConfigureDNSZone(ctx context.Context, req types.ConfigureDNSZoneReq) (types.Response, error)
}

type AgentReconciliationClient interface {
	ReconcileSystem(ctx context.Context, req types.ReconcileSystemReq) (types.Response, error)
}

type ReconcileIntentRefresher interface {
	RefreshReconcileIntent(context.Context, ReconcileSystemArgs) (ReconcileSystemArgs, error)
}

type Phase6StatusStore interface {
	MarkBackupActive(ctx context.Context, id int64, result types.CreateBackupResult, databaseNames []string) error
	MarkBackupFailed(ctx context.Context, id int64, message string) error
	MarkWebmailActive(ctx context.Context, id int64, result types.ConfigureWebmailResult) error
	MarkWebmailFailed(ctx context.Context, id int64, message string) error
	MarkDNSActive(ctx context.Context, id int64, result types.ConfigureDNSZoneResult) error
	MarkDNSFailed(ctx context.Context, id int64, message string) error
	MarkReconcileActive(ctx context.Context, id int64, result types.ReconcileSystemResult) error
	MarkReconcileFailed(ctx context.Context, id int64, message string) error
}

type DNSIntentStore interface {
	DNSZoneRequest(context.Context, int64) (types.ConfigureDNSZoneReq, error)
	MarkDNSRevisionFailed(context.Context, int64, int64, string) error
}

type AutomatedReporter interface {
	ReportCertificate(context.Context, IssueCertArgs, error) error
	ReportBackup(context.Context, CreateBackupArgs, error) error
	ReportReconcile(context.Context, ReconcileSystemArgs, *types.ReconcileSystemResult, error) error
}

type CreateBackupWorker struct {
	river.WorkerDefaults[CreateBackupArgs]
	agent    AgentBackupClient
	store    BackupStatusStore
	reporter AutomatedReporter
}

type BackupStatusStore interface {
	Phase6StatusStore
	RefreshBackupIntent(context.Context, CreateBackupArgs) (CreateBackupArgs, error)
}

func NewCreateBackupWorker(agent AgentBackupClient, store BackupStatusStore, reporters ...AutomatedReporter) *CreateBackupWorker {
	w := &CreateBackupWorker{agent: agent, store: store}
	if len(reporters) > 0 {
		w.reporter = reporters[0]
	}
	return w
}

// archiveTimeout covers a large website with its databases. The default of one
// minute stopped healthy backups and restores half way.
const archiveTimeout = 2 * time.Hour

func (*CreateBackupWorker) Timeout(*river.Job[CreateBackupArgs]) time.Duration { return archiveTimeout }

// settle gives the outcome of a job its own few seconds, so it is recorded even
// when the job itself ran out of time or the panel is stopping.
func settle(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
}

func (w *CreateBackupWorker) Work(ctx context.Context, job *river.Job[CreateBackupArgs]) error {
	if w.store == nil {
		return errors.New("backup intent store is unavailable")
	}
	args, err := w.store.RefreshBackupIntent(ctx, job.Args)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, controlquota.ErrNoActiveSubscription) || errors.Is(err, controlquota.ErrExceeded) || errors.Is(err, controlquota.ErrSiteRemoving) || errors.Is(err, controlquota.ErrSubscriptionTerminating) {
			cause := errors.New("backup creation is no longer authorized by current intent")
			return river.JobCancel(errors.Join(cause, w.markBackupFailed(ctx, job.Args.BackupID, cause.Error())))
		}
		return err
	}
	if w.agent == nil {
		return errors.New("agent backup client is not configured")
	}
	resp, err := w.agent.CreateBackup(ctx, types.CreateBackupReq{
		SiteID: args.SiteID, SubscriptionID: args.SubscriptionID, MaxArchiveBytes: args.MaxArchiveBytes,
		Domain:    args.Domain,
		Username:  args.Username,
		Docroot:   args.Docroot,
		Databases: args.Databases, HostingPG: args.HostingPG,
	})
	if err != nil {
		return errors.Join(err, w.markBackupFailed(ctx, args.BackupID, err.Error()), w.reportBackup(ctx, args, err))
	}
	var result types.CreateBackupResult
	if err := decodeAgentResult(resp, &result); err != nil {
		return errors.Join(err, w.markBackupFailed(ctx, args.BackupID, err.Error()), w.reportBackup(ctx, args, err))
	}
	done, cancel := settle(ctx)
	defer cancel()
	if err := w.store.MarkBackupActive(done, args.BackupID, result, append([]string(nil), args.Databases...)); err != nil {
		return err
	}
	if w.reporter != nil {
		if err := w.reporter.ReportBackup(done, args, nil); err != nil {
			return err
		}
	}
	return nil
}

func (w *CreateBackupWorker) reportBackup(ctx context.Context, args CreateBackupArgs, err error) error {
	if w.reporter != nil {
		done, cancel := settle(ctx)
		defer cancel()
		return w.reporter.ReportBackup(done, args, err)
	}
	return nil
}

func (w *CreateBackupWorker) markBackupFailed(ctx context.Context, id int64, message string) error {
	done, cancel := settle(ctx)
	defer cancel()
	return w.store.MarkBackupFailed(done, id, message)
}

type RestoreBackupWorker struct {
	river.WorkerDefaults[RestoreBackupArgs]
	agent AgentRestoreClient
	store *SQLPhase6StatusStore
}

func NewRestoreBackupWorker(agent AgentRestoreClient, store *SQLPhase6StatusStore) *RestoreBackupWorker {
	return &RestoreBackupWorker{agent: agent, store: store}
}

func (*RestoreBackupWorker) Timeout(*river.Job[RestoreBackupArgs]) time.Duration {
	return archiveTimeout
}

func (w *RestoreBackupWorker) Work(ctx context.Context, job *river.Job[RestoreBackupArgs]) error {
	if w.store == nil {
		return river.JobCancel(errors.New("restore store is not configured"))
	}
	if w.agent == nil {
		return w.giveUp(ctx, job.Args.RestoreID, false, errors.New("agent restore client is not configured"))
	}
	if job.Args.SafetyBackupID > 0 {
		status, err := w.store.BackupStatus(ctx, job.Args.SafetyBackupID)
		if err != nil {
			return w.giveUp(ctx, job.Args.RestoreID, false, fmt.Errorf("nothing was restored: %w", err))
		}
		switch status {
		case "active":
		case "pending":
			return river.JobSnooze(3 * time.Second)
		default:
			return w.giveUp(ctx, job.Args.RestoreID, false, ErrSafetyBackupFailed)
		}
	}
	req, err := w.store.RestoreJobRequest(ctx, job.Args)
	if errors.Is(err, errRestoreAlreadyHandled) {
		return river.JobCancel(err)
	}
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, controlquota.ErrSiteRemoving) {
		return w.giveUp(ctx, job.Args.RestoreID, false, errors.New("restore target is missing or inactive; select a current website"))
	}
	if err != nil {
		return w.giveUp(ctx, job.Args.RestoreID, false, fmt.Errorf("nothing was restored: %w", err))
	}
	resp, err := w.agent.RestoreBackup(ctx, req)
	if err != nil {
		return w.giveUp(ctx, job.Args.RestoreID, true, err)
	}
	var result types.RestoreBackupResult
	if err := decodeAgentResult(resp, &result); err != nil {
		return w.giveUp(ctx, job.Args.RestoreID, true, err)
	}
	done, cancel := settle(ctx)
	defer cancel()
	return w.store.MarkRestoreActive(done, job.Args.RestoreID, result)
}

// ErrSafetyBackupFailed stops a restore before anything is replaced.
var ErrSafetyBackupFailed = errors.New("the backup of the current site failed, so the restore did not start")

// giveUp records the failure and stops. A restore replaces live files, so it
// never runs again by itself: a retry hours later could undo newer work.
func (w *RestoreBackupWorker) giveUp(ctx context.Context, id int64, dispatched bool, cause error) error {
	done, cancel := settle(ctx)
	defer cancel()
	cause = errors.Join(cause, w.store.markRestoreFailed(done, id, dispatched, cause.Error()))
	return river.JobCancel(cause)
}

type ConfigureWebmailWorker struct {
	river.WorkerDefaults[ConfigureWebmailArgs]
	agent AgentWebmailClient
	store Phase6StatusStore
	dns   interface {
		ReconcileSiteDNS(context.Context, int64) error
	}
}

func (w *ConfigureWebmailWorker) SetDNSServiceReconciler(reconciler interface {
	ReconcileSiteDNS(context.Context, int64) error
}) {
	w.dns = reconciler
}

func NewConfigureWebmailWorker(agent AgentWebmailClient, store Phase6StatusStore) *ConfigureWebmailWorker {
	return &ConfigureWebmailWorker{agent: agent, store: store}
}

func (w *ConfigureWebmailWorker) Work(ctx context.Context, job *river.Job[ConfigureWebmailArgs]) error {
	if w.agent == nil {
		return errors.New("agent webmail client is not configured")
	}
	req := types.ConfigureWebmailReq{Domain: job.Args.Domain, Hostname: job.Args.Hostname}
	if intents, ok := w.store.(interface {
		WebmailRequest(context.Context, int64) (types.ConfigureWebmailReq, error)
	}); ok {
		var err error
		req, err = intents.WebmailRequest(ctx, job.Args.WebmailID)
		if errors.Is(err, sql.ErrNoRows) {
			return river.JobCancel(errors.New("webmail website is inactive, missing or being removed"))
		}
		if err != nil {
			return err
		}
	}
	resp, err := w.agent.ConfigureWebmail(ctx, req)
	if err != nil {
		w.markWebmailFailed(ctx, job.Args.WebmailID, err.Error())
		return err
	}
	var result types.ConfigureWebmailResult
	if err := decodeAgentResult(resp, &result); err != nil {
		w.markWebmailFailed(ctx, job.Args.WebmailID, err.Error())
		return err
	}
	if w.store != nil {
		if err := w.store.MarkWebmailActive(ctx, job.Args.WebmailID, result); err != nil {
			return err
		}
	}
	if w.dns != nil && req.SiteID > 0 {
		return w.dns.ReconcileSiteDNS(ctx, req.SiteID)
	}
	return nil
}

func (w *ConfigureWebmailWorker) markWebmailFailed(ctx context.Context, id int64, message string) {
	if w.store != nil {
		_ = w.store.MarkWebmailFailed(ctx, id, message)
	}
}

type ConfigureDNSZoneWorker struct {
	river.WorkerDefaults[ConfigureDNSZoneArgs]
	agent AgentDNSClient
	store Phase6StatusStore
}

func NewConfigureDNSZoneWorker(agent AgentDNSClient, store Phase6StatusStore) *ConfigureDNSZoneWorker {
	return &ConfigureDNSZoneWorker{agent: agent, store: store}
}

func (w *ConfigureDNSZoneWorker) Work(ctx context.Context, job *river.Job[ConfigureDNSZoneArgs]) error {
	if w.agent == nil {
		return errors.New("agent dns client is not configured")
	}
	req := types.ConfigureDNSZoneReq{
		ZoneID: job.Args.ZoneID, DesiredRevision: job.Args.DesiredRevision,
		Domain: job.Args.Domain, Address: job.Args.Address, Serial: job.Args.Serial, Records: job.Args.Records,
	}
	if intents, ok := w.store.(DNSIntentStore); ok {
		var err error
		req, err = intents.DNSZoneRequest(ctx, job.Args.ZoneID)
		if err != nil {
			return err
		}
	}
	resp, err := w.agent.ConfigureDNSZone(ctx, req)
	if err != nil {
		w.markDNSFailed(ctx, job.Args.ZoneID, req.DesiredRevision, err.Error())
		return err
	}
	var result types.ConfigureDNSZoneResult
	if err := decodeAgentResult(resp, &result); err != nil {
		w.markDNSFailed(ctx, job.Args.ZoneID, req.DesiredRevision, err.Error())
		return err
	}
	result.DesiredRevision = req.DesiredRevision
	result.Mode = req.Mode
	if w.store != nil {
		return w.store.MarkDNSActive(ctx, job.Args.ZoneID, result)
	}
	return nil
}

func (w *ConfigureDNSZoneWorker) markDNSFailed(ctx context.Context, id, desiredRevision int64, message string) {
	if intents, ok := w.store.(DNSIntentStore); ok {
		_ = intents.MarkDNSRevisionFailed(ctx, id, desiredRevision, message)
		return
	}
	if w.store != nil {
		_ = w.store.MarkDNSFailed(ctx, id, message)
	}
}

type ReconcileSystemWorker struct {
	river.WorkerDefaults[ReconcileSystemArgs]
	agent                 AgentReconciliationClient
	store                 Phase6StatusStore
	reporter              AutomatedReporter
	applicationReconciler interface {
		ReconcileSiteApplication(context.Context, int64) error
	}
}

func NewReconcileSystemWorker(agent AgentReconciliationClient, store Phase6StatusStore, reporters ...AutomatedReporter) *ReconcileSystemWorker {
	w := &ReconcileSystemWorker{agent: agent, store: store}
	if len(reporters) > 0 {
		w.reporter = reporters[0]
	}
	return w
}

func (w *ReconcileSystemWorker) SetApplicationReconciler(reconciler interface {
	ReconcileSiteApplication(context.Context, int64) error
}) {
	w.applicationReconciler = reconciler
}

func (w *ReconcileSystemWorker) Work(ctx context.Context, job *river.Job[ReconcileSystemArgs]) error {
	if w.agent == nil {
		return errors.New("agent reconciliation client is not configured")
	}
	args := job.Args
	if refresher, ok := w.store.(ReconcileIntentRefresher); ok {
		var err error
		args, err = refresher.RefreshReconcileIntent(ctx, args)
		if err != nil {
			return errors.Join(err, w.markReconcileFailed(ctx, args.RunID, err.Error()), w.reportReconcile(ctx, args, nil, err))
		}
	}
	resp, err := w.agent.ReconcileSystem(ctx, types.ReconcileSystemReq{Sites: args.Sites, Databases: args.Databases})
	if err != nil {
		return errors.Join(err, w.markReconcileFailed(ctx, args.RunID, err.Error()), w.reportReconcile(ctx, args, nil, err))
	}
	var result types.ReconcileSystemResult
	if err := decodeAgentResult(resp, &result); err != nil {
		return errors.Join(err, w.markReconcileFailed(ctx, args.RunID, err.Error()), w.reportReconcile(ctx, args, nil, err))
	}
	if w.applicationReconciler == nil {
		for _, site := range args.Sites {
			if site.HostingMode == types.PHPHostingModeManaged {
				err := errors.New("managed PHP application reconciliation is not configured")
				return errors.Join(err, w.markReconcileFailed(ctx, args.RunID, err.Error()), w.reportReconcile(ctx, args, &result, err))
			}
		}
	}
	if w.applicationReconciler != nil {
		for _, site := range args.Sites {
			if err := w.applicationReconciler.ReconcileSiteApplication(ctx, site.SiteID); err != nil {
				err = fmt.Errorf("reconcile site %d PHP application: %w", site.SiteID, err)
				return errors.Join(err, w.markReconcileFailed(ctx, args.RunID, err.Error()), w.reportReconcile(ctx, args, &result, err))
			}
		}
	}
	if result.Failed > 0 {
		err := fmt.Errorf("reconciliation reported %d failed resources", result.Failed)
		return errors.Join(err, w.markReconcileFailed(ctx, args.RunID, err.Error()), w.reportReconcile(ctx, args, &result, err))
	}
	if w.store != nil {
		if err := w.store.MarkReconcileActive(ctx, args.RunID, result); err != nil {
			return err
		}
	}
	if w.reporter != nil {
		if err := w.reporter.ReportReconcile(ctx, args, &result, nil); err != nil {
			return err
		}
	}
	return nil
}

func (w *ReconcileSystemWorker) reportReconcile(ctx context.Context, args ReconcileSystemArgs, result *types.ReconcileSystemResult, err error) error {
	if w.reporter != nil {
		return w.reporter.ReportReconcile(ctx, args, result, err)
	}
	return nil
}

func (w *ReconcileSystemWorker) markReconcileFailed(ctx context.Context, id int64, message string) error {
	if w.store != nil {
		return w.store.MarkReconcileFailed(ctx, id, message)
	}
	return nil
}

func decodeAgentResult(resp types.Response, dst any) error {
	if !resp.OK {
		return fmt.Errorf("agent operation failed: %s", resp.Error)
	}
	if err := json.Unmarshal(resp.Data, dst); err != nil {
		return fmt.Errorf("decode agent result: %w", err)
	}
	return nil
}
