package quota

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/mailrules"
	controlpolicy "github.com/nakroteck/nakpanel/internal/control/policy"
)

type ruleTarget struct {
	mailrules.Record
	address, hash string
}

func (s *SQLStore) mailboxRulesTx(ctx context.Context, tx *sql.Tx, subscription, site, box int64) (ruleTarget, error) {
	var item ruleTarget
	if err := lockActiveSubscriptionTx(ctx, tx, subscription); err != nil {
		return item, mailrules.ErrUnavailable
	}
	base, patch, err := effectiveSubscriptionPolicyTx(ctx, tx, subscription)
	if err != nil {
		return item, mailrules.ErrUnavailable
	}
	p, err := controlpolicy.Resolve(base, patch, nil)
	if err != nil || !p.Permissions.Mail || !p.Mail.Enabled || p.Resources.MaxMailboxes == 0 {
		return item, mailrules.ErrUnavailable
	}
	// Domain mutations already serialize on the subscription advisory lock
	// held above. The convergence worker takes a domain row lock before its
	// account guard can get that advisory lock. Locking d here would invert
	// the order and deadlock when editing rules during mail configuration.
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT lower(m.local_part)||'@'||d.domain,m.password_hash,m.autoresponder
 FROM mailboxes m JOIN mail_domains d ON d.id=m.mail_domain_id
 JOIN sites s ON s.id=d.site_id AND s.subscription_id=d.subscription_id AND s.domain=d.domain
 WHERE d.subscription_id=$1 AND s.id=$2 AND m.id=$3 AND m.enabled AND d.enabled AND d.effective_enabled
 AND NOT d.delete_requested AND s.removal_state='none' FOR UPDATE OF m`, subscription, site, box).Scan(&item.address, &item.hash, &raw)
	if err != nil || json.Unmarshal(raw, &item.Record) != nil {
		return item, mailrules.ErrUnavailable
	}
	item.AllowReply = p.Mail.Autoresponders
	return item, nil
}

func (s *SQLStore) ReadMailboxRules(ctx context.Context, subscription, site, box int64) (mailrules.Record, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mailrules.Record{}, mailrules.ErrService
	}
	defer tx.Rollback()
	target, err := s.mailboxRulesTx(ctx, tx, subscription, site, box)
	return target.Record, err
}

func saveRuleRecord(ctx context.Context, tx *sql.Tx, box int64, record mailrules.Record) error {
	body, err := json.Marshal(record)
	if err != nil {
		return mailrules.ErrService
	}
	if _, err = tx.ExecContext(ctx, "UPDATE mailboxes SET autoresponder=$2,updated_at=now() WHERE id=$1", box, string(body)); err != nil {
		return mailrules.ErrService
	}
	if tx.Commit() != nil {
		return mailrules.ErrService
	}
	return nil
}

func (s *SQLStore) UpdateMailboxRules(ctx context.Context, subscription, site, box, revision int64, password string, settings mailrules.Settings) error {
	return s.updateMailboxRules(ctx, subscription, site, box, revision, password, settings, mailrules.Apply)
}

func (s *SQLStore) updateMailboxRules(ctx context.Context, subscription, site, box, revision int64, password string, settings mailrules.Settings, apply func(context.Context, int64, string, string, mailrules.Settings) error) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if len(password) == 0 || len(password) > 1024 {
		return mailrules.ErrPassword
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mailrules.ErrService
	}
	defer tx.Rollback()
	item, err := s.mailboxRulesTx(ctx, tx, subscription, site, box)
	if err != nil {
		return err
	}
	if revision != item.Revision {
		return mailrules.ErrStale
	}
	if settings.Reply != "" && !item.AllowReply {
		return mailrules.ErrUnavailable
	}
	if err = settings.Validate(item.address, time.Now()); err != nil {
		return err
	}
	if ok, err := auth.VerifyPassword(password, item.hash); err != nil || !ok {
		return mailrules.ErrPassword
	}
	next := mailrules.Record{Settings: settings, Pending: true, Revision: revision + 1}
	// Durably reserve the mailbox before touching Stalwart. A timeout at any
	// point leaves a visible, retryable pending state and protects the address.
	if err = saveRuleRecord(ctx, tx, box, next); err != nil {
		return err
	}
	tx, err = s.db.BeginTx(ctx, nil)
	if err != nil {
		return mailrules.ErrService
	}
	defer tx.Rollback()
	locked, err := s.mailboxRulesTx(ctx, tx, subscription, site, box)
	if err != nil {
		return err
	}
	if locked.Revision != next.Revision || !locked.Pending || locked.hash != item.hash || locked.address != item.address || settings.Reply != "" && !locked.AllowReply {
		return mailrules.ErrStale
	}
	if err = apply(ctx, box, locked.address, password, settings); err != nil {
		return err
	}
	next.Pending = false
	return saveRuleRecord(ctx, tx, box, next)
}
