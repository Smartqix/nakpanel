package quota

import (
	"context"
	"database/sql"
	"errors"
)

// LockMigrationTargetTx keeps the plan and the validated site identity stable
// until the operator's private transfer is finished.
func LockMigrationTargetTx(ctx context.Context, tx *sql.Tx, siteID, subscriptionID, customerID int64, domain, username string) error {
	if err := lockActiveSubscriptionTx(ctx, tx, subscriptionID); err != nil {
		return err
	}
	var id int64
	if err := tx.QueryRowContext(ctx, `SELECT site.id FROM sites site
 JOIN subscriptions sub ON site.subscription_id=sub.id AND site.customer_id=sub.customer_id
 WHERE site.id=$1 AND site.subscription_id=$2 AND site.customer_id=$3 AND site.domain=$4 AND site.username=$5
 AND site.removal_state='none' AND site.status='active' AND site.desired_status='active' FOR UPDATE OF site`, siteID, subscriptionID, customerID, domain, username).Scan(&id); err != nil {
		return err
	}
	policy, err := EffectiveSitePolicyTx(ctx, tx, id)
	if err != nil {
		return err
	}
	if !policy.Permissions.Hosting || !policy.Permissions.Staging || policy.Delivery.NoWebsite() || policy.Delivery.Redirect() {
		return errors.New("migration requires website hosting and staging permissions")
	}
	return nil
}
