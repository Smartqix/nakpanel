package ops

import (
	"testing"
	"time"
)

func TestRecentFPMWarnings(t *testing.T) {
	now := time.Date(2026, 12, 22, 10, 30, 0, 0, time.Local)
	log := []byte(`[22-Dec-2026 09:29:59] WARNING: server reached pm.max_children
[22-Dec-2026 10:30:00] WARNING: [pool a] server reached pm.max_children setting (5)
[22-Dec-2026 10:35:01] WARNING: server reached pm.max_children
[22-Dec-2026 10:29:59] NOTICE: ready
`)
	if n := recentFPMWarnings(log, now); n != 1 {
		t.Fatal(n)
	}
}
