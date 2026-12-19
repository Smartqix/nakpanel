package panelhttp

import (
	"context"
	"net/http"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/control/web"
)

// Only use subscription IDs already authorized by the workspace, including
// the filtered Support View. Bound both the time window and the query deadline.
func (s *Server) loadUsageTrend(r *http.Request, d dashboard.Data, v *web.WorkspaceView) {
	if v.Route != "subscription-detail" || v.Tab != "resources" || s.securityDB == nil || !workspaceDetailVisible(v.Route, v.DetailID, d) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	v.UsageHistoryError = true
	rows, e := s.securityDB.QueryContext(ctx, `SELECT DISTINCT ON ((recorded_at AT TIME ZONE 'UTC')::date)
 recorded_at, disk_bytes, traffic_bytes FROM subscription_usage_history
 WHERE subscription_id=$1 AND recorded_at<=now() AND recorded_at >= (date_trunc('day',now() AT TIME ZONE 'UTC')-interval '13 days') AT TIME ZONE 'UTC'
 ORDER BY (recorded_at AT TIME ZONE 'UTC')::date DESC,recorded_at DESC,id DESC LIMIT 14`, v.DetailID)
	if e != nil {
		return
	}
	defer rows.Close()
	var history []web.UsagePoint
	for rows.Next() {
		var p web.UsagePoint
		if rows.Scan(&p.Recorded, &p.Disk, &p.Traffic) != nil {
			return
		}
		history = append(history, p)
	}
	if rows.Err() != nil {
		return
	}
	v.UsageHistory = history
	v.UsageHistoryError = false
}
