package provision

import (
	"context"
	"testing"
)

func TestReconcileDuplicateDoesNotLeavePendingRun(t *testing.T) {
	for _, scope := range []string{"system", "site"} {
		t.Run(scope, func(t *testing.T) {
			db, svc, user, _ := removalServiceFixture(t)
			repo := NewSQLPhase6Repository(db, svc.river)
			enqueue := func() (int64, error) {
				if scope == "site" {
					return repo.ReconcileSite(context.Background(), user.ID, "primary.test")
				}
				return repo.ReconcileSystem(context.Background(), user.ID)
			}
			first, err := enqueue()
			if err != nil {
				t.Fatal(err)
			}
			if _, err = db.Exec("UPDATE river_job SET state='retryable' WHERE kind='reconcile_system'"); err != nil {
				t.Fatal(err)
			}
			if id, err := enqueue(); err == nil || id != 0 {
				t.Errorf("duplicate queued with ID %d, error %v", id, err)
			}
			var runs, jobs int
			if err = db.QueryRow("SELECT count(*),(SELECT count(*) FROM river_job WHERE kind='reconcile_system') FROM reconciliation_runs").Scan(&runs, &jobs); err != nil || runs != 1 || jobs != 1 {
				t.Fatalf("runs %d jobs %d: %v", runs, jobs, err)
			}
			if _, err = db.Exec("UPDATE river_job SET state='completed',finalized_at=now() WHERE kind='reconcile_system'"); err != nil {
				t.Fatal(err)
			}
			if next, err := enqueue(); err != nil || next <= first {
				t.Fatalf("new request after completion: %d, %v", next, err)
			}
		})
	}
}
