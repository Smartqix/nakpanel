package quota

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/lib/pq"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/nakroteck/nakpanel/internal/types"
)

// AccountEditStore corrects and removes customers and subscriptions.
type AccountEditStore interface {
	UpdateCustomer(ctx context.Context, req types.UpdateCustomerReq) (types.Customer, error)
	DeleteCustomer(ctx context.Context, customerID int64, confirmation string) error
	SubscriptionContents(ctx context.Context, subscriptionID int64) (types.SubscriptionContents, error)
	DeleteSubscription(ctx context.Context, req types.DeleteSubscriptionReq) error
	RetrySubscriptionDeletion(ctx context.Context, subscriptionID int64) error
}

// DeleteSubscriptionArgs starts the server teardown of a subscription. The row
// itself is deleted last, once nothing is left on the server.
type DeleteSubscriptionArgs struct {
	SubscriptionID int64 `json:"subscription_id" river:"unique"`
}

func (DeleteSubscriptionArgs) Kind() string { return "delete_subscription" }
func (DeleteSubscriptionArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: "heavy", MaxAttempts: 10, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: []rivertype.JobState{
		rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRetryable, rivertype.JobStateRunning, rivertype.JobStateScheduled,
	}}}
}

// UpdateCustomer corrects the contact details. The address is also the panel
// sign-in, so both change together.
func (s *SQLStore) UpdateCustomer(ctx context.Context, req types.UpdateCustomerReq) (types.Customer, error) {
	if s == nil || s.db == nil {
		return types.Customer{}, errors.New("quota database is not configured")
	}
	email, err := accountEmail(req.Email)
	if err != nil {
		return types.Customer{}, err
	}
	name := strings.TrimSpace(req.DisplayName)
	if name == "" {
		name = email
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return types.Customer{}, err
	}
	defer tx.Rollback()
	current, err := selectCustomerTx(ctx, tx, req.CustomerID)
	if err != nil {
		return types.Customer{}, err
	}
	taken := &types.InputError{Field: "email", Message: "Another account already uses this email address. Enter a different one."}
	var used bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM customers WHERE lower(email)=lower($1) AND id<>$2) OR EXISTS(SELECT 1 FROM users WHERE lower(email)=lower($1) AND id<>$3)`, email, current.ID, current.LoginUserID).Scan(&used); err != nil {
		return types.Customer{}, err
	}
	if used {
		return types.Customer{}, taken
	}
	if current.LoginUserID > 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE users SET email=$2,updated_at=now() WHERE id=$1 AND role='client'`, current.LoginUserID, email); err != nil {
			return types.Customer{}, err
		}
	}
	customer, err := scanCustomer(tx.QueryRowContext(ctx, `UPDATE customers SET email=$2,display_name=$3,company=$4,notes=$5,updated_at=now() WHERE id=$1
RETURNING id, login_user_id, email, display_name, company, status, notes, created_at, updated_at, COALESCE(reseller_id, 0)`,
		current.ID, email, name, strings.TrimSpace(req.Company), strings.TrimSpace(req.Notes)))
	if err != nil {
		return types.Customer{}, err
	}
	return customer, tx.Commit()
}

type contentsQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func readSubscriptionContents(ctx context.Context, q contentsQuerier, id int64) (types.SubscriptionContents, error) {
	contents := types.SubscriptionContents{SubscriptionID: id}
	err := q.QueryRowContext(ctx, `SELECT
 ARRAY(SELECT domain FROM sites WHERE subscription_id=s.id ORDER BY domain),
 ARRAY(SELECT db_name FROM databases WHERE subscription_id=s.id ORDER BY db_name),
 ARRAY(SELECT mailbox.local_part||'@'||domain.domain FROM mailboxes mailbox JOIN mail_domains domain ON domain.id=mailbox.mail_domain_id WHERE domain.subscription_id=s.id ORDER BY 1),
 (SELECT count(*) FROM backups WHERE subscription_id=s.id AND archive_path<>''),
 (SELECT COALESCE(sum(size_bytes),0) FROM backups WHERE subscription_id=s.id AND archive_path<>''),
 (SELECT count(*) FROM ftp_accounts WHERE subscription_id=s.id)+(SELECT count(*) FROM sftp_access_identities WHERE subscription_id=s.id),
 (SELECT count(*) FROM scheduled_tasks WHERE subscription_id=s.id),
 EXISTS(SELECT 1 FROM billing_accounts WHERE subscription_id=s.id),
 EXISTS(SELECT 1 FROM billing_accounts WHERE subscription_id=s.id AND provisioning_state='terminated'),
 s.deletion_requested_at IS NOT NULL,
 s.deletion_requested_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM river_job WHERE kind='delete_subscription' AND args->>'subscription_id'=s.id::text AND state NOT IN ('completed','cancelled','discarded')),
 array_remove(ARRAY[
  CASE WHEN EXISTS(SELECT 1 FROM site_removal_operations WHERE subscription_id=s.id AND state<>'completed') THEN 'A website of this subscription is still being removed. Wait for it to finish.' END,
  CASE WHEN EXISTS(SELECT 1 FROM dns_zones zone JOIN sites site ON site.id=zone.site_id WHERE site.subscription_id=s.id AND zone.dnssec_enabled) THEN 'DNSSEC is on for a domain. Remove the DS record at the registrar and turn off signing first, or the domain stops working anywhere else.' END,
  CASE WHEN EXISTS(SELECT 1 FROM dns_zones child JOIN sites child_site ON child_site.id=child.site_id JOIN dns_zones parent ON parent.id=child.parent_zone_id JOIN sites parent_site ON parent_site.id=parent.site_id WHERE parent_site.subscription_id=s.id AND child_site.subscription_id<>s.id)
   OR EXISTS(SELECT 1 FROM dns_records record JOIN sites owner ON owner.id=record.owner_site_id JOIN dns_zones zone ON zone.id=record.zone_id JOIN sites zone_site ON zone_site.id=zone.site_id WHERE zone_site.subscription_id=s.id AND owner.subscription_id<>s.id)
   THEN 'A website in another subscription uses a DNS zone of this one. Move its DNS first.' END
 ],NULL)
FROM subscriptions s WHERE s.id=$1`, id).Scan(pq.Array(&contents.Websites), pq.Array(&contents.Databases), pq.Array(&contents.Mailboxes),
		&contents.Backups, &contents.BackupBytes, &contents.Logins, &contents.Tasks, &contents.Managed, &contents.Ended, &contents.Deleting, &contents.Stopped, pq.Array(&contents.Blocked))
	return contents, err
}

func (s *SQLStore) SubscriptionContents(ctx context.Context, subscriptionID int64) (types.SubscriptionContents, error) {
	if s == nil || s.db == nil {
		return types.SubscriptionContents{}, errors.New("quota database is not configured")
	}
	return readSubscriptionContents(ctx, s.db, subscriptionID)
}

