package dashboard

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	controlquota "github.com/nakroteck/nakpanel/internal/control/quota"
	"github.com/nakroteck/nakpanel/internal/control/servertiming"
	"github.com/nakroteck/nakpanel/internal/control/store"
	"github.com/nakroteck/nakpanel/internal/types"
)

type fakeQuerier struct {
	sites     []store.ListSitesRow
	databases []store.Database
}

type fakeCapabilityReader struct{}

func (fakeCapabilityReader) RuntimeCapabilities(context.Context) (types.RuntimeCapabilities, error) {
	return types.RuntimeCapabilities{}, nil
}

func TestDashboardRecordsCapabilityTiming(t *testing.T) {
	for _, role := range []auth.Role{auth.RoleAdmin, auth.RoleReseller, auth.RoleClient} {
		t.Run(string(role), func(t *testing.T) {
			ctx := servertiming.WithRecorder(context.Background())
			_, err := NewStore(&fakeQuerier{}, WithCapabilityReader(fakeCapabilityReader{})).GetDashboard(ctx, auth.SessionUser{ID: 1, Role: role})
			if err != nil {
				t.Fatal(err)
			}
			if header := servertiming.Header(ctx); !strings.Contains(header, "caps;dur=") {
				t.Fatalf("Server-Timing = %q, missing caps", header)
			}
		})
	}
}

func (q *fakeQuerier) ListSites(ctx context.Context) ([]store.ListSitesRow, error) {
	return q.sites, nil
}

func (q *fakeQuerier) ListDatabases(ctx context.Context) ([]store.Database, error) {
	return q.databases, nil
}

type fakePhase6Reader struct {
	data   Phase6Data
	err    error
	called bool
}

func (r *fakePhase6Reader) GetPhase6(ctx context.Context) (Phase6Data, error) {
	r.called = true
	return r.data, r.err
}

type fakeQuotaReader struct {
	mu              sync.Mutex
	summaries       []controlquota.Summary
	summary         controlquota.Summary
	plans           []controlquota.Plan
	customers       []types.Customer
	subscriptions   []types.SubscriptionSummary
	settings        controlquota.Settings
	committed       int
	err             error
	listCalled      bool
	getCalled       bool
	plansCalled     bool
	settingsCalled  bool
	committedCalled bool
	userID          int64
}

func (r *fakeQuotaReader) ListAccountQuotas(ctx context.Context) ([]controlquota.Summary, error) {
	r.listCalled = true
	return r.summaries, r.err
}

func (r *fakeQuotaReader) GetAccountQuotaSummary(ctx context.Context, userID int64) (controlquota.Summary, error) {
	r.getCalled = true
	r.mu.Lock()
	r.userID = userID
	r.mu.Unlock()
	return r.summary, r.err
}

func (r *fakeQuotaReader) ListPlans(ctx context.Context) ([]controlquota.Plan, error) {
	r.plansCalled = true
	return r.plans, r.err
}

func (r *fakeQuotaReader) ListCustomers(ctx context.Context) ([]types.Customer, error) {
	return r.customers, r.err
}

func (r *fakeQuotaReader) ListSubscriptionSummaries(ctx context.Context) ([]types.SubscriptionSummary, error) {
	return r.subscriptions, r.err
}

func (r *fakeQuotaReader) ListSubscriptionSummariesForUser(ctx context.Context, userID int64) ([]types.SubscriptionSummary, error) {
	r.mu.Lock()
	r.userID = userID
	r.mu.Unlock()
	return r.subscriptions, r.err
}

func (r *fakeQuotaReader) GetSettings(ctx context.Context) (controlquota.Settings, error) {
	r.settingsCalled = true
	return r.settings, r.err
}

func (r *fakeQuotaReader) CommittedAllocationMB(ctx context.Context) (int, error) {
	r.committedCalled = true
	return r.committed, r.err
}

