package provisioningapi

import (
	"context"
	"testing"

	controlquota "github.com/nakroteck/nakpanel/internal/control/quota"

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
	if _, err := tx.ExecContext(ctx, "UPDATE subscriptions SET sync_status='pending',sync_error='old error' WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	if err := controlquota.ApplyProvisioningPlanTx(ctx, tx, 1); err != nil {
		t.Fatal(err)
	}
	var synced bool
	if err := tx.QueryRowContext(ctx, `SELECT s.sync_status='in_sync' AND s.sync_error='' AND s.plan_revision=p.revision AND e.source_revision=p.revision
    FROM subscriptions s JOIN plans p ON p.id=s.plan_id JOIN subscription_entitlements e ON e.subscription_id=s.id WHERE s.id=1`).Scan(&synced); err != nil || !synced {
		t.Fatalf("billing plan did not synchronize: %v, %v", synced, err)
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
