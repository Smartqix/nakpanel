package provision

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/lib/pq"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/failure"
	"github.com/nakroteck/nakpanel/internal/control/operations"
)

// retryableOperations bring the server in line with saved settings, so running
// them again is safe. Anything that copies, replaces or executes is started
// again by a person from its own page instead.
var retryableOperations = []string{
	"create_site", "create_database", "issue_cert", "install_custom_cert", "configure_webmail",
	"configure_dns_zone", "configure_mail", "reconcile_system", "set_hosting_state", "delete_subscription",
}

type operationFailure struct {
	jobID  int64
	raw    string
	failed bool
	newest bool
}

// operationFailures reads the last recorded error of each operation, and whether
// newer work of the same kind has replaced it.
func (m *OperationsManager) operationFailures(ctx context.Context, ids []int64) (map[int64]operationFailure, error) {
	result := map[int64]operationFailure{}
	if len(ids) == 0 {
		return result, nil
	}
	rows, err := m.db.QueryContext(ctx, `SELECT operation.id, job.id, COALESCE(job.errors[array_length(job.errors,1)]->>'error',''), operation.state IN('failed','waiting_retry'),
 NOT EXISTS(SELECT 1 FROM operations newer WHERE newer.kind=operation.kind AND newer.resource_kind=operation.resource_kind AND newer.resource_id=operation.resource_id AND newer.id>operation.id)
FROM operations operation
JOIN LATERAL (SELECT river_job_id FROM operation_attempts WHERE operation_id=operation.id AND river_job_id IS NOT NULL ORDER BY number DESC LIMIT 1) attempt ON true
JOIN river_job job ON job.id=attempt.river_job_id
WHERE operation.id=ANY($1)`, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var item operationFailure
		if err := rows.Scan(&id, &item.jobID, &item.raw, &item.failed, &item.newest); err != nil {
			return nil, err
		}
		item.raw = strings.TrimPrefix(item.raw, "JobCancelError: ")
		result[id] = item
	}
	return result, rows.Err()
}

func operationStopped(state operations.State) bool {
	return state == operations.StateFailed || state == operations.StateWaitingRetry
}

func describeOperationFailure(operation *operations.Operation, found operationFailure) {
	cause := failure.Explain(operation.Kind, found.raw)
	operation.Cause = &cause
	operation.CanRetry = found.jobID > 0 && found.newest && slices.Contains(retryableOperations, operation.Kind)
}

// Page adds the plain cause of each failure to the stored rows.
func (m *OperationsManager) Page(ctx context.Context, actor auth.SessionUser, view string, f operations.Filter) (operations.Page, error) {
	page, err := m.Store.Page(ctx, actor, view, f)
	if err != nil {
		return page, err
	}
	var ids []int64
	for _, task := range page.Tasks {
		if operationStopped(task.State) {
			ids = append(ids, task.ID)
		}
	}
	for _, issue := range page.Issues {
		if issue.OperationID > 0 {
			ids = append(ids, issue.OperationID)
		}
	}
	found, err := m.operationFailures(ctx, ids)
	if err != nil {
		return page, err
	}
	for i := range page.Tasks {
		if operationStopped(page.Tasks[i].State) {
			describeOperationFailure(&page.Tasks[i], found[page.Tasks[i].ID])
		}
	}
	for i := range page.Issues {
		describeIssue(&page.Issues[i], found[page.Issues[i].OperationID])
	}
	return page, nil
}

// describeIssue adds the cause only when the linked work itself failed. An issue
// found by a check already says what is wrong in its summary.
func describeIssue(issue *operations.Issue, found operationFailure) {
	if issue.ResolvedAt != nil || !found.failed {
		return
	}
	kind := issue.Kind
	if kind == "operation_failed" {
		kind, _, _ = strings.Cut(issue.Condition, ":")
	}
	cause := failure.Explain(kind, found.raw)
	issue.Cause = &cause
}

func (m *OperationsManager) Issue(ctx context.Context, actor auth.SessionUser, id int64) (operations.Issue, error) {
	issue, err := m.Store.Issue(ctx, actor, id)
	if err != nil {
		return issue, err
	}
	found, err := m.operationFailures(ctx, []int64{issue.OperationID})
	if err != nil {
		return issue, err
	}
	describeIssue(&issue, found[issue.OperationID])
	return issue, nil
}

func (m *OperationsManager) Operation(ctx context.Context, actor auth.SessionUser, id int64) (operations.OperationDetail, error) {
	detail, err := m.Store.Operation(ctx, actor, id)
	if err != nil || !operationStopped(detail.Operation.State) {
		return detail, err
	}
	found, err := m.operationFailures(ctx, []int64{id})
	if err != nil {
		return detail, err
	}
	describeOperationFailure(&detail.Operation, found[id])
	if actor.Role == auth.RoleAdmin {
		detail.Technical = found[id].raw
	}
	return detail, nil
}

// RetryOperation runs the failed work again now. The worker reloads the current
// settings, so it applies what is saved today.
func (m *OperationsManager) RetryOperation(ctx context.Context, actor auth.SessionUser, id int64) error {
	detail, err := m.Operation(ctx, actor, id)
	if err != nil {
		return err
	}
	if !detail.Operation.CanRetry || m.queue == nil {
		return operations.ErrConflict
	}
	found, err := m.operationFailures(ctx, []int64{id})
	if err != nil {
		return err
	}
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := m.queue.JobRetryTx(ctx, tx, found[id].jobID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return operations.ErrConflict
		}
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events(actor_user_id,action,target_type,target_id,metadata) VALUES($1,'operations.retry_requested','operation',$2,jsonb_build_object('kind',$3::text))`, actor.ID, id, detail.Operation.Kind); err != nil {
		return err
	}
	return tx.Commit()
}
