package provision

import (
	"errors"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/quota"
)

func TestHostedPostgresPolicyAndBackupBindings(t *testing.T) {
	db, _, _, _, _ := backupManagerFixture(t)
	ctx := t.Context()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var site int64
	if err = tx.QueryRow("SELECT id FROM sites WHERE domain='primary.test'").Scan(&site); err != nil {
		t.Fatal(err)
	}
	if err = guardHostedPostgres(ctx, tx, 1, site, 0); !errors.Is(err, ErrForbidden) {
		t.Fatal("default policy", err)
	}
	if _, err = tx.Exec(`UPDATE subscription_entitlements SET hosting_policy=jsonb_set(jsonb_set(jsonb_set(jsonb_set(hosting_policy,'{permissions,postgresql}','true'),'{permissions,databases}','true'),'{resources,max_database_users}','1'),'{resources,max_databases}','2') WHERE subscription_id=1`); err != nil {
		t.Fatal(err)
	}
	if err = guardHostedPostgres(ctx, tx, 1, site, 0); err != nil {
		t.Fatal("grant", err)
	}
	if err = guardHostedPostgres(ctx, tx, 2, site, 0); !errors.Is(err, ErrForbidden) {
		t.Fatal("wrong subscription", err)
	}
	var id int64
	if err = tx.QueryRow(`INSERT INTO databases(owner_user_id,customer_id,subscription_id,site_id,engine,db_name,db_user,status) SELECT owner_user_id,customer_id,subscription_id,id,'pgsql','fixture_db','fixture_user','active' FROM sites WHERE id=$1 RETURNING id`, site).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if err = guardHostedPostgres(ctx, tx, 1, site, 0); !errors.Is(err, quota.ErrExceeded) {
		t.Fatal("user limit", err)
	}
	if err = guardHostedPostgres(ctx, tx, 1, site, id); err != nil {
		t.Fatal("retry", err)
	}
	targets, err := hostedTargets(ctx, tx, 1, []string{"fixture_db", "unrelated"})
	if err != nil || len(targets) != 1 || targets[0].DatabaseID != id || targets[0].Principal != "fixture_user" {
		t.Fatal("backup target", targets, err)
	}
	if targets, err = hostedTargets(ctx, tx, 2, []string{"fixture_db"}); err != nil || len(targets) != 0 {
		t.Fatal("other subscription target", targets, err)
	}
}
