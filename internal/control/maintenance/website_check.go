package maintenance

import (
	"context"
	"database/sql"
	"time"

	"github.com/nakroteck/nakpanel/internal/site"
	"github.com/riverqueue/river"
	"golang.org/x/sync/errgroup"
)

type WebsiteCheckArgs struct{}

func (WebsiteCheckArgs) Kind() string                 { return "maintenance_check_websites" }
func (WebsiteCheckArgs) InsertOpts() river.InsertOpts { return uniqueSweepOpts() }

type WebsiteCheckWorker struct {
	river.WorkerDefaults[WebsiteCheckArgs]
	db    *sql.DB
	check func(context.Context, string) error
}

func NewWebsiteCheckWorker(db *sql.DB) *WebsiteCheckWorker {
	return &WebsiteCheckWorker{db: db, check: site.CheckWebsiteHTTPS}
}

type websiteCheckTarget struct {
	id        int64
	domain    string
	attempted time.Time
}

const websiteCheckOwnerJoins = `
	JOIN subscriptions sub ON sub.id = s.subscription_id
	JOIN customers c ON c.id = sub.customer_id`

const websiteCheckEligible = `s.status = 'active' AND s.desired_status = 'active' AND s.tls_status = 'active'
	  AND s.removal_state = 'none' AND sub.status = 'active' AND c.status = 'active'
	  AND (c.reseller_id IS NULL OR EXISTS (
		SELECT 1 FROM reseller_accounts r JOIN reseller_subscriptions a ON a.reseller_id = r.id
		WHERE r.id = c.reseller_id AND r.status = 'active' AND a.status = 'active'))`

// Reserve a bounded batch before making network requests. Failed and successful
// sites take the same turn in the rotation. A renamed host starts fresh.
const claimWebsiteChecks = `WITH due AS (
	SELECT s.id, s.domain
	FROM sites s` + websiteCheckOwnerJoins + `
	LEFT JOIN site_website_checks h ON h.site_id = s.id AND h.domain = s.domain
	WHERE ` + websiteCheckEligible + `
	  AND (h.last_attempted_at IS NULL OR h.last_attempted_at <= now() - interval '5 minutes')
	ORDER BY h.last_attempted_at NULLS FIRST, s.id
	LIMIT 16 FOR UPDATE OF s SKIP LOCKED
)
INSERT INTO site_website_checks AS h (site_id, domain, last_attempted_at)
SELECT id, domain, now() FROM due
ON CONFLICT (site_id) DO UPDATE SET
	domain = EXCLUDED.domain, last_attempted_at = EXCLUDED.last_attempted_at,
	last_successful_at = CASE WHEN h.domain = EXCLUDED.domain THEN h.last_successful_at END
WHERE h.domain <> EXCLUDED.domain OR h.last_attempted_at <= now() - interval '5 minutes'
RETURNING site_id, domain, last_attempted_at`

func (w *WebsiteCheckWorker) Work(ctx context.Context, _ *river.Job[WebsiteCheckArgs]) error {
	rows, err := w.db.QueryContext(ctx, claimWebsiteChecks)
	if err != nil {
		return err
	}
	defer rows.Close()
	var targets []websiteCheckTarget
	for rows.Next() {
		var target websiteCheckTarget
		if err := rows.Scan(&target.id, &target.domain, &target.attempted); err != nil {
			return err
		}
		targets = append(targets, target)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	var group errgroup.Group
	group.SetLimit(4)
	for _, target := range targets {
		group.Go(func() error {
			if err := w.check(ctx, target.domain); err != nil {
				// Site failures retain the previous success. Shutdown still cancels the job.
				return ctx.Err()
			}
			_, err := w.db.ExecContext(ctx, `UPDATE site_website_checks h
SET last_successful_at = clock_timestamp()
FROM sites s`+websiteCheckOwnerJoins+`
WHERE h.site_id = $1 AND h.domain = $2 AND h.last_attempted_at = $3
AND s.id = h.site_id AND s.domain = h.domain AND `+websiteCheckEligible,
				target.id, target.domain, target.attempted)
			return err
		})
	}
	return group.Wait()
}
