package provision

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/nakroteck/nakpanel/internal/control/quota"
	"github.com/nakroteck/nakpanel/internal/site"
	"github.com/nakroteck/nakpanel/internal/types"
)

var ErrAliasTarget = errors.New("select an active HTTPS website in this subscription")
var ErrDomainReserved = errors.New("this name is already reserved")

// The caller holds the subscription mutation lock. A second create must never
// turn an existing website into a redirect or change its runtime.
func guardDeliveryTx(ctx context.Context, tx *sql.Tx, req types.CreateSiteReq) (int64, error) {
	d := req.Limits.Delivery
	if err := site.ValidateDelivery(req.Domain, d, req.SecureWithSSL); err != nil {
		return 0, err
	}
	base := strings.TrimPrefix(req.Domain, "www.")
	if req.IncludeWWW && (base != req.Domain || len(base) > 249 || d.NoWebsite()) {
		return 0, errors.New("www requires a website with a valid base name")
	}
	var reserved bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sites WHERE domain IN ($1,$2)
 OR (subscription_id<>$3 AND domain LIKE '%.' || $4)) OR EXISTS(SELECT 1 FROM webmail_hosts WHERE hostname IN ($1,$2))
`, base, "www."+base, req.SubscriptionID, req.Domain).Scan(&reserved)
	if err != nil {
		return 0, err
	}
	if reserved {
		return 0, ErrDomainReserved
	}
	if d.Mode == "" {
		return 0, nil
	}
	policy, err := quota.EffectiveSubscriptionPolicyTx(ctx, tx, req.SubscriptionID)
	if err != nil {
		return 0, err
	}
	if d.Mode == "dns" && !policy.Permissions.DNS || d.Mode == "mail" && !(policy.Permissions.Mail && policy.Mail.Enabled && policy.Resources.MaxMailboxes != 0) {
		return 0, quota.ErrExceeded
	}
	if d.Mode != "alias" {
		return 0, nil
	}
	var id int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM sites WHERE domain=$1 AND subscription_id=$2 AND web_mode IN ('','static','spa')
 AND status='active' AND desired_status='active' AND tls_status='active' AND removal_state='none' FOR UPDATE`, d.Target, req.SubscriptionID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrAliasTarget
	}
	if err != nil {
		return 0, err
	}
	var count, limit int
	if err = tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM sites WHERE subscription_id=$1 AND web_mode='alias'),max_domain_aliases FROM subscription_entitlements WHERE subscription_id=$1`, req.SubscriptionID).Scan(&count, &limit); err != nil {
		return 0, err
	}
	if n := limit; n >= 0 && count >= n {
		return 0, fmt.Errorf("%w: domain aliases %d / %d", quota.ErrExceeded, count, n)
	}
	return id, nil
}

// ProvisionMailOnly runs after hosting and DNS initialization. A retry must
// never re-enable a mailbox domain that an operator has since disabled.
func (r *SQLPhase6Repository) ProvisionMailOnly(ctx context.Context, siteID, subscriptionID int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	p, err := quota.EffectiveSubscriptionPolicyTx(ctx, tx, subscriptionID)
	if err != nil {
		return err
	}
	if !p.Permissions.Mail || !p.Mail.Enabled || p.Resources.MaxMailboxes == 0 {
		return quota.ErrExceeded
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO mail_domains(subscription_id,site_id,domain,enabled,dkim_enabled,dmarc_policy)
 SELECT s.subscription_id,s.id,s.domain,true,$3,COALESCE(NULLIF($4,''),'none')
 FROM sites s JOIN subscriptions sub ON sub.id=s.subscription_id
 WHERE s.id=$1 AND s.subscription_id=$2 AND s.web_mode='mail' AND s.removal_state='none' AND s.status='active' AND sub.status='active'
 ON CONFLICT(domain) DO NOTHING`, siteID, subscriptionID, p.Mail.DKIM, p.Mail.DMARCPolicy)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		var same bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM mail_domains WHERE site_id=$1 AND subscription_id=$2)`, siteID, subscriptionID).Scan(&same); err != nil {
			return err
		}
		if !same {
			return errors.New("mail domain is unavailable for this subscription")
		}
		return nil
	}
	if _, err = quota.EnqueueSubscriptionConvergenceTx(ctx, tx, r.river, subscriptionID); err != nil {
		return err
	}
	return tx.Commit()
}
