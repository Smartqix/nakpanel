package web

import (
	"strings"
	"testing"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestSiteHealthCorrelatesScatteredErrorFields(t *testing.T) {
	now := time.Date(2026, 9, 8, 12, 0, 0, 0, time.UTC)
	site := dashboard.Site{
		ID:            7,
		SettingsError: "read agent response: EOF",
		TLSExpiresAt:  dashboard.NullableTime{Time: now.Add(5 * 24 * time.Hour), Valid: true},
	}

	health := siteHealth(site, now)
	if health.Severity != SeverityCritical {
		t.Fatalf("severity = %v, want critical", health.Severity)
	}
	if !health.NeedsAttention() {
		t.Fatal("a site with an unconverged config must need attention")
	}
	if len(health.Issues) != 2 {
		t.Fatalf("issues = %d, want convergence and expiry", len(health.Issues))
	}
	// The most severe issue leads, so a list column shows the worst problem.
	if health.Issues[0].Severity != SeverityCritical || health.Summary != "Your latest settings were not applied" {
		t.Fatalf("summary = %q (%v), want the critical issue first", health.Summary, health.Issues[0].Severity)
	}
}

func TestSiteHealthIgnoresCertificatesOutsideTheWindow(t *testing.T) {
	now := time.Date(2026, 9, 8, 12, 0, 0, 0, time.UTC)
	site := dashboard.Site{ID: 1, TLSExpiresAt: dashboard.NullableTime{Time: now.Add(90 * 24 * time.Hour), Valid: true}}
	if health := siteHealth(site, now); health.NeedsAttention() {
		t.Fatalf("a certificate valid for 90 days must not raise attention: %+v", health)
	}
}

func TestCapacityPressureShowsOnlyStrainedSubscriptions(t *testing.T) {
	measured := func(id, disk, traffic int64) types.SubscriptionUsage {
		return types.SubscriptionUsage{SubscriptionID: id, DiskBytes: disk << 20, TrafficBytes: traffic << 20, Complete: true, CollectedAt: time.Now()}
	}
	roomy := types.SubscriptionSummary{MaxSites: -1, MaxSubdomains: -1, MaxDomainAliases: -1, MaxDatabases: -1, MaxBackups: -1, BackupStorageMB: -1, MaxMailboxes: -1, MaxFTPAccounts: -1, DiskMB: 1000, BandwidthMB: 1000}
	with := func(id int64, name string, change func(*types.SubscriptionSummary)) types.SubscriptionSummary {
		item := roomy
		item.ID, item.SubscriptionName = id, name
		change(&item)
		return item
	}
	none := func(*types.SubscriptionSummary) {}
	subscriptions := []types.SubscriptionSummary{
		with(1, "Idle", none),
		with(2, "At its domain limit", func(s *types.SubscriptionSummary) { s.MaxSites, s.DomainsUsed = 5, 5 }),
		with(6, "One of one", func(s *types.SubscriptionSummary) { s.MaxSites, s.DomainsUsed = 1, 1 }),
		with(3, "Unlimited", func(s *types.SubscriptionSummary) { s.DomainsUsed = 900 }),
		with(4, "Nearly out of disk", none),
		with(5, "Over its traffic", none),
	}
	data := dashboard.Data{SubscriptionUsage: []types.SubscriptionUsage{measured(1, 10, 10), measured(4, 850, 10), measured(5, 10, 1200)}}
	var got []string
	for _, item := range capacityPressure(subscriptions, data) {
		got = append(got, item.Name+": "+item.Row.Label+" "+item.Severity.Label())
	}
	want := "Over its traffic: Monthly traffic Critical, At its domain limit: Domains Warning, Nearly out of disk: Disk Warning"
	if strings.Join(got, ", ") != want {
		t.Fatalf("pressure = %s, want %s", strings.Join(got, ", "), want)
	}
}