func TestStoreMapsSitesAndDatabases(t *testing.T) {
	expiresAt := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	querier := &fakeQuerier{
		sites: []store.ListSitesRow{{
			ID:           7,
			Username:     "npdemo",
			Domain:       "example.test",
			PhpVersion:   "8.3",
			Status:       "active",
			LastError:    "",
			TlsStatus:    "active",
			TlsIssuer:    "local-self-signed",
			TlsExpiresAt: sql.NullTime{Time: expiresAt, Valid: true},
			TlsLastError: "",
		}},
		databases: []store.Database{{
			ID:        11,
			Engine:    "mariadb",
			DbName:    "np_demo",
			DbUser:    "np_demo_user",
			Status:    "failed",
			LastError: "access denied",
		}},
	}
	data, err := NewStore(querier).GetDashboard(context.Background(), auth.SessionUser{ID: 1, Role: auth.RoleAdmin})
	if err != nil {
		t.Fatalf("GetDashboard returned error: %v", err)
	}

	if len(data.Sites) != 1 {
		t.Fatalf("sites length = %d, want 1", len(data.Sites))
	}
	site := data.Sites[0]
	if site.Domain != "example.test" || site.Username != "npdemo" || site.PHPVersion != "8.3" {
		t.Fatalf("site = %#v, want mapped site identity", site)
	}
	if site.Status != "active" || site.TLSStatus != "active" || site.TLSIssuer != "local-self-signed" {
		t.Fatalf("site status = %#v, want active site and TLS", site)
	}
	if !site.TLSExpiresAt.Valid || !site.TLSExpiresAt.Time.Equal(expiresAt) {
		t.Fatalf("site TLS expiry = %#v, want %v", site.TLSExpiresAt, expiresAt)
	}

	if len(data.Databases) != 1 {
		t.Fatalf("databases length = %d, want 1", len(data.Databases))
	}
	database := data.Databases[0]
	if database.Name != "np_demo" || database.User != "np_demo_user" || database.Engine != "mariadb" {
		t.Fatalf("database = %#v, want mapped database identity", database)
	}
	if database.Status != "failed" || database.LastError != "access denied" {
		t.Fatalf("database status = %#v, want failed database with error", database)
	}
}

func TestStoreIncludesQuotaSummariesForAdmins(t *testing.T) {
	reader := &fakeQuotaReader{
		summaries: []controlquota.Summary{{
			UserID:   2,
			Email:    "client@nakpanel.test",
			Role:     "client",
			HasQuota: true,
			Limits:   controlquota.Limits{UserID: 2, MaxSites: 2, MaxDatabases: 1, MaxBackups: 3, SiteDiskQuotaMB: 512, PHPFPMMaxChildren: 3, PHPMemoryMB: 128},
			Usage:    controlquota.Usage{UserID: 2, Sites: 1, Databases: 1, Backups: 2, BackupStorageBytes: 2048},
		}},
		plans:     []controlquota.Plan{{ID: 10, Name: "Starter", IsActive: true}},
		settings:  controlquota.Settings{OversellPolicy: controlquota.OversellPolicyWarn, ServerDiskCapacityMB: 100},
		committed: 50,
	}

	data, err := NewStore(&fakeQuerier{}, WithQuotaReader(reader)).GetDashboard(context.Background(), auth.SessionUser{ID: 1, Role: auth.RoleAdmin})
	if err != nil {
		t.Fatalf("GetDashboard returned error: %v", err)
	}
	if !reader.listCalled || reader.getCalled || !reader.plansCalled || !reader.settingsCalled || !reader.committedCalled {
		t.Fatalf("quota reader calls list=%v get=%v plans=%v settings=%v committed=%v, want admin planning data", reader.listCalled, reader.getCalled, reader.plansCalled, reader.settingsCalled, reader.committedCalled)
	}
	if len(data.Quotas) != 1 || data.Quotas[0].Email != "client@nakpanel.test" || data.Quotas[0].Usage.Sites != 1 {
		t.Fatalf("quota summaries = %#v", data.Quotas)
	}
	if len(data.Plans) != 1 || data.Plans[0].Name != "Starter" || data.Settings.OversellPolicy != controlquota.OversellPolicyWarn || data.CommittedDiskMB != 50 {
		t.Fatalf("plan dashboard data = plans:%#v settings:%#v committed:%d", data.Plans, data.Settings, data.CommittedDiskMB)
	}
}

