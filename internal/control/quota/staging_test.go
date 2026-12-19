package quota

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/nakroteck/nakpanel/internal/types"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

type stagingAgentStub struct {
	result types.RunStagingOperationResult
	err    error
	calls  int
}

func TestStagingAuditUsesTypedPostgreSQLParameters(t *testing.T) {
	db := taskLogPostgres(t)
	if _, err := db.Exec(`CREATE TEMP TABLE audit_events(actor_user_id bigint,subscription_id bigint,action text,target_type text,target_id bigint,metadata jsonb)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(queueStagingAuditSQL, int64(1), int64(42), int64(9), int64(10), int64(11), "copy_to_staging", false); err != nil {
		t.Fatal(err)
	}
	var metadata string
	if err := db.QueryRow(`SELECT metadata->>'direction' FROM audit_events`).Scan(&metadata); err != nil || metadata != "copy_to_staging" {
		t.Fatalf("staging audit lost typed metadata: direction=%q error=%v", metadata, err)
	}
}

func TestStagingFileOnlyCompletionPersistsEmptyDatabaseSnapshots(t *testing.T) {
	db := taskLogPostgres(t)
	if _, err := db.Exec(`CREATE TEMP TABLE staging_operations(id bigint,status text,snapshot_path text,database_snapshot_paths text[] NOT NULL DEFAULT '{}',copied_bytes bigint,last_error text,finished_at timestamptz);
INSERT INTO staging_operations(id,status) VALUES(9,'running');`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(completeStagingSQL, int64(9), "/snapshot", pq.Array([]string(nil)), int64(10)); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow(`SELECT cardinality(database_snapshot_paths) FROM staging_operations WHERE status='succeeded'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("file-only staging result did not converge: count=%d error=%v", count, err)
	}
}

func (a *stagingAgentStub) RunStagingOperation(_ context.Context, _ types.RunStagingOperationReq) (types.RunStagingOperationResult, error) {
	a.calls++
	return a.result, a.err
}

