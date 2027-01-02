package web

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/control/readiness"
)

func TestProductionReadinessCheckTime(t *testing.T) {
	at := time.Date(2027, 1, 2, 2, 3, 4, 0, time.UTC)
	var buf bytes.Buffer
	if err := productionReadiness(dashboard.Data{}, readiness.Report{At: at}).Render(t.Context(), &buf); err != nil {
		t.Fatal(err)
	}
	if html := buf.String(); strings.Contains(html, "@exactTime") || !strings.Contains(html, `Checked <time datetime="2027-01-02T02:03:04Z">`+formatTime(at)+"</time>") {
		t.Fatal("service checks must render the report time, even without any dated rows")
	}
}