func TestStoreIncludesOwnQuotaForNonAdmins(t *testing.T) {
	reader := &fakeQuotaReader{
		summary: controlquota.Summary{
			UserID: 2,
			Email:  "client@nakpanel.test",
			Role:   "client",
			Usage:  controlquota.Usage{UserID: 2, Sites: 1},
		},
	}

	data, err := NewStore(&fakeQuerier{}, WithQuotaReader(reader)).GetDashboard(context.Background(), auth.SessionUser{ID: 2, Role: auth.RoleClient})
	if err != nil {
		t.Fatalf("GetDashboard returned error: %v", err)
	}
	if !reader.getCalled || reader.userID != 2 || reader.listCalled || reader.plansCalled {
		t.Fatalf("quota reader calls list=%v get=%v plans=%v user=%d, want own quota only", reader.listCalled, reader.getCalled, reader.plansCalled, reader.userID)
	}
	if len(data.Quotas) != 1 || data.Quotas[0].UserID != 2 || data.Quotas[0].Usage.Sites != 1 {
		t.Fatalf("own quota = %#v", data.Quotas)
	}
}

func TestStoreIncludesPhase6OperationsForAdmins(t *testing.T) {
	createdAt := time.Date(2026, 7, 7, 13, 0, 0, 0, time.UTC)
	reader := &fakePhase6Reader{
		data: Phase6Data{
			Backups: []Backup{{
				ID:          51,
				TargetName:  "example.test",
				Status:      "active",
				ArchivePath: "/var/lib/nakpanel/backups/example.tar.gz",
				SizeBytes:   512,
				CreatedAt:   createdAt,
			}},
			Restores: []RestoreRun{{
				ID:         52,
				BackupID:   51,
				TargetName: "example.test",
				Status:     "blocked",
				LastError:  "operator approval required",
				CreatedAt:  createdAt,
			}},
			WebmailHosts: []WebmailHost{{
				ID:         53,
				Hostname:   "webmail.example.test",
				Status:     "active",
				ConfigPath: "/etc/nginx/sites-available/webmail.example.test.conf",
				CreatedAt:  createdAt,
			}},
			DNSZones: []DNSZone{{
				ID:        54,
				Domain:    "example.test",
				Address:   "192.0.2.10",
				Serial:    2026070701,
				Status:    "active",
				ZonePath:  "/etc/bind/nakpanel/zones/db.example.test",
				CreatedAt: createdAt,
			}},
			Reconciliations: []ReconciliationRun{{
				ID:         55,
				Status:     "active",
				SitesTotal: 1,
				SitesOK:    1,
				CreatedAt:  createdAt,
			}},
		},
	}

	data, err := NewStore(&fakeQuerier{}, WithPhase6Reader(reader)).GetDashboard(context.Background(), auth.SessionUser{ID: 1, Role: auth.RoleAdmin})
	if err != nil {
		t.Fatalf("GetDashboard returned error: %v", err)
	}
	if !reader.called {
		t.Fatal("phase6 reader was not called for admin dashboard")
	}
	if len(data.Phase6.Backups) != 1 || len(data.Phase6.Restores) != 1 || len(data.Phase6.WebmailHosts) != 1 || len(data.Phase6.DNSZones) != 1 || len(data.Phase6.Reconciliations) != 1 {
		t.Fatalf("phase6 data not mapped: %#v", data.Phase6)
	}
	if data.Phase6.Restores[0].LastError != "operator approval required" {
		t.Fatalf("restore record = %#v, want mapped last error", data.Phase6.Restores[0])
	}
}

func TestStoreSkipsPhase6ForNonAdmins(t *testing.T) {
	reader := &fakePhase6Reader{data: Phase6Data{Backups: []Backup{{ID: 51}}}}

	data, err := NewStore(&fakeQuerier{}, WithPhase6Reader(reader)).GetDashboard(context.Background(), auth.SessionUser{ID: 2, Role: auth.RoleClient})
	if err != nil {
		t.Fatalf("GetDashboard returned error: %v", err)
	}
	if reader.called {
		t.Fatal("non-admin dashboard loaded phase6 data")
	}
	if len(data.Phase6.Backups) != 0 {
		t.Fatalf("phase6 backups length = %d, want 0", len(data.Phase6.Backups))
	}
}

