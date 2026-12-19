package maintenance

import (
	"context"
	"testing"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverdatabasesql"
)

func TestReconcileDuplicateSweepHasOneRun(t *testing.T) {
	db, _, _ := confirmedBackupFixture(t)
	client, err := river.NewClient(riverdatabasesql.New(db), &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(db, client, nil)
	for i := 0; i < 2; i++ {
		if err := svc.enqueueReconcile(context.Background(), 1); err != nil {
			t.Fatal(err)
		}
	}
	var runs, jobs int
	if err = db.QueryRow("SELECT count(*),(SELECT count(*) FROM river_job WHERE kind='reconcile_system') FROM reconciliation_runs").Scan(&runs, &jobs); err != nil || runs != 1 || jobs != 1 {
		t.Fatalf("runs %d jobs %d: %v", runs, jobs, err)
	}
}
