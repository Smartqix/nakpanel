package provision

import (
	"context"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/mailrules"
)

type ruleStore interface {
	ReadMailboxRules(context.Context, int64, int64, int64) (mailrules.Record, error)
	UpdateMailboxRules(context.Context, int64, int64, int64, int64, string, mailrules.Settings) error
}

func (m *Manager) ReadMailboxRules(ctx context.Context, actor auth.SessionUser, sub, site, box int64) (mailrules.Record, error) {
	store, ok := m.quotaStore.(ruleStore)
	if !ok || m.canManageSubscription(ctx, actor, sub) != nil {
		return mailrules.Record{}, ErrForbidden
	}
	return store.ReadMailboxRules(ctx, sub, site, box)
}

func (m *Manager) UpdateMailboxRules(ctx context.Context, actor auth.SessionUser, sub, site, box, rev int64, password string, settings mailrules.Settings) error {
	store, ok := m.quotaStore.(ruleStore)
	if !ok || m.canManageSubscription(ctx, actor, sub) != nil {
		return ErrForbidden
	}
	return store.UpdateMailboxRules(ctx, sub, site, box, rev, password, settings)
}