func TestStoreKeepsInventoryWhenPhase6Fails(t *testing.T) {
	reader := &fakePhase6Reader{err: errors.New("phase6 unavailable")}
	querier := &fakeQuerier{sites: []store.ListSitesRow{{Domain: "example.test", Status: "active"}}}

	data, err := NewStore(querier, WithPhase6Reader(reader)).GetDashboard(context.Background(), auth.SessionUser{ID: 1, Role: auth.RoleAdmin})
	if err != nil {
		t.Fatalf("GetDashboard returned error: %v", err)
	}
	if !reader.called {
		t.Fatal("phase6 reader was not called")
	}
	if len(data.Sites) != 1 {
		t.Fatalf("sites length = %d, want inventory preserved", len(data.Sites))
	}
	if data.Phase6Error != "phase6 operations unavailable" {
		t.Fatalf("Phase6Error = %q, want phase6 operations unavailable", data.Phase6Error)
	}
}

type trackingDashboardReaders struct {
	mu                     sync.Mutex
	sitesCalled            bool
	databasesCalled        bool
	phase6Called           bool
	quotasCalled           bool
	accountQuotaCalled     bool
	plansCalled            bool
	settingsCalled         bool
	committedCalled        bool
	customersCalled        bool
	subscriptionsCalled    bool
	resellersCalled        bool
	resellerPlansCalled    bool
	addonPlansCalled       bool
	planRevisionsCalled    bool
	usageCalled            bool
	alertsCalled           bool
	auditCalled            bool
	capabilitiesCalled     bool
	servicesCalled         bool
	scopedServicesCalled   bool
	scopedSubscriptionID   int64
	scopedSitesCalled      bool
	scopedDatabasesCalled  bool
	scopedPhase6Called     bool
	resellerCustomersCalls bool
}

func (r *trackingDashboardReaders) mark(flag *bool) {
	r.mu.Lock()
	*flag = true
	r.mu.Unlock()
}

