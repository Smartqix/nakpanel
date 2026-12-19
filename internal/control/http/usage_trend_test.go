package panelhttp

import (
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/control/web"
	"github.com/nakroteck/nakpanel/internal/testutil/operationsdb"
	"github.com/nakroteck/nakpanel/internal/types"
	"net/http/httptest"
	"testing"
)

func TestUsageTrendCountsLatestMeasurementPerVisibleDay(t *testing.T) {
	db := operationsdb.New(t)
	if _, e := db.Exec(`INSERT INTO subscription_usage_history(subscription_id,period_start,site_bytes,database_bytes,backup_bytes,disk_bytes,traffic_bytes,recorded_at)
 SELECT 1,CURRENT_DATE,1,1,1,n,n,now()-interval '1 day' * d FROM (VALUES(13,50),(13,60),(0,100),(14,90)) t(d,n) ORDER BY n`); e != nil {
		t.Fatal(e)
	}
	h := Server{securityDB: db}
	v := web.WorkspaceView{DetailID: 1, Route: "subscription-detail", Tab: "resources"}
	req := httptest.NewRequest("GET", "/subscriptions/1?tab=resources", nil)
	h.loadUsageTrend(req, dashboard.Data{}, &v)
	if len(v.UsageHistory) != 0 {
		t.Fatal("invisible subscription")
	}
	h.loadUsageTrend(req, dashboard.Data{Subscriptions: []types.SubscriptionSummary{{ID: 1}}}, &v)
	if v.UsageHistoryError || len(v.UsageHistory) != 2 || v.UsageHistory[0].Disk != 100 || v.UsageHistory[1].Disk != 60 {
		t.Fatalf("%v %v", v.UsageHistory, v.UsageHistoryError)
	}
}
