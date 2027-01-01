package provision

import (
	"context"
	"errors"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/quota"
	"github.com/nakroteck/nakpanel/internal/control/serveradmin"
	"github.com/nakroteck/nakpanel/internal/control/store"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestWebDeliveryOwnershipAndQuota(t *testing.T) {
	db, service, actor, addon := removalServiceFixture(t)
	if _, err := db.Exec(`UPDATE subscription_entitlements SET max_domain_aliases=1,max_sites=20 WHERE subscription_id=1;
 UPDATE sites SET tls_status='active' WHERE domain='addon.test'`); err != nil {
		t.Fatal(err)
	}
	repo := &SQLSiteRepository{db: db, queries: store.New(db), river: service.river}
	root, err := repo.CreateSite(context.Background(), actor.ID, types.CreateSiteReq{SubscriptionID: 1, Domain: "static.test", PHPVersion: "8.4", IncludeWWW: true, Limits: types.SiteResourceLimits{Delivery: types.WebDelivery{Mode: "static"}}})
	if err != nil {
		t.Fatal(err)
	}
	req, err := (&SQLPhase6Repository{db: db}).CreateSiteRequest(context.Background(), root)
	if err != nil || req.Limits.PreferredDomain != "root" || req.Limits.Delivery.Mode != "static" {
		t.Fatalf("missing static policy %v %+v", err, req.Limits)
	}
	settings := quota.NewSQLStore(db, service.river)
	if err = settings.UpdateSiteSettings(context.Background(), types.UpdateSiteSettingsReq{SiteID: root, DesiredStatus: "suspended"}); err != nil {
		t.Fatal(err)
	}
	if err = settings.UpdateSiteSettings(context.Background(), types.UpdateSiteSettingsReq{SiteID: root, DesiredStatus: "active"}); err != nil {
		t.Fatal(err)
	}
	if err = settings.UpdateSitePHPSettings(context.Background(), types.UpdateSitePHPSettingsReq{SiteID: root, DesiredPHPVersion: "8.3"}); err == nil {
		t.Fatal("PHP applied to static site")
	}
	create := func(name, mode, target string) (int64, error) {
		return repo.CreateSite(context.Background(), actor.ID, types.CreateSiteReq{SubscriptionID: 1, Domain: name, PHPVersion: "8.4", Limits: types.SiteResourceLimits{Delivery: types.WebDelivery{Mode: mode, Target: target}}})
	}
	if _, err := create("wrong.test", "alias", "elsewhere.test"); !errors.Is(err, ErrAliasTarget) {
		t.Fatalf("unowned target: %v", err)
	}
	type result struct {
		id  int64
		err error
	}
	done := make(chan result, 2)
	for _, domain := range []string{"first.test", "second.test"} {
		go func() { id, err := create(domain, "alias", "addon.test"); done <- result{id, err} }()
	}
	var winner int64
	for range 2 {
		r := <-done
		if r.err == nil {
			if winner != 0 {
				t.Fatal("over quota")
			}
			winner = r.id
		} else if !errors.Is(r.err, quota.ErrExceeded) {
			t.Fatal(r.err)
		}
	}
	if winner == 0 {
		t.Fatal("no alias created")
	}
	ctx := context.Background()
	intent, err := (&SQLPhase6Repository{db: db}).CreateSiteRequest(ctx, winner)
	if err != nil || intent.Limits.Delivery.Target != "addon.test" || intent.Limits.Delivery.Mode != "alias" {
		t.Fatalf("lost intent %v %+v", err, intent)
	}
	preview, err := service.PreviewSiteRemoval(ctx, actor, addon.SiteID)
	if err != nil || preview.Allowed {
		t.Fatalf("alias target removal: %v, allowed %v", err, preview.Allowed)
	}
	if _, err = create(intent.Domain, "static", ""); !errors.Is(err, ErrDomainReserved) {
		t.Fatalf("replaced alias: %v", err)
	}
}

func TestFinalDomainAndDatabaseSlot(t *testing.T) {
	db, service, actor, _ := removalServiceFixture(t)
	if _, err := db.Exec("UPDATE subscription_entitlements SET max_sites=3,max_databases=1,overuse_policy='block' WHERE subscription_id=1"); err != nil {
		t.Fatal(err)
	}
	keys, err := serveradmin.NewKeyring(1, map[int][]byte{1: make([]byte, 32)})
	if err != nil {
		t.Fatal(err)
	}
	databases := NewSQLDatabaseRepository(db, store.New(db), service.river, serveradmin.NewStore(db, keys))
	sites := &SQLSiteRepository{db: db, queries: store.New(db), river: service.river}
	ctx := context.Background()
	for _, kind := range []string{"domain", "database"} {
		t.Run(kind, func(t *testing.T) {
			start := make(chan struct{})
			results := make(chan error, 2)
			for _, name := range []string{"finalone", "finaltwo"} {
				go func() {
					<-start
					var e error
					if kind == "domain" {
						_, e = sites.CreateSite(ctx, actor.ID, types.CreateSiteReq{Domain: name + ".test", SubscriptionID: 1, PHPVersion: "8.4"})
					} else {
						_, e = databases.CreateDatabase(ctx, actor.ID, types.CreateDatabaseReq{DBName: name, DBUser: name, Password: "local-fixture-secret", SubscriptionID: 1, Engine: "mariadb"})
					}
					results <- e
				}()
			}
			close(start)
			wins := 0
			for range 2 {
				if err := <-results; err == nil {
					wins++
				} else if !errors.Is(err, quota.ErrExceeded) {
					t.Error(err)
				}
			}
			if wins != 1 {
				t.Fatalf("admitted %d requests for one remaining %s slot", wins, kind)
			}
		})
	}
}

func TestMailOnlyProvisioningPreservesOperatorChanges(t *testing.T) {
	db, service, _, fixture := removalServiceFixture(t)
	id := fixture.SiteID
	_, err := db.Exec(`UPDATE subscription_entitlements SET hosting_policy=jsonb_set(jsonb_set(hosting_policy,'{permissions,mail}','true'),'{mail}','{"enabled":true,"dkim":true,"dmarc_policy":"quarantine"}') WHERE subscription_id=1`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`UPDATE sites SET web_mode='mail' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLPhase6Repository(db, service.river)
	ctx := context.Background()
	if err = repo.ProvisionMailOnly(ctx, id, 1); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("UPDATE mail_domains SET enabled=false WHERE site_id=$1", id); err != nil {
		t.Fatal(err)
	}
	if err = repo.ProvisionMailOnly(ctx, id, 1); err != nil {
		t.Fatal(err)
	}
	var ok bool
	if err = db.QueryRow(`SELECT NOT enabled AND dkim_enabled AND dmarc_policy='quarantine' FROM mail_domains WHERE site_id=$1`, id).Scan(&ok); err != nil || !ok {
		t.Fatal(ok, err)
	}
}
