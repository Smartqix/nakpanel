package dnstemplate

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"testing"

	"github.com/nakroteck/nakpanel/internal/testutil/removaldb"
	"github.com/nakroteck/nakpanel/internal/types"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverdatabasesql"
	"github.com/riverqueue/river/rivermigrate"
)

func dnsFixture(t *testing.T) (*sql.DB, *Manager) {
	t.Helper()
	db := removaldb.New(t, "")
	driver := riverdatabasesql.New(db)
	m, err := rivermigrate.New(driver, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.Migrate(context.Background(), rivermigrate.DirectionUp, nil); err != nil {
		t.Fatal(err)
	}
	client, err := river.NewClient(driver, &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	return db, NewManager(db, client)
}

func TestProviderDefaultsTwoNameserversAndMatchingSOA(t *testing.T) {
	template := types.DNSTemplateRevision{Records: []types.DNSTemplateRecord{{StableKey: "apex-a", Scope: "all", HostTemplate: "@", Type: "A", ValueTemplate: "<ip.web>", TTL: 3600}}}
	result, err := withProviderDefaults(template, types.DNSProviderDefaults{PrimaryNameserver: "ns1.provider.test", SecondaryNameserver: "ns2.provider.test"})
	if err != nil {
		t.Fatal(err)
	}
	if result.SOA.PrimaryNameserver != "ns1.provider.test" || len(result.Records) != 3 {
		t.Fatalf("invalid provider defaults: %+v", result)
	}
	for _, record := range result.Records {
		if record.Type == "MX" || record.Type == "TXT" || record.Type == "AAAA" {
			t.Fatal("invented a service record")
		}
	}
}

func TestProviderDefaultsSharedIPWarning(t *testing.T) {
	if !nameserversShareAddress([]net.IP{net.ParseIP("192.0.2.1")}, []net.IP{net.ParseIP("192.0.2.1")}) {
		t.Fatal("shared host was presented as redundant")
	}
	if nameserversShareAddress([]net.IP{net.ParseIP("192.0.2.1")}, []net.IP{net.ParseIP("192.0.2.2")}) {
		t.Fatal("unrelated addresses conflated")
	}
}

func TestProviderDefaultsDoNotChangeExistingZones(t *testing.T) {
	db, manager := dnsFixture(t)
	ctx := context.Background()
	view, err := manager.View(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = manager.SaveProviderDefaults(ctx, 1, view.Template.OptimisticRevision, types.DNSProviderDefaults{PrimaryNameserver: "ns1.provider.test", SecondaryNameserver: "ns2.provider.test"}); err != nil {
		t.Fatal(err)
	}
	var jobs int
	if err = db.QueryRow(`SELECT count(*) FROM river_job`).Scan(&jobs); err != nil || jobs != 0 {
		t.Fatalf("saving defaults queued zone changes: %d %v", jobs, err)
	}
}

func TestStalePreviewLeavesZone(t *testing.T) {
	db, manager := dnsFixture(t)
	ctx := context.Background()
	preview, err := manager.Preview(ctx, 1, "all", 0)
	if err != nil {
		t.Fatal(err)
	}
	view, err := manager.View(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = manager.SaveSettings(ctx, 1, types.DNSTemplateSettingsInput{ExpectedRevision: view.Template.OptimisticRevision, SOA: view.Template.SOA, ZoneStatus: "active", SubdomainPolicy: "parent"})
	if err != nil {
		t.Fatal(err)
	}
	if err = manager.ApplyPreview(ctx, 1, preview.ID, preview.PreviewToken, "APPLY DNS TEMPLATE"); !errors.Is(err, ErrStalePreview) {
		t.Fatalf("stale apply: %v", err)
	}
	var jobs int
	if err = db.QueryRow(`SELECT count(*) FROM river_job WHERE kind='sync_dns_template'`).Scan(&jobs); err != nil || jobs != 0 {
		t.Fatalf("stale preview queued a mutation: %d %v", jobs, err)
	}
}

func TestMoveDeletionKeepsSibling(t *testing.T) {
	db, _ := dnsFixture(t)
	parent := removaldb.Site(t, db, 1, "parent.test", nil)
	child := removaldb.Site(t, db, 1, "child.parent.test", parent)
	var oldZone, newZone int64
	if err := db.QueryRow(`INSERT INTO dns_zones(owner_user_id,site_id,domain,address,serial,status,template_revision) VALUES(1,$1,'parent.test','192.0.2.1',1,'active',1) RETURNING id`, parent).Scan(&oldZone); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`INSERT INTO dns_zones(owner_user_id,site_id,domain,address,serial,status,template_revision) VALUES(1,$1,'child.parent.test','192.0.2.1',1,'active',1) RETURNING id`, child).Scan(&newZone); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO dns_template_deletions(zone_id,owner_site_id,template_record_key) VALUES($1,$2,'www-a'),($1,$3,'www-a')`, oldZone, parent, child); err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err = moveDNSDeletionsTx(context.Background(), tx, oldZone, newZone, child); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = tx.QueryRow(`SELECT count(*) FROM dns_template_deletions WHERE zone_id=$1 AND owner_site_id=$2`, newZone, child).Scan(&count); err != nil || count != 1 {
		t.Fatalf("child deletion lost %d %v", count, err)
	}
	if err = tx.QueryRow(`SELECT count(*) FROM dns_template_deletions WHERE zone_id=$1 AND owner_site_id=$2`, oldZone, parent).Scan(&count); err != nil || count != 1 {
		t.Fatalf("sibling deletion changed %d %v", count, err)
	}
}

func TestDNSSECSigningRequiresGrantAndExplicitDSRemoval(t *testing.T) {
	db, m := dnsFixture(t)
	ctx := context.Background()
	id := removaldb.Site(t, db, 1, "signed.test", nil)
	if _, err := db.Exec(`INSERT INTO dns_zones(owner_user_id,site_id,domain,address,serial,status,template_revision) VALUES(1,$1,'signed.test','192.0.2.1',1,'active',1)`, id); err != nil {
		t.Fatal(err)
	}
	input := types.DNSZoneModeInput{ExpectedRevision: 1, Mode: "primary", Signing: "enable"}
	if err := m.SetZoneMode(ctx, id, input); err == nil {
		t.Fatal("signed without grant")
	}
	if _, err := db.Exec(`UPDATE subscription_entitlements SET allow_dns=true,hosting_policy='{"schema_version":1,"permissions":{"dns":true},"dns":{"enabled":true,"dnssec":true}}' WHERE subscription_id=1`); err != nil {
		t.Fatal(err)
	}
	if err := m.SetZoneMode(ctx, id, input); err != nil {
		t.Fatal(err)
	}
	if err := m.SetZoneMode(ctx, id, input); !errors.Is(err, ErrStalePreview) {
		t.Fatalf("replayed revision: %v", err)
	}
	input.ExpectedRevision++
	input.Mode = "disabled"
	input.Signing = ""
	if err := m.SetZoneMode(ctx, id, input); err == nil {
		t.Fatal("disabled without DS acknowledgment")
	}
	input.Signing = "disable-after-ds-removal"
	if err := m.SetZoneMode(ctx, id, input); err != nil {
		t.Fatal(err)
	}
	var off bool
	if err := db.QueryRow(`SELECT NOT dnssec_enabled AND mode='disabled' FROM dns_zones WHERE site_id=$1`, id).Scan(&off); err != nil || !off {
		t.Fatalf("wrong zone state %v", err)
	}
}
