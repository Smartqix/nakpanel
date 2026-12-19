package workspace

import (
	"context"
	"database/sql"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/types"
)

// These ceilings may be shared with sibling sites in the subscription.
// A hidden feature is omitted even from the limits response.
type SiteLimits struct {
	DiskMB          int  `json:"disk_mb"`
	TrafficMB       int  `json:"traffic_mb"`
	CPUPercent      int  `json:"cpu_percent"`
	MemoryMB        int  `json:"memory_mb"`
	MaxProcesses    int  `json:"max_processes"`
	Mailboxes       *int `json:"max_mailboxes,omitempty"`
	MailAliases     *int `json:"max_mail_aliases,omitempty"`
	ScheduledTasks  *int `json:"max_scheduled_tasks,omitempty"`
	Backups         *int `json:"max_backups,omitempty"`
	BackupStorageMB *int `json:"backup_storage_mb,omitempty"`
}

type MailboxStatus struct {
	ID      int64 `json:"id"`
	Enabled bool  `json:"enabled"`
	QuotaMB int   `json:"quota_mb"`
}

type CronStatus struct {
	ID        int64      `json:"id"`
	Kind      string     `json:"kind"`
	Enabled   bool       `json:"enabled"`
	Schedule  string     `json:"schedule"`
	Timezone  string     `json:"timezone"`
	State     string     `json:"state"`
	LastRun   string     `json:"last_run_state,omitempty"`
	LastRunAt *time.Time `json:"last_run_at,omitempty"`
}

type SiteResource struct {
	SiteID    int64            `json:"site_id"`
	Domain    string           `json:"domain"`
	Mail      *MailStatus      `json:"mail,omitempty"`
	Mailboxes *[]MailboxStatus `json:"mailboxes,omitempty"`
	Tasks     *TaskStatus      `json:"scheduled_tasks,omitempty"`
	Cron      *[]CronStatus    `json:"cron,omitempty"`
	Backups   *[]BackupStatus  `json:"backups,omitempty"`
	Limits    *SiteLimits      `json:"limits,omitempty"`
	Truncated bool             `json:"truncated"`
}

func (s SiteStatus) BackupRequest() (types.CreateBackupReq, int64, bool) {
	return types.CreateBackupReq{SiteID: s.SiteID, Domain: s.Domain, SubscriptionID: s.subscriptionID}, s.customerID, s.backupAllowed
}

// Read policy, scope, summary and recent items from the same snapshot.
func (s *Store) ReadSiteResource(ctx context.Context, actor auth.SessionUser, id int64, resource string) (SiteResource, error) {
	if s == nil || s.db == nil {
		return SiteResource{}, errorsNewWorkspaceDB()
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return SiteResource{}, err
	}
	defer tx.Rollback()
	status, err := readSiteStatus(ctx, tx, actor, id)
	if err != nil {
		return SiteResource{}, err
	}
	out := SiteResource{SiteID: id, Domain: status.Domain}
	switch {
	case resource == "limits":
		out.Limits = &status.limits
	case resource == "mail" && status.Mail != nil:
		out.Mail = status.Mail
		out.Mailboxes, out.Truncated, err = recentItems(ctx, tx, status, `
SELECT m.id,m.enabled,m.quota_mb FROM mailboxes m JOIN mail_domains d ON d.id=m.mail_domain_id
WHERE d.site_id=$1 AND d.subscription_id=$2 AND d.domain=$3
ORDER BY m.id DESC LIMIT $4`, func(rows *sql.Rows, m *MailboxStatus) error { return rows.Scan(&m.ID, &m.Enabled, &m.QuotaMB) }, status.Domain)
	case resource == "cron" && status.Tasks != nil:
		out.Tasks = status.Tasks
		out.Cron, out.Truncated, err = recentItems(ctx, tx, status, `
SELECT t.id,t.kind,t.enabled,t.schedule,t.timezone,t.convergence_status,COALESCE(r.status,''),r.created_at
FROM scheduled_tasks t LEFT JOIN LATERAL (
 SELECT status,created_at FROM scheduled_task_runs WHERE task_id=t.id ORDER BY created_at DESC,id DESC LIMIT 1
) r ON true WHERE t.site_id=$1 AND t.subscription_id=$2 ORDER BY t.id DESC LIMIT $3`, func(rows *sql.Rows, c *CronStatus) error {
			return rows.Scan(&c.ID, &c.Kind, &c.Enabled, &c.Schedule, &c.Timezone, &c.State, &c.LastRun, &c.LastRunAt)
		})
	case resource == "backups" && status.backupAllowed:
		out.Backups, out.Truncated, err = recentItems(ctx, tx, status, `
SELECT id,status,created_at,size_bytes FROM backups
WHERE site_id=$1 AND subscription_id=$2 AND customer_id=$3 AND target_kind='site'
ORDER BY created_at DESC,id DESC LIMIT $4`, func(rows *sql.Rows, b *BackupStatus) error { return rows.Scan(&b.ID, &b.State, &b.CreatedAt, &b.Size) }, status.customerID)
	default:
		return SiteResource{}, ErrNotFound
	}
	if err != nil {
		return SiteResource{}, err
	}
	return out, tx.Commit()
}

func recentItems[T any](ctx context.Context, tx *sql.Tx, status SiteStatus, query string, scan func(*sql.Rows, *T) error, extra ...any) (*[]T, bool, error) {
	const limit = 50
	args := append([]any{status.SiteID, status.subscriptionID}, extra...)
	rows, err := tx.QueryContext(ctx, query, append(args, limit+1)...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	items := []T{}
	for rows.Next() {
		if len(items) == limit {
			return &items, true, nil
		}
		var item T
		if err := scan(rows, &item); err != nil {
			return nil, false, err
		}
		items = append(items, item)
	}
	return &items, false, rows.Err()
}