func TestStagingOperationRetriesReturnClaimToPending(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectExec("UPDATE staging_operations").
		WithArgs(int64(41), 1).
		WillReturnResult(sqlmock.NewResult(0, 1))
	expectLoadedStagingOperation(mock, 41)
	mock.ExpectExec("UPDATE staging_operations").
		WithArgs(int64(41), "pending", "agent unavailable").
		WillReturnResult(sqlmock.NewResult(0, 1))

	agent := &stagingAgentStub{err: errors.New("agent unavailable")}
	worker := NewStagingOperationWorker(db, agent, nil)
	job := &river.Job[StagingOperationArgs]{
		JobRow: &rivertype.JobRow{Attempt: 1, MaxAttempts: 5},
		Args:   StagingOperationArgs{OperationID: 41},
	}
	if err = worker.Work(context.Background(), job); err == nil || err.Error() != "agent unavailable" {
		t.Fatalf("Work error = %v", err)
	}
	if agent.calls != 1 {
		t.Fatalf("agent calls = %d, want 1", agent.calls)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestStagingOperationFinalAttemptMarksFailed(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectExec("UPDATE staging_operations SET status='running'").
		WithArgs(int64(42), 5).
		WillReturnResult(sqlmock.NewResult(0, 1))
	expectLoadedStagingOperation(mock, 42)
	mock.ExpectExec("UPDATE staging_operations").
		WithArgs(int64(42), "failed", "terminal failure").
		WillReturnResult(sqlmock.NewResult(0, 1))

	worker := NewStagingOperationWorker(db, &stagingAgentStub{err: errors.New("terminal failure")}, nil)
	job := &river.Job[StagingOperationArgs]{
		JobRow: &rivertype.JobRow{Attempt: 5, MaxAttempts: 5},
		Args:   StagingOperationArgs{OperationID: 42},
	}
	if err = worker.Work(context.Background(), job); err == nil {
		t.Fatal("expected terminal failure")
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestStagingOperationRequiresClaimedRow(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectExec("UPDATE staging_operations SET status='running'").
		WithArgs(int64(43), 1).
		WillReturnResult(sqlmock.NewResult(0, 0))
	agent := &stagingAgentStub{}
	worker := NewStagingOperationWorker(db, agent, nil)
	err = worker.Work(context.Background(), &river.Job[StagingOperationArgs]{Args: StagingOperationArgs{OperationID: 43}})
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("Work error = %v, want sql.ErrNoRows", err)
	}
	if agent.calls != 0 {
		t.Fatalf("agent calls = %d, want 0", agent.calls)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestStagingOperationRechecksLifecycleBeforeAgentMutation(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectExec("UPDATE staging_operations").
		WithArgs(int64(45), 1).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("FROM staging_operations operation").
		WithArgs(int64(45)).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "source_site_id", "target_site_id", "username", "source_domain", "target_domain",
			"direction", "include_database", "source_subscription_id", "target_subscription_id",
			"lifecycle_active", "source_allowed", "target_allowed",
		}).AddRow(int64(45), int64(10), int64(20), "siteusr", "source.test", "target.test",
			"promote", false, int64(7), int64(7), false, true, true))
	mock.ExpectExec("UPDATE staging_operations").
		WithArgs(int64(45), "pending", "staging customer, provider, or subscription was suspended before execution").
		WillReturnResult(sqlmock.NewResult(0, 1))

	agent := &stagingAgentStub{}
	worker := NewStagingOperationWorker(db, agent, nil)
	err = worker.Work(context.Background(), &river.Job[StagingOperationArgs]{
		JobRow: &rivertype.JobRow{Attempt: 1, MaxAttempts: 5},
		Args:   StagingOperationArgs{OperationID: 45},
	})
	if err == nil || !strings.Contains(err.Error(), "suspended before execution") {
		t.Fatalf("Work error = %v", err)
	}
	if agent.calls != 0 {
		t.Fatalf("agent calls = %d, want 0", agent.calls)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestStagingOperationRequiresSuccessfulStatusTransition(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectExec("UPDATE staging_operations").
		WithArgs(int64(44), 1).
		WillReturnResult(sqlmock.NewResult(0, 1))
	expectLoadedStagingOperation(mock, 44)
	mock.ExpectExec("UPDATE staging_operations").
		WithArgs(int64(44), "/rollback/snapshot.tar.gz", sqlmock.AnyArg(), int64(12)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	worker := NewStagingOperationWorker(db, &stagingAgentStub{result: types.RunStagingOperationResult{
		SnapshotPath: "/rollback/snapshot.tar.gz", CopiedBytes: 12,
	}}, nil)
	err = worker.Work(context.Background(), &river.Job[StagingOperationArgs]{Args: StagingOperationArgs{OperationID: 44}})
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("Work error = %v, want sql.ErrNoRows", err)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestStagingOperationHasMultipleAttempts(t *testing.T) {
	if attempts := (StagingOperationArgs{}).InsertOpts().MaxAttempts; attempts <= 1 {
		t.Fatalf("MaxAttempts = %d, want more than one", attempts)
	}
}

func TestManualGitRepositoryOnlyConvergesForExplicitDeployment(t *testing.T) {
	if run, deploy := gitConvergenceAction("remote", false, false); run || deploy {
		t.Fatal("manual remote repository should reconcile metadata without deploying")
	}
	if run, deploy := gitConvergenceAction("remote", false, true); !run || !deploy {
		t.Fatal("manual repository ignored an explicit deployment")
	}
	if run, deploy := gitConvergenceAction("remote", true, false); run || deploy {
		t.Fatal("automatic repository did not converge")
	}
	if run, deploy := gitConvergenceAction("hosted", false, false); run || deploy {
		t.Fatal("manual hosted repository should initialize without deploying")
	}
}

func expectLoadedStagingOperation(mock sqlmock.Sqlmock, operationID int64) {
	mock.ExpectQuery("FROM staging_operations operation").
		WithArgs(operationID).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "source_site_id", "target_site_id", "username", "source_domain", "target_domain",
			"direction", "include_database", "source_subscription_id", "target_subscription_id",
			"lifecycle_active", "source_allowed", "target_allowed",
		}).AddRow(operationID, int64(10), int64(20), "siteusr", "source.test", "target.test",
			"copy_to_staging", false, int64(7), int64(7), true, true, true))
}

type stagedInventoryStub struct{ calls int }

func (s *stagedInventoryStub) RefreshStagedWordPress(_ context.Context, id int64, domain, database string) error {
	if id == 6 && domain == "stage.test" && database == "staged_wp" {
		s.calls++
	}
	return errors.New("queue temporarily unavailable")
}

func TestStagingSuccessfulWordPressCopyDefersRefreshWithoutReplayingTransfer(t *testing.T) {
	db := taskLogPostgres(t)
	_, err := db.Exec(`CREATE TEMP TABLE staging_operations(id bigint,target_site_id bigint,status text,snapshot_path text,database_snapshot_paths text[],copied_bytes bigint,last_error text,finished_at timestamptz);
 CREATE TEMP TABLE wordpress_instances(site_id bigint,last_scanned_at timestamptz);
 INSERT INTO staging_operations(id,target_site_id,status) VALUES(22,6,'running');
 INSERT INTO wordpress_instances VALUES(4,now()),(6,now());`)
	if err != nil {
		t.Fatal(err)
	}
	inventory := &stagedInventoryStub{}
	worker := NewStagingOperationWorker(db, &stagingAgentStub{}, inventory)
	req := types.RunStagingOperationReq{OperationID: 22, TargetSiteID: 6, TargetDomain: "stage.test", WordPress: &types.StagingWordPressPair{Target: types.StagingWordPressSite{Database: "staged_wp"}}}
	if err = worker.complete(t.Context(), req, types.RunStagingOperationResult{SnapshotPath: "/rollback"}); err != nil {
		t.Fatal(err)
	}
	var ok bool
	err = db.QueryRow(`SELECT status='succeeded' AND snapshot_path='/rollback' AND (SELECT count(*) FROM wordpress_instances WHERE last_scanned_at IS NULL AND site_id=6)=1 AND (SELECT count(*) FROM wordpress_instances WHERE last_scanned_at IS NOT NULL)=1 FROM staging_operations WHERE id=22`).Scan(&ok)
	if err != nil || !ok || inventory.calls != 1 {
		t.Fatalf("staging refresh ok=%v calls=%d err=%v", ok, inventory.calls, err)
	}
	if err = worker.complete(t.Context(), req, types.RunStagingOperationResult{}); !errors.Is(err, sql.ErrNoRows) || inventory.calls != 1 {
		t.Fatalf("duplicate success replayed: %v", err)
	}
}
