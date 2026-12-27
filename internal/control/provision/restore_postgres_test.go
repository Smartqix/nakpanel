package provision

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/control/operations"
	"github.com/nakroteck/nakpanel/internal/types"
)

type restoreProbeAgent struct {
	calls int
	err   error
}

func (a *restoreProbeAgent) RestoreBackup(context.Context, types.RestoreBackupReq) (types.Response, error) {
	a.calls++
	if a.err != nil {
		return types.Response{}, a.err
	}
	return types.Response{OK: true, Data: json.RawMessage(`{}`)}, nil
}

func restoreFixture(t *testing.T) (*sql.DB, *SQLPhase6Repository, *OperationsManager, int64, int64) {
	t.Helper()
	db, m, _, _, siteID := operationsFixture(t)
	var backupID int64
	if err := db.QueryRow(`INSERT INTO backups(owner_user_id,customer_id,subscription_id,site_id,target_kind,target_name,status,archive_path,checksum_sha256,size_bytes)
 SELECT owner_user_id,customer_id,subscription_id,id,'site',domain,'active','/var/lib/nakpanel/backups/studio.example-1.tar.gz',repeat('a',64),4096 FROM sites WHERE id=$1 RETURNING id`, siteID).Scan(&backupID); err != nil {
		t.Fatal(err)
	}
	return db, NewSQLPhase6Repository(db, m.queue), m, siteID, backupID
}

func restoreJob(t *testing.T, db *sql.DB, restoreID int64) *river.Job[RestoreBackupArgs] {
	t.Helper()
	var id int64
	var raw []byte
	if err := db.QueryRow(`SELECT id,args FROM river_job WHERE kind='restore_backup' AND (args->>'restore_id')::bigint=$1`, restoreID).Scan(&id, &raw); err != nil {
		t.Fatal(err)
	}
	job := &river.Job[RestoreBackupArgs]{JobRow: &rivertype.JobRow{ID: id}}
	if err := json.Unmarshal(raw, &job.Args); err != nil {
		t.Fatal(err)
	}
	return job
}