func (r *trackingDashboardReaders) ListSites(context.Context) ([]store.ListSitesRow, error) {
	r.mark(&r.sitesCalled)
	return []store.ListSitesRow{{ID: 7, Domain: "example.test", SubscriptionID: 22, Status: "active"}}, nil
}
func (r *trackingDashboardReaders) ListDatabases(context.Context) ([]store.Database, error) {
	r.mark(&r.databasesCalled)
	return []store.Database{{ID: 11, DbName: "np_demo", SubscriptionID: 22}}, nil
}
func (r *trackingDashboardReaders) GetPhase6(context.Context) (Phase6Data, error) {
	r.mark(&r.phase6Called)
	return Phase6Data{Backups: []Backup{{ID: 51}}}, nil
}
func (r *trackingDashboardReaders) ListAccountQuotas(context.Context) ([]controlquota.Summary, error) {
	r.mark(&r.quotasCalled)
	return []controlquota.Summary{{UserID: 2}}, nil
}
func (r *trackingDashboardReaders) GetAccountQuotaSummary(context.Context, int64) (controlquota.Summary, error) {
	r.mark(&r.accountQuotaCalled)
	return controlquota.Summary{UserID: 2}, nil
}
func (r *trackingDashboardReaders) ListPlans(context.Context) ([]controlquota.Plan, error) {
	r.mark(&r.plansCalled)
	return []controlquota.Plan{{ID: 10, Name: "Starter"}}, nil
}
func (r *trackingDashboardReaders) GetSettings(context.Context) (controlquota.Settings, error) {
	r.mark(&r.settingsCalled)
	return controlquota.Settings{ServerDiskCapacityMB: 100, Currency: "GHS"}, nil
}
func (r *trackingDashboardReaders) CommittedAllocationMB(context.Context) (int, error) {
	r.mark(&r.committedCalled)
	return 50, nil
}
func (r *trackingDashboardReaders) ListCustomers(context.Context) ([]types.Customer, error) {
	r.mark(&r.customersCalled)
	return []types.Customer{{ID: 88, DisplayName: "Owner"}}, nil
}
func (r *trackingDashboardReaders) ListSubscriptionSummaries(context.Context) ([]types.SubscriptionSummary, error) {
	r.mark(&r.subscriptionsCalled)
	return []types.SubscriptionSummary{{ID: 22, SubscriptionName: "Starter"}}, nil
}
func (r *trackingDashboardReaders) ListSubscriptionSummariesForUser(context.Context, int64) ([]types.SubscriptionSummary, error) {
	r.mark(&r.subscriptionsCalled)
	return []types.SubscriptionSummary{{ID: 22, SubscriptionName: "Starter"}}, nil
}
func (r *trackingDashboardReaders) ListCustomersForUser(context.Context, int64) ([]types.Customer, error) {
	r.mark(&r.resellerCustomersCalls)
	return []types.Customer{{ID: 88}}, nil
}
func (r *trackingDashboardReaders) ListPlansForUser(context.Context, int64) ([]controlquota.Plan, error) {
	r.mark(&r.plansCalled)
	return []controlquota.Plan{{ID: 10}}, nil
}
func (r *trackingDashboardReaders) ListResellers(context.Context) ([]types.Reseller, error) {
	r.mark(&r.resellersCalled)
	return []types.Reseller{{ID: 3}}, nil
}
func (r *trackingDashboardReaders) ListResellersForUser(context.Context, int64) ([]types.Reseller, error) {
	r.mark(&r.resellersCalled)
	return []types.Reseller{{ID: 3}}, nil
}
func (r *trackingDashboardReaders) ListResellerPlans(context.Context) ([]types.ResellerPlan, error) {
	r.mark(&r.resellerPlansCalled)
	return []types.ResellerPlan{{ID: 4}}, nil
}
func (r *trackingDashboardReaders) ListResellerPlansForUser(context.Context, int64) ([]types.ResellerPlan, error) {
	r.mark(&r.resellerPlansCalled)
	return []types.ResellerPlan{{ID: 4}}, nil
}
func (r *trackingDashboardReaders) ListAddonPlans(context.Context) ([]types.AddonPlan, error) {
	r.mark(&r.addonPlansCalled)
	return []types.AddonPlan{{ID: 5}}, nil
}
func (r *trackingDashboardReaders) ListAddonPlansForUser(context.Context, int64) ([]types.AddonPlan, error) {
	r.mark(&r.addonPlansCalled)
	return []types.AddonPlan{{ID: 5}}, nil
}
func (r *trackingDashboardReaders) ListPlanRevisions(context.Context, int) ([]types.PlanRevision, error) {
	r.mark(&r.planRevisionsCalled)
	return []types.PlanRevision{{ID: 6}}, nil
}
func (r *trackingDashboardReaders) ListPlanRevisionsForUser(context.Context, int64, int) ([]types.PlanRevision, error) {
	r.mark(&r.planRevisionsCalled)
	return []types.PlanRevision{{ID: 6}}, nil
}
func (r *trackingDashboardReaders) ListSubscriptionUsage(context.Context, auth.SessionUser) ([]types.SubscriptionUsage, error) {
	r.mark(&r.usageCalled)
	return []types.SubscriptionUsage{{SubscriptionID: 22}}, nil
}
func (r *trackingDashboardReaders) ListUsageAlerts(context.Context, auth.SessionUser, int) ([]types.UsageAlert, error) {
	r.mark(&r.alertsCalled)
	return []types.UsageAlert{{ID: 1}}, nil
}
func (r *trackingDashboardReaders) ListAudit(context.Context, auth.SessionUser, int64, int) ([]types.AuditEvent, error) {
	r.mark(&r.auditCalled)
	return []types.AuditEvent{{ID: 9}}, nil
}
func (r *trackingDashboardReaders) RuntimeCapabilities(context.Context) (types.RuntimeCapabilities, error) {
	r.mark(&r.capabilitiesCalled)
	return types.RuntimeCapabilities{PHPVersions: []string{"8.3"}}, nil
}
func (r *trackingDashboardReaders) ListSitesForUser(context.Context, int64) ([]Site, error) {
	r.mark(&r.scopedSitesCalled)
	return []Site{{ID: 7, Domain: "example.test", SubscriptionID: 22}}, nil
}
func (r *trackingDashboardReaders) ListDatabasesForUser(context.Context, int64) ([]Database, error) {
	r.mark(&r.scopedDatabasesCalled)
	return []Database{{ID: 11, Name: "np_demo"}}, nil
}
func (r *trackingDashboardReaders) GetPhase6ForUser(context.Context, int64) (Phase6Data, error) {
	r.mark(&r.scopedPhase6Called)
	return Phase6Data{Backups: []Backup{{ID: 51}}}, nil
}
func (r *trackingDashboardReaders) ListSubscriptionServices(context.Context, auth.SessionUser) (SubscriptionServicesData, error) {
	r.mark(&r.servicesCalled)
	return SubscriptionServicesData{Tasks: []ScheduledTask{{ID: 10}}}, nil
}
func (r *trackingDashboardReaders) ListSubscriptionServicesFor(_ context.Context, _ auth.SessionUser, id int64) (SubscriptionServicesData, error) {
	r.mu.Lock()
	r.scopedServicesCalled = true
	r.scopedSubscriptionID = id
	r.mu.Unlock()
	return SubscriptionServicesData{Tasks: []ScheduledTask{{ID: 10, SubscriptionID: id}}}, nil
}

