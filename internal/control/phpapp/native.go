package phpapp

import (
	"context"
	"errors"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/quota"
	"github.com/nakroteck/nakpanel/internal/types"
)

type NativeManager struct {
	Store *SQLStore
	Agent interface {
		NativeApp(context.Context, types.NativeRequest) (types.NativeStatus, error)
	}
}

// Native publication is a bounded synchronous mutation. Keep the same subscription
// and application locks as managed PHP through the agent's atomic route switch.
func (m NativeManager) Run(ctx context.Context, actor auth.SessionUser, siteID int64, c types.NativeCommand) (out types.NativeStatus, err error) {
	if actor.Role != auth.RoleAdmin || actor.ID <= 0 || siteID <= 0 {
		return out, ErrNotFound
	}
	return m.change(ctx, siteID, c, false)
}

// ResumeRestored is called by the operator recovery process. The restored
// reservation and the agent's one-time recovery marker must both match.
func (m NativeManager) ResumeRestored(ctx context.Context, siteID, revision int64) (types.NativeStatus, error) {
	return m.change(ctx, siteID, types.NativeCommand{Action: "start", Revision: revision}, true)
}

func (m NativeManager) change(ctx context.Context, siteID int64, c types.NativeCommand, recovery bool) (out types.NativeStatus, err error) {
	if err = c.Validate(); err != nil {
		return out, err
	}
	if c.Action != "status" {
		// The agent finishes an accepted switch even when a browser disconnects.
		// Keep the SQL lock and reservation until the agent replies.
		if err = ctx.Err(); err != nil {
			return out, err
		}
		ctx = context.WithoutCancel(ctx)
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	tx, err := m.Store.beginMutation(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	record, err := m.Store.lockApplicationTx(ctx, tx, siteID)
	if err != nil {
		return out, err
	}
	spec := record.spec
	if spec.HostingMode != types.PHPHostingModeClassic || record.activeDeploymentID != 0 {
		return out, errors.New("classic site required")
	}
	a := types.EnsureSubscriptionAccountReq{Username: spec.Username, SubscriptionID: spec.SubscriptionID}
	d := types.SubscriptionDomain{Domain: spec.Domain, SiteID: siteID, Policy: spec.Policy, CurrentPHPVersion: spec.PHPVersion, HostingMode: spec.HostingMode, State: record.siteStatus}
	var nativeRevision int64
	err = tx.QueryRowContext(ctx, `SELECT a.home_path,a.desired_state,s.document_root,p.native_revision FROM sites s JOIN subscription_system_accounts a ON a.subscription_id=s.subscription_id JOIN php_applications p ON p.site_id=s.id WHERE s.id=$1 AND s.subscription_id=$2 AND s.removal_state='none'`, siteID, a.SubscriptionID).Scan(&a.HomePath, &a.State, &d.DocumentRoot, &nativeRevision)
	if err != nil {
		return out, err
	}
	if recovery && (nativeRevision <= 0 || nativeRevision != c.Revision) {
		return out, ErrRevisionConflict
	}
	if requireActive(record) != nil {
		d.State = "suspended"
	}
	if c.Action != "status" && c.Action != "stop" && c.Action != "remove" && (a.State != "active" || d.State != "active") {
		return out, ErrInactive
	}
	a.Policy, err = quota.EffectiveSubscriptionPolicyTx(ctx, tx, a.SubscriptionID)
	if err != nil {
		return out, err
	}
	a.Domains = []types.SubscriptionDomain{d}
	out, err = m.Agent.NativeApp(ctx, types.NativeRequest{Command: c, Account: a, Recovery: recovery})
	if err != nil {
		return out, err
	}
	out.Reserved = nativeRevision > 0
	if c.Action != "status" {
		out.Reserved = out.ReleaseID > 0
		if _, err = tx.ExecContext(ctx, `UPDATE php_applications SET native_revision=$1 WHERE id=$2`, out.Revision, spec.ApplicationID); err != nil {
			return out, err
		}
	}
	return out, tx.Commit()
}
