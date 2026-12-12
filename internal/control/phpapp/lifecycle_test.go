package phpapp

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverdatabasesql"
	"github.com/riverqueue/river/rivermigrate"
	"github.com/riverqueue/river/rivertype"
)

type lifecycleRiverInserter struct {
	args []river.JobArgs
}

func TestPostgresSiteEditQueuesFollowupWhileEarlierManagedReconcileRuns(t *testing.T) {
	ctx := context.Background()
	db := phpApplicationPostgres(t)
	if _, err := db.Exec(`CREATE TABLE sites(id bigint PRIMARY KEY,updated_at timestamptz NOT NULL,web_mode text default '');
CREATE TABLE php_applications(id bigint PRIMARY KEY,site_id bigint,desired_revision bigint);
INSERT INTO sites VALUES(3,now());
INSERT INTO php_applications VALUES(7,3,2);`); err != nil {
		t.Fatal(err)
	}
	driver := riverdatabasesql.New(db)
	migrator, err := rivermigrate.New(driver, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrator.Migrate(ctx, rivermigrate.DirectionUp, nil); err != nil {
		t.Fatal(err)
	}
	client, err := river.NewClient(driver, &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	store := NewSQLStore(db, client, nil)
	if err := store.ReconcileSiteApplication(ctx, 3); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE river_job SET state='running';
UPDATE sites SET updated_at=updated_at+interval '1 second' WHERE id=3`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := store.ReconcileSiteApplication(ctx, 3); err != nil {
			t.Fatal(err)
		}
	}
	var pending int
	if err := db.QueryRow(`SELECT count(*) FROM river_job WHERE state='available'`).Scan(&pending); err != nil || pending != 1 {
		t.Fatalf("queued followups = %d, want one for the new site settings: %v", pending, err)
	}
}

func (r *lifecycleRiverInserter) InsertTx(_ context.Context, _ *sql.Tx, args river.JobArgs, _ *river.InsertOpts) (*rivertype.JobInsertResult, error) {
	r.args = append(r.args, args)
	return nil, nil
}

func TestReconcileSiteApplicationQueuesCurrentRevisionWithoutMutatingIntent(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectBegin()
	siteUpdatedAt := time.Now()
	mock.ExpectQuery(`SELECT application.id,application.desired_revision,site.updated_at .* WHERE site.id=\$1 FOR UPDATE OF application`).
		WithArgs(int64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "desired_revision", "updated_at"}).AddRow(int64(7), int64(13), siteUpdatedAt))
	mock.ExpectCommit()

	inserter := &lifecycleRiverInserter{}
	store := NewSQLStore(db, inserter, nil)
	if err = store.ReconcileSiteApplication(context.Background(), 42); err != nil {
		t.Fatal(err)
	}
	if len(inserter.args) != 1 {
		t.Fatalf("queued jobs = %d, want 1", len(inserter.args))
	}
	job, ok := inserter.args[0].(ReconcilePHPApplicationArgs)
	if !ok {
		t.Fatalf("queued job type = %T, want ReconcilePHPApplicationArgs", inserter.args[0])
	}
	if job.ApplicationID != 7 || job.DesiredRevision != 13 || job.SiteUpdatedAtMicros != siteUpdatedAt.UnixMicro() {
		t.Fatalf("queued job = %#v, want application 7 revision 13", job)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