func TestGetDashboardSectionsSkipsUnrequestedReaders(t *testing.T) {
	t.Run("admin sites and subscriptions only", func(t *testing.T) {
		r := &trackingDashboardReaders{}
		s := NewStore(r, WithPhase6Reader(r), WithQuotaReader(r), WithScopedReader(r), WithAuditReader(r), WithCapabilityReader(r))
		data, err := s.GetDashboardSections(context.Background(), auth.SessionUser{ID: 1, Role: auth.RoleAdmin}, LoadSites|LoadSubscriptions)
		if err != nil {
			t.Fatal(err)
		}
		if len(data.Sites) != 1 || data.Sites[0].Domain != "example.test" || len(data.Subscriptions) != 1 || data.Subscriptions[0].ID != 22 {
			t.Fatalf("unexpected data: %#v", data)
		}
		if !r.sitesCalled || !r.subscriptionsCalled {
			t.Fatalf("requested readers were not called: sites=%v subs=%v", r.sitesCalled, r.subscriptionsCalled)
		}
		if r.databasesCalled || r.phase6Called || r.quotasCalled || r.plansCalled || r.settingsCalled || r.committedCalled ||
			r.customersCalled || r.resellersCalled || r.resellerPlansCalled || r.addonPlansCalled || r.planRevisionsCalled ||
			r.usageCalled || r.alertsCalled || r.auditCalled || r.capabilitiesCalled || r.servicesCalled {
			t.Fatalf("unrequested reader was called: %+v", r)
		}
	})

	t.Run("admin zero sections loads nothing", func(t *testing.T) {
		r := &trackingDashboardReaders{}
		s := NewStore(nil, WithPhase6Reader(r), WithQuotaReader(r), WithScopedReader(r), WithAuditReader(r), WithCapabilityReader(r))
		data, err := s.GetDashboardSections(context.Background(), auth.SessionUser{ID: 1, Role: auth.RoleAdmin}, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(data.Sites) != 0 || len(data.Subscriptions) != 0 {
			t.Fatalf("expected empty data, got %#v", data)
		}
		if r.phase6Called || r.quotasCalled || r.auditCalled || r.capabilitiesCalled || r.servicesCalled {
			t.Fatalf("unexpected reader call for 0 sections: %+v", r)
		}
	})

	t.Run("client selective sections", func(t *testing.T) {
		r := &trackingDashboardReaders{}
		s := NewStore(r, WithPhase6Reader(r), WithQuotaReader(r), WithScopedReader(r), WithAuditReader(r), WithCapabilityReader(r))
		data, err := s.GetDashboardSections(context.Background(), auth.SessionUser{ID: 2, Role: auth.RoleClient}, LoadSites|LoadUsage)
		if err != nil {
			t.Fatal(err)
		}
		if len(data.Sites) != 1 || len(data.SubscriptionUsage) != 1 || len(data.UsageAlerts) != 1 {
			t.Fatalf("unexpected client data: %#v", data)
		}
		if !r.scopedSitesCalled || !r.usageCalled || !r.alertsCalled {
			t.Fatalf("requested client readers skipped: sites=%v usage=%v alerts=%v", r.scopedSitesCalled, r.usageCalled, r.alertsCalled)
		}
		if r.scopedDatabasesCalled || r.scopedPhase6Called || r.accountQuotaCalled || r.subscriptionsCalled || r.capabilitiesCalled || r.servicesCalled {
			t.Fatalf("unrequested client reader called: %+v", r)
		}
	})

	t.Run("reseller selective sections", func(t *testing.T) {
		r := &trackingDashboardReaders{}
		s := NewStore(r, WithQuotaReader(r), WithScopedReader(r))
		data, err := s.GetDashboardSections(context.Background(), auth.SessionUser{ID: 3, Role: auth.RoleReseller}, LoadCustomers|LoadResellerPlans|LoadPlanRevisions)
		if err != nil {
			t.Fatal(err)
		}
		if len(data.Customers) != 1 || len(data.ResellerPlans) != 1 || len(data.PlanRevisions) != 1 {
			t.Fatalf("unexpected reseller data: %#v", data)
		}
		if !r.resellerCustomersCalls || !r.resellerPlansCalled || !r.planRevisionsCalled {
			t.Fatalf("requested reseller readers skipped: customers=%v resellerPlans=%v revisions=%v", r.resellerCustomersCalls, r.resellerPlansCalled, r.planRevisionsCalled)
		}
		if r.scopedSitesCalled || r.plansCalled || r.resellersCalled || r.addonPlansCalled || r.subscriptionsCalled {
			t.Fatalf("unrequested reseller reader called: %+v", r)
		}
	})

	t.Run("client does not load plan revisions", func(t *testing.T) {
		r := &trackingDashboardReaders{}
		s := NewStore(r, WithQuotaReader(r), WithScopedReader(r))
		data, err := s.GetDashboardSections(context.Background(), auth.SessionUser{ID: 2, Role: auth.RoleClient}, LoadPlanRevisions)
		if err != nil {
			t.Fatal(err)
		}
		if r.planRevisionsCalled || len(data.PlanRevisions) != 0 {
			t.Fatalf("client loaded plan revisions: called=%v data=%#v", r.planRevisionsCalled, data.PlanRevisions)
		}
	})

	t.Run("service scope with siteID forces LoadSites", func(t *testing.T) {
		for _, role := range []auth.Role{auth.RoleAdmin, auth.RoleClient} {
			r := &trackingDashboardReaders{}
			s := NewStore(r, WithScopedReader(r))
			ctx := WithServiceScope(context.Background(), 0, 7)
			data, err := s.GetDashboardSections(ctx, auth.SessionUser{ID: 1, Role: role}, LoadServices)
			if err != nil {
				t.Fatal(err)
			}
			if !r.scopedServicesCalled || r.scopedSubscriptionID != 22 {
				t.Fatalf("%s: scoped services called=%v subID=%d, want 22", role, r.scopedServicesCalled, r.scopedSubscriptionID)
			}
			if len(data.Sites) != 1 || len(data.SubscriptionServices.Tasks) != 1 {
				t.Fatalf("%s: data=%#v", role, data)
			}
		}
	})
}

// A reseller's plans are priced in the server's currency, and nothing else about
// the server is theirs to see.
func TestResellerGetsTheCurrencyAndNoOtherSetting(t *testing.T) {
	readers := &trackingDashboardReaders{}
	data, err := NewStore(readers, WithQuotaReader(readers)).GetDashboardSections(context.Background(), auth.SessionUser{ID: 5, Role: auth.RoleReseller}, LoadPlansAndSettings)
	if err != nil {
		t.Fatal(err)
	}
	if want := (controlquota.Settings{Currency: "GHS"}); data.Settings != want {
		t.Fatalf("reseller settings = %+v, want %+v", data.Settings, want)
	}
}