func TestRestoreWaitsForTheSafetyBackupAndNeverRunsTwice(t *testing.T) {
	db, repo, _, siteID, backupID := restoreFixture(t)
	ctx := context.Background()
	restoreID, err := repo.RestoreBackup(ctx, 1, types.RestoreRequest{BackupID: backupID, TargetSiteID: siteID, BackUpFirst: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.RestoreBackup(ctx, 1, types.RestoreRequest{BackupID: backupID, TargetSiteID: siteID}); !errors.Is(err, ErrBackupBusy) {
		t.Fatalf("a second restore of the same website was accepted: %v", err)
	}
	job := restoreJob(t, db, restoreID)
	if job.Args.SafetyBackupID == 0 || job.Args.SafetyBackupID == backupID {
		t.Fatalf("no separate safety backup: %+v", job.Args)
	}
	agent := &restoreProbeAgent{err: errors.New("restore database \"shop\" (original files retained; database imports may have partially committed)")}
	worker := NewRestoreBackupWorker(agent, NewSQLPhase6StatusStore(db))
	var snooze *rivertype.JobSnoozeError
	if err := worker.Work(ctx, job); !errors.As(err, &snooze) || agent.calls != 0 {
		t.Fatalf("restore started before the safety backup finished: %v, %d calls", err, agent.calls)
	}
	if _, err := db.Exec(`UPDATE backups SET status='active',archive_path='/var/lib/nakpanel/backups/studio.example-2.tar.gz',checksum_sha256=repeat('b',64) WHERE id=$1`, job.Args.SafetyBackupID); err != nil {
		t.Fatal(err)
	}
	var cancelled *rivertype.JobCancelError
	if err := worker.Work(ctx, job); !errors.As(err, &cancelled) || agent.calls != 1 {
		t.Fatalf("a failed restore must stop instead of retrying: %v, %d calls", err, agent.calls)
	}
	for scope, want := range map[dashboard.RestoreScope]int{{}: 1, {SiteID: siteID}: 1, {SubscriptionID: 999}: 0} {
		runs, err := dashboard.RestoreRuns(ctx, db, scope)
		if err != nil || len(runs) != want {
			t.Fatalf("scope %+v: %d restores, %v", scope, len(runs), err)
		}
		if want == 1 && (runs[0].Status != "failed" || !runs[0].Restorable || runs[0].SafetyStatus != "active" || !strings.Contains(runs[0].LastError, "partially committed")) {
			t.Fatalf("unexpected restore: %+v", runs[0])
		}
	}
}

func TestFailedSafetyBackupLeavesTheWebsiteAlone(t *testing.T) {
	db, repo, _, siteID, backupID := restoreFixture(t)
	ctx := context.Background()
	restoreID, err := repo.RestoreBackup(ctx, 1, types.RestoreRequest{BackupID: backupID, TargetSiteID: siteID, BackUpFirst: true})
	if err != nil {
		t.Fatal(err)
	}
	job := restoreJob(t, db, restoreID)
	if _, err := db.Exec(`UPDATE backups SET status='failed',last_error='no space left on device' WHERE id=$1`, job.Args.SafetyBackupID); err != nil {
		t.Fatal(err)
	}
	agent := &restoreProbeAgent{}
	if err := NewRestoreBackupWorker(agent, NewSQLPhase6StatusStore(db)).Work(ctx, job); !errors.Is(err, ErrSafetyBackupFailed) || agent.calls != 0 {
		t.Fatalf("restore ran without its safety backup: %v, %d calls", err, agent.calls)
	}
}

func TestRestoreOutcomeReachesActivityAndSuccessClosesTheIssue(t *testing.T) {
	db, repo, m, siteID, backupID := restoreFixture(t)
	ctx := context.Background()
	admin := auth.SessionUser{ID: 1, Role: auth.RoleAdmin}
	finish := func(state, status, failure string) operations.Operation {
		t.Helper()
		id, err := repo.RestoreBackup(ctx, 1, types.RestoreRequest{BackupID: backupID, TargetSiteID: siteID})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`UPDATE restore_runs SET status=$2,last_error=$3 WHERE id=$1`, id, status, failure); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`UPDATE river_job SET state='running',attempt=1,attempted_at=now() WHERE id=$1`, restoreJob(t, db, id).ID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`UPDATE river_job SET state=$2::river_job_state,finalized_at=now(),errors=CASE WHEN $3='' THEN errors ELSE ARRAY[jsonb_build_object('error','JobCancelError: '||$3::text)] END WHERE id=$1`, restoreJob(t, db, id).ID, state, failure); err != nil {
			t.Fatal(err)
		}
		page, err := m.Page(ctx, admin, "tasks", operations.Filter{Limit: 10})
		if err != nil || len(page.Tasks) == 0 {
			t.Fatalf("tasks: %+v %v", page.Tasks, err)
		}
		return page.Tasks[0]
	}
	failed := finish("cancelled", "failed", "open backup archive: no such file")
	if failed.State != operations.StateFailed || failed.Cause == nil || failed.Cause.Title != "This backup file is damaged or missing" || failed.CanRetry {
		t.Fatalf("a failed restore must show its cause and never offer a blind retry: %+v", failed)
	}
	detail, err := m.Operation(ctx, admin, failed.ID)
	if err != nil || detail.Technical != "open backup archive: no such file" {
		t.Fatalf("technical details: %q %v", detail.Technical, err)
	}
	open := func() int {
		t.Helper()
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM issues WHERE kind='operation_failed' AND state<>'resolved'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if open() != 1 {
		t.Fatalf("open issues = %d, want 1", open())
	}
	finish("completed", "active", "")
	if open() != 0 {
		t.Fatal("a later successful restore must close the issue")
	}
}

func TestOnlyRepeatSafeWorkCanBeRetried(t *testing.T) {
	db, m, _, admin, siteID := operationsFixture(t)
	ctx := context.Background()
	fail := func(args river.JobArgs) int64 {
		t.Helper()
		inserted, err := m.queue.Insert(ctx, args, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, query := range []string{
			`UPDATE river_job SET state='running',attempt=1,attempted_at=now() WHERE id=$1`,
			`UPDATE river_job SET state='discarded',finalized_at=now(),errors=ARRAY[jsonb_build_object('error','dial unix agent.sock: connect: connection refused')] WHERE id=$1`,
		} {
			if _, err := db.Exec(query, inserted.Job.ID); err != nil {
				t.Fatal(err)
			}
		}
		var id int64
		if err := db.QueryRow(`SELECT operation_id FROM operation_attempts WHERE river_job_id=$1 ORDER BY number DESC LIMIT 1`, inserted.Job.ID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	certificate := fail(IssueCertArgs{SiteID: siteID, Domain: "studio.example"})
	if err := m.RetryOperation(ctx, auth.SessionUser{ID: 777, Role: auth.RoleClient}, certificate); err == nil {
		t.Fatal("another customer retried this task")
	}
	if err := m.RetryOperation(ctx, admin, certificate); err != nil {
		t.Fatal(err)
	}
	if err := m.RetryOperation(ctx, admin, certificate); !errors.Is(err, operations.ErrConflict) {
		t.Fatalf("a queued task was retried twice: %v", err)
	}
	var state string
	var audits int
	if err := db.QueryRow(`SELECT job.state,(SELECT count(*) FROM audit_events WHERE action='operations.retry_requested') FROM river_job job WHERE kind='issue_cert'`).Scan(&state, &audits); err != nil || state != "available" || audits != 1 {
		t.Fatalf("state %q, %d audit rows, %v", state, audits, err)
	}
}

// slowRestoreAgent never answers before the job runs out of time.
type slowRestoreAgent struct{}

func (slowRestoreAgent) RestoreBackup(ctx context.Context, _ types.RestoreBackupReq) (types.Response, error) {
	<-ctx.Done()
	return types.Response{}, ctx.Err()
}

func restoreState(t *testing.T, db *sql.DB, id int64) (status, message string) {
	t.Helper()
	if err := db.QueryRow(`SELECT status,last_error FROM restore_runs WHERE id=$1`, id).Scan(&status, &message); err != nil {
		t.Fatal(err)
	}
	return status, message
}

func TestARestoreThatRunsOutOfTimeSaysSo(t *testing.T) {
	db, repo, _, siteID, backupID := restoreFixture(t)
	restoreID, err := repo.RestoreBackup(context.Background(), 1, types.RestoreRequest{BackupID: backupID, TargetSiteID: siteID})
	if err != nil {
		t.Fatal(err)
	}
	job := restoreJob(t, db, restoreID)
	var attempts int
	if err := db.QueryRow(`SELECT max_attempts FROM river_job WHERE id=$1`, job.ID).Scan(&attempts); err != nil || attempts != 1 {
		t.Fatalf("a restore could start %d times: %v", attempts, err)
	}
	worker := NewRestoreBackupWorker(slowRestoreAgent{}, NewSQLPhase6StatusStore(db))
	if limit := worker.Timeout(job); limit < time.Hour {
		t.Fatalf("a large website gets only %s", limit)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	var cancelled *rivertype.JobCancelError
	if err := worker.Work(ctx, job); !errors.As(err, &cancelled) {
		t.Fatalf("the restore could run again: %v", err)
	}
	if status, message := restoreState(t, db, restoreID); status != "failed" || !strings.Contains(message, "deadline") {
		t.Fatalf("the restore still shows as %q: %q", status, message)
	}
}

func TestACancelledSafetyBackupEndsTheRestore(t *testing.T) {
	db, repo, _, siteID, backupID := restoreFixture(t)
	ctx := context.Background()
	restoreID, err := repo.RestoreBackup(ctx, 1, types.RestoreRequest{BackupID: backupID, TargetSiteID: siteID, BackUpFirst: true})
	if err != nil {
		t.Fatal(err)
	}
	job := restoreJob(t, db, restoreID)
	store := NewSQLPhase6StatusStore(db)
	for name, end := range map[string]func(){
		"worker": func() {
			if _, err := db.Exec(`UPDATE sites SET desired_status='suspended' WHERE id=$1`, siteID); err != nil {
				t.Fatal(err)
			}
			stopped := &river.Job[CreateBackupArgs]{JobRow: &rivertype.JobRow{ID: 1}, Args: CreateBackupArgs{BackupID: job.Args.SafetyBackupID, SiteID: siteID}}
			refusing := &refusingBackupStore{SQLPhase6StatusStore: store}
			var cancelled *rivertype.JobCancelError
			if err := NewCreateBackupWorker(successfulBackupAgent{}, refusing).Work(ctx, stopped); !errors.As(err, &cancelled) {
				t.Fatalf("the backup was not cancelled: %v", err)
			}
		},
		"job": func() {
			if _, err := db.Exec(`UPDATE backups SET status='pending' WHERE id=$1`, job.Args.SafetyBackupID); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`UPDATE river_job SET state='cancelled',finalized_at=now() WHERE kind='create_backup' AND (args->>'backup_id')::bigint=$1`, job.Args.SafetyBackupID); err != nil {
				t.Fatal(err)
			}
		},
	} {
		end()
		if status, err := store.BackupStatus(ctx, job.Args.SafetyBackupID); err != nil || status != "failed" {
			t.Fatalf("%s: the restore would wait for ever: %q %v", name, status, err)
		}
	}
	agent := &restoreProbeAgent{}
	if err := NewRestoreBackupWorker(agent, store).Work(ctx, job); !errors.Is(err, ErrSafetyBackupFailed) || agent.calls != 0 {
		t.Fatalf("got %v after %d calls", err, agent.calls)
	}
	if status, _ := restoreState(t, db, restoreID); status != "failed" {
		t.Fatalf("the restore still shows as %q", status)
	}
}

type refusingBackupStore struct{ *SQLPhase6StatusStore }

func (*refusingBackupStore) RefreshBackupIntent(context.Context, CreateBackupArgs) (CreateBackupArgs, error) {
	return CreateBackupArgs{}, sql.ErrNoRows
}

func TestAbandonedRestoresAreClosedAndRunningOnesAreNot(t *testing.T) {
	db, repo, m, siteID, backupID := restoreFixture(t)
	ctx := context.Background()
	restoreID, err := repo.RestoreBackup(ctx, 1, types.RestoreRequest{BackupID: backupID, TargetSiteID: siteID, BackUpFirst: true})
	if err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE restore_runs SET created_at=now()-interval '1 hour'`)
	exec(`UPDATE backups SET created_at=now()-interval '1 hour' WHERE status='pending'`)
	pending := func(want int, state string) {
		t.Helper()
		if err := m.closeAbandonedArchives(ctx); err != nil {
			t.Fatal(err)
		}
		var got int
		if err := db.QueryRow(`SELECT (SELECT count(*) FROM restore_runs WHERE status='pending')+(SELECT count(*) FROM backups WHERE status='pending')`).Scan(&got); err != nil || got != want {
			t.Fatalf("%s: %d still open, want %d: %v", state, got, want, err)
		}
	}
	pending(2, "waiting")
	exec(`UPDATE river_job SET state='running',attempt=1,attempted_at=now()-interval '1 hour',attempted_by=ARRAY[$1::text] WHERE kind IN ('restore_backup','create_backup')`, m.queue.ID())
	pending(2, "running here")
	exec(`UPDATE river_job SET attempted_by=ARRAY['a panel that stopped'] WHERE kind IN ('restore_backup','create_backup')`)
	pending(0, "left behind")
	if _, message := restoreState(t, db, restoreID); !strings.Contains(message, "lost track") {
		t.Fatalf("message %q", message)
	}
	if _, err := repo.RestoreBackup(ctx, 1, types.RestoreRequest{BackupID: backupID, TargetSiteID: siteID}); err != nil {
		t.Fatalf("the next restore is still blocked: %v", err)
	}
}

func TestRestoreRedeliveryCannotReplaceFilesTwice(t *testing.T) {
	db, repo, _, siteID, backupID := restoreFixture(t)
	ctx := context.Background()
	id, err := repo.RestoreBackup(ctx, 1, types.RestoreRequest{BackupID: backupID, TargetSiteID: siteID})
	if err != nil {
		t.Fatal(err)
	}
	job := restoreJob(t, db, id)
	agent := &restoreProbeAgent{}
	worker := NewRestoreBackupWorker(agent, NewSQLPhase6StatusStore(db))
	if err := worker.Work(ctx, job); err != nil {
		t.Fatal(err)
	}
	_ = worker.Work(ctx, job)
	if status, _ := restoreState(t, db, id); agent.calls != 1 || status != "active" {
		t.Fatalf("completed restore replayed: calls=%d status=%s", agent.calls, status)
	}
}

func TestInterruptedRestoreCannotBeDispatchedAgain(t *testing.T) {
	db, repo, _, siteID, backupID := restoreFixture(t)
	ctx := context.Background()
	id, err := repo.RestoreBackup(ctx, 1, types.RestoreRequest{BackupID: backupID, TargetSiteID: siteID})
	if err != nil {
		t.Fatal(err)
	}
	job := restoreJob(t, db, id)
	store := NewSQLPhase6StatusStore(db)
	// The first worker has received permission to write files, but hasn't recorded an outcome.
	if _, err := store.RestoreJobRequest(ctx, job.Args); err != nil {
		t.Fatal(err)
	}
	agent := &restoreProbeAgent{}
	_ = NewRestoreBackupWorker(agent, store).Work(ctx, job)
	if status, _ := restoreState(t, db, id); agent.calls != 0 || status != "pending" {
		t.Fatalf("second delivery took over a running restore: calls=%d status=%s", agent.calls, status)
	}
}