// DeleteSubscription records the decision and queues the teardown. From then on
// the database refuses any other change to this subscription.
func (s *SQLStore) DeleteSubscription(ctx context.Context, req types.DeleteSubscriptionReq) error {
	if s == nil || s.db == nil || s.river == nil {
		return errors.New("subscription deletion is not configured")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := LockSubscriptionMutationTx(ctx, tx, req.SubscriptionID); err != nil {
		return err
	}
	var name string
	if err := tx.QueryRowContext(ctx, `SELECT name FROM subscriptions WHERE id=$1 FOR UPDATE`, req.SubscriptionID).Scan(&name); err != nil {
		return err
	}
	contents, err := readSubscriptionContents(ctx, tx, req.SubscriptionID)
	if err != nil {
		return err
	}
	if contents.Managed {
		return &types.InputError{Message: "Your billing system manages this subscription. Cancel it there, and the billing system removes it here."}
	}
	if strings.TrimSpace(req.Confirmation) != name {
		return &types.InputError{Field: "confirmation", Message: "Type the subscription name exactly as shown: " + name}
	}
	if req.Fingerprint != contents.Fingerprint() {
		return &types.InputError{Message: "This subscription changed after you opened this page. Reload the page and check the list again."}
	}
	if len(contents.Blocked) > 0 {
		return &types.InputError{Message: strings.Join(contents.Blocked, " ")}
	}
	if err := StopMailTx(ctx, tx, req.SubscriptionID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE subscriptions SET status='cancelled',deletion_requested_at=now(),updated_at=now() WHERE id=$1`, req.SubscriptionID); err != nil {
		return err
	}
	if _, err := s.river.InsertTx(ctx, tx, DeleteSubscriptionArgs{SubscriptionID: req.SubscriptionID}, nil); err != nil {
		return fmt.Errorf("enqueue subscription deletion: %w", err)
	}
	return tx.Commit()
}

// StopMailTx closes every mailbox of a subscription at once. It must run before
// the subscription is marked as ending, because no change is accepted after that.
func StopMailTx(ctx context.Context, tx *sql.Tx, subscriptionID int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE mail_domains SET effective_enabled=false,updated_at=now() WHERE subscription_id=$1 AND effective_enabled`, subscriptionID)
	return err
}

// RetrySubscriptionDeletion continues a confirmed deletion that ran out of
// attempts. The confirmation still stands, so nobody has to repeat it.
func (s *SQLStore) RetrySubscriptionDeletion(ctx context.Context, subscriptionID int64) error {
	if s == nil || s.db == nil || s.river == nil {
		return errors.New("subscription deletion is not configured")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var requested bool
	if err := tx.QueryRowContext(ctx, `SELECT deletion_requested_at IS NOT NULL FROM subscriptions WHERE id=$1 FOR UPDATE`, subscriptionID).Scan(&requested); err != nil {
		return err
	}
	if !requested {
		return &types.InputError{Message: "Nobody has deleted this subscription yet. Open its Delete tab to do so."}
	}
	if _, err := s.river.InsertTx(ctx, tx, DeleteSubscriptionArgs{SubscriptionID: subscriptionID}, nil); err != nil {
		return fmt.Errorf("enqueue subscription deletion: %w", err)
	}
	return tx.Commit()
}

// DeleteCustomer removes the profile and the panel sign-in. Subscriptions go
// first, one by one, so nobody deletes several websites with a single click.
func (s *SQLStore) DeleteCustomer(ctx context.Context, customerID int64, confirmation string) error {
	if s == nil || s.db == nil {
		return errors.New("quota database is not configured")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	customer, err := selectCustomerTx(ctx, tx, customerID)
	if err != nil {
		return err
	}
	var subscriptions int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM subscriptions WHERE customer_id=$1`, customerID).Scan(&subscriptions); err != nil {
		return err
	}
	if subscriptions > 0 {
		return &types.InputError{Message: "This customer still has subscriptions. Delete them first, then delete the customer."}
	}
	if !strings.EqualFold(strings.TrimSpace(confirmation), customer.Email) {
		return &types.InputError{Field: "confirmation", Message: "Type the customer's email address exactly as shown: " + customer.Email}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM customers WHERE id=$1`, customerID); err != nil {
		return err
	}
	if customer.LoginUserID > 0 {
		if err := removeClientUserTx(ctx, tx, customer.LoginUserID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// removeClientUserTx deletes the sign-in. Audit history must keep pointing at
// someone, so a user who appears in it stays as an anonymous, unusable record.
func removeClientUserTx(ctx context.Context, tx *sql.Tx, userID int64) error {
	if _, err := tx.ExecContext(ctx, `SAVEPOINT remove_user`); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id=$1 AND role='client'`, userID)
	if err == nil {
		return nil
	}
	var state interface{ SQLState() string }
	if !errors.As(err, &state) || state.SQLState() != "23503" && state.SQLState() != "23001" {
		return err
	}
	if _, err := tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT remove_user`); err != nil {
		return err
	}
	for _, table := range []string{"sessions", "login_challenges", "customer_login_tokens", "passkey_accounts", "passkey_ceremonies", "user_recovery_codes", "user_totp", "database_manager_grants", "adminer_tokens", "notification_preferences"} {
		column := "user_id"
		switch table {
		case "database_manager_grants":
			column = "actor_user_id"
		case "adminer_tokens":
			column = "owner_user_id"
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE `+column+`=$1`, userID); err != nil {
			return fmt.Errorf("remove sign-in from %s: %w", table, err)
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE users SET email=$2,password_hash='!deleted',updated_at=now() WHERE id=$1 AND role='client'`, userID, "deleted-user-"+strconv.FormatInt(userID, 10)+"@deleted.invalid")
	return err
}
