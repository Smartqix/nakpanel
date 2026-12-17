package provisioningapi

import (
	"context"
	"testing"

	"github.com/nakroteck/nakpanel/internal/testutil/operationsdb"
)

func TestAccountPlanSnapshotAndUsagePostgres(t *testing.T) {
	db := operationsdb.New(t)
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var planID int64
	if err := tx.QueryRowContext(ctx, "SELECT plan_id FROM subscriptions WHERE id=1").Scan(&planID); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM subscription_entitlements WHERE subscription_id=1"); err != nil {
		t.Fatal(err)
	}
	if err := copyPlanEntitlementsTx(ctx, tx, 1, planID); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO billing_accounts(subscription_id,public_id,external_ref) VALUES(1,'acc_12345678901234567890','billing-test')`); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	service := AccountService{DB: db}
	account, err := service.Get(ctx, "billing-test")
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"sites", "databases", "mailboxes", "backups", "sftp_identities", "tasks"} {
		if account.Usage[key] != 0 || account.Limits[key] == nil {
			t.Errorf("new account %s usage = %v, limit = %v", key, account.Usage[key], account.Limits[key])
		}
	}
	if len(account.Limits) != 8 || account.Limits["disk_mb"] == nil || account.Limits["bandwidth_mb"] == nil {
		t.Errorf("unexpected account limits: %+v", account.Limits)
	}
}
