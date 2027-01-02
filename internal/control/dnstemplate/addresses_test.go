package dnstemplate

import (
	"context"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/provision"
	"github.com/nakroteck/nakpanel/internal/testutil/removaldb"
	"github.com/nakroteck/nakpanel/internal/types"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverdatabasesql"
	"github.com/riverqueue/river/rivermigrate"
)

func TestManagedAddresses(t *testing.T) {
	for _, invalid := range []string{"::ffff:192.0.2.1", "::", "127.0.0.1", "169.254.1.1", "fe80::1%eth0", "192.0.2.1/24", "ff02::1"} {
		if validIP(invalid, false) || validIP(invalid, true) {
			t.Fatal(invalid)
		}
	}
	if !validIP("192.0.2.1", false) || !validIP("2001:db8::1", true) {
		t.Fatal("valid IP rejected")
	}
	z := zoneSnapshot{DNSZoneView: types.DNSZoneView{SiteID: 4, Domain: "pool.test", Address: "192.0.2.1", Records: []types.DNSRecord{
		{ID: 1, OwnerSiteID: 4, Host: "@", Origin: "template", Type: "A", Value: "192.0.2.1", TemplateRecordKey: "apex-a"},
		{ID: 2, OwnerSiteID: 4, Host: "mail", Origin: "system", Type: "A", Value: "192.0.2.1"},
		{ID: 3, OwnerSiteID: 5, Host: "blog", Origin: "system", Type: "A", Value: "192.0.2.1"},
	}}, SubdomainSite: map[int64]siteExpansion{5: {Subdomain: "blog"}}}
	template := types.DNSTemplateRevision{Records: []types.DNSTemplateRecord{{StableKey: "apex-a", Scope: "all", HostTemplate: "@", Type: "A", ValueTemplate: "<ip.web>"}}}
	p, err := websiteAddressPlan(z, template, "192.0.2.2", "2001:db8::1")
	if err != nil || len(p.add) != 2 || len(p.update) != 2 || p.update[3].Value != "192.0.2.2" || p.update[2].ID != 0 {
		t.Fatalf("plan %+v %v", p, err)
	}
	z.Records[0].LocallyModified = true
	if _, err = websiteAddressPlan(z, template, "192.0.2.2", ""); err == nil {
		t.Error("accepted custom apex")
	}
}

func TestHostingAddressLifecyclePostgreSQL(t *testing.T) {
	ctx := context.Background()
	db := removaldb.New(t, "")
	driver := riverdatabasesql.New(db)
	migrator, err := rivermigrate.New(driver, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = migrator.Migrate(ctx, rivermigrate.DirectionUp, nil); err != nil {
		t.Fatal(err)
	}
	client, err := river.NewClient(driver, &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(db, client)
	repo := provision.NewSQLPhase6Repository(db, client)
	id := removaldb.Site(t, db, 1, "pool.test", nil)
	if _, err = db.Exec(`UPDATE subscription_entitlements SET allow_dns=true,hosting_policy='{"dns":{"mode":"authoritative","dedicated_ip":true}}' WHERE subscription_id=1`); err != nil {
		t.Fatal(err)
	}
	v, err := m.hostingAddresses(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var ip string
	for _, a := range v.Available {
		if validIP(a, false) {
			ip = a
			break
		}
	}
	if ip == "" {
		t.Skip("no IPv4 interface")
	}
	change := types.HostingAddressChange{Action: "register", IP: ip}
	if err = m.ChangeHostingAddress(ctx, change); err != nil {
		t.Fatal(err)
	}
	if err = m.ChangeHostingAddress(ctx, change); err == nil {
		t.Fatal("duplicate reservation")
	}
	change.Action = "default"
	if err = m.ChangeHostingAddress(ctx, change); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err = repo.AutoConfigureSiteDNS(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	v, err = m.hostingAddresses(ctx)
	if err != nil || len(v.Zones) != 1 || v.Pool[0].Uses != 1 || v.Zones[0].IPv4 != ip {
		t.Fatalf("%+v %v", v, err)
	}
	if _, err = db.Exec(`UPDATE dns_zones SET status='active';INSERT INTO hosting_addresses(address,subscription_id) VALUES('192.0.2.202',1),('2001:db8::2',1)`); err != nil {
		t.Fatal(err)
	}
	c := types.HostingAddressChange{SiteID: id, Revision: v.Zones[0].Revision, IP: "192.0.2.202", IPv6: "2001:db8::2"}
	assign := func() error {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		return m.assignZone(ctx, tx, c)
	}
	if err = assign(); err != nil {
		t.Fatal(err)
	}
	if err = assign(); err == nil {
		t.Fatal("stale revision accepted")
	}
	var count int
	if err = db.QueryRow(`SELECT count(*) FROM dns_records WHERE (host IN ('@','www') AND value IN ('192.0.2.202','2001:db8::2')) OR (host='ns1' AND value=$1)`, ip).Scan(&count); err != nil || count != 5 {
		t.Fatal(count, err)
	}
	change.Action = "clear"
	if err = m.ChangeHostingAddress(ctx, change); err != nil {
		t.Fatal(err)
	}
	change.Action = "remove"
	if err = m.ChangeHostingAddress(ctx, change); err == nil {
		t.Fatal("removal allowed while service IP is in use")
	}
}

func TestClearOfflineDefault(t *testing.T) {
	db := removaldb.New(t, "")
	const ip = "2001:db8:aaaa:bbbb::77"
	if _, err := db.Exec("INSERT INTO hosting_addresses(address,is_default) VALUES($1,true)", ip); err != nil {
		t.Fatal(err)
	}
	m := NewManager(db, nil)
	change := types.HostingAddressChange{IP: ip, Action: "clear"}
	if err := m.ChangeHostingAddress(t.Context(), change); err != nil {
		t.Fatal(err)
	}
	change.Action = "default"
	if err := m.ChangeHostingAddress(t.Context(), change); err == nil {
		t.Fatal("made an offline address the default")
	}
	change.Action = "remove"
	if err := m.ChangeHostingAddress(t.Context(), change); err != nil {
		t.Fatal(err)
	}
}

func TestRoutingRespectsExplicitIPv6Template(t *testing.T) {
	z := zoneSnapshot{DNSZoneView: types.DNSZoneView{Domain: "pool.test", SiteID: 1, Address: "192.0.2.1", Records: []types.DNSRecord{
		{ID: 1, OwnerSiteID: 1, Host: "@", Origin: "template", Type: "A", Value: "192.0.2.1", TemplateRecordKey: "web", TTL: 600},
	}}}
	tmpl := types.DNSTemplateRevision{Records: []types.DNSTemplateRecord{
		{StableKey: "web", Scope: "root", HostTemplate: "@", Type: "A", ValueTemplate: "<ip.web>", TTL: 600},
		{StableKey: "custom-key", Scope: "root", HostTemplate: "@", Type: "AAAA", ValueTemplate: "<ipv6.web>", TTL: 900},
	}}
	plan, err := websiteAddressPlan(z, tmpl, z.Address, "2001:db8::1")
	if err != nil || len(plan.add) != 1 || plan.add[0].TemplateRecordKey != "custom-key" || plan.add[0].TTL != 900 {
		t.Fatalf("lost template identity: %+v %v", plan.add, err)
	}
	z.SuppressedKeys = map[int64]map[string]bool{1: {"custom-key": true}}
	if _, err := websiteAddressPlan(z, tmpl, z.Address, "2001:db8::1"); err == nil {
		t.Fatal("recreated suppressed record")
	}
}
