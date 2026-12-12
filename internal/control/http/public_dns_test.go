package panelhttp

import (
	"context"
	"database/sql"
	"net"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/control/web"
	"github.com/nakroteck/nakpanel/internal/types"
)

type fixtureDNS struct{}

func (fixtureDNS) LookupHost(context.Context, string) ([]string, error) {
	return []string{"192.0.2.2", "192.0.2.1"}, nil
}
func (fixtureDNS) LookupNS(context.Context, string) ([]*net.NS, error) {
	return []*net.NS{{Host: "ns1.example.test."}}, nil
}
func (fixtureDNS) LookupMX(context.Context, string) ([]*net.MX, error) {
	return []*net.MX{{Host: "mail.example.test."}}, nil
}
func TestPublicDNSExactMatch(t *testing.T) {
	for _, tc := range []struct {
		want  []string
		state string
	}{{nil, "Addresses observed"}, {[]string{"192.0.2.1"}, "Different from zone address"}, {[]string{"192.0.2.1", "192.0.2.2"}, "Addresses match"}} {
		got := readPublicDNS(context.Background(), fixtureDNS{}, "fixture", "example.test", "example.test", tc.want)
		if got.State != tc.state || got.Nameservers != "ns1.example.test" || got.MX != "0 mail.example.test." {
			t.Fatal(got)
		}
	}
}

type txtFixture map[string][]string

func (f txtFixture) LookupTXT(_ context.Context, name string) ([]string, error) { return f[name], nil }
func TestPublicMailPolicies(t *testing.T) {
	records := txtFixture{"example.test.": {"unrelated", "v=spf10", "v=spf1 mx ~all"}, "nak1._domainkey.example.test.": {"v=DKIM1; p=new"}, "_dmarc.example.test.": {"v=DMARC1; p=none", "v=DMARC1; p=reject"}}
	got := readMailPolicy(context.Background(), records, "example.test", map[string]string{"example.test": "v=spf1 mx ~all", "nak1._domainkey.example.test": "v=DKIM1; p=old"})
	if got != "SPF matches zone · DKIM (nak1) differs from zone · DMARC multiple records" {
		t.Fatal(got)
	}
	if got := readMailPolicy(context.Background(), txtFixture{}, "example.test", nil); got != "SPF not found · DKIM (nak1) not found · DMARC not found" {
		t.Fatal(got)
	}
}

func TestCachedDNSReadinessOnMailAndDNS(t *testing.T) {
	data := dashboard.Data{
		Sites:         []dashboard.Site{{ID: 11, SubscriptionID: 3, Domain: "blog.example.test", DNSZoneMode: "parent", ParentSiteID: 9}},
		Subscriptions: []types.SubscriptionSummary{{ID: 3, AllowDNS: true}},
		Phase6:        dashboard.Phase6Data{DNSZones: []dashboard.DNSZone{{ID: 2, SiteID: 9, Domain: "example.test", Mode: "primary", Status: "active", Serial: 101}}},
	}
	server := Server{DNSReplication: func(zone string, serial int64) (string, bool) {
		if zone != "example.test" || serial != 101 {
			t.Fatalf("unexpected zone or serial %s %d", zone, serial)
		}
		return "Secondary unavailable", false
	}}
	for _, tab := range []string{"mail", "dns"} {
		for _, allowed := range []bool{true, false} {
			data.Subscriptions[0].AllowDNS = allowed
			v := web.WorkspaceView{Route: "site-detail", DetailID: 11, Tab: tab}
			r := httptest.NewRequest("GET", "/sites/11?tab="+tab, nil)
			server.loadDNSCheck(r, 1, data, &v)
			if (v.DNSReplication != "") != allowed || v.DNSInSync || len(v.DNSAnswers) != 0 {
				t.Fatalf("readiness on %s with permission %v: %s", tab, allowed, v.DNSReplication)
			}
		}
	}
}

func TestPublicDNSNamesFollowHostingPolicy(t *testing.T) {
	item := dashboard.Site{ID: 4, SubscriptionID: 5, Domain: "example.test"}
	policy := dashboard.SitePolicy{SiteID: 4, SubscriptionID: 5}
	for _, tc := range []struct {
		mode, preferred string
		www             bool
	}{
		{"", "none", false}, {"", "root", true}, {"static", "www", true}, {"mail", "www", false}, {"dns", "root", false}, {"forward", "", false},
	} {
		item.Delivery.Mode = tc.mode
		policy.EffectivePolicy.Web.PreferredDomain = tc.preferred
		got := publicDNSNames(item, []dashboard.SitePolicy{policy})
		want := []string{"example.test"}
		if tc.www {
			want = append(want, "www.example.test")
		}
		if !slices.Equal(got, want) {
			t.Errorf("%+v: %v", tc, got)
		}
	}
	item.Delivery.Mode = ""
	policy.EffectivePolicy.Web.PreferredDomain = "root"
	policy.SubscriptionID = 99
	if len(publicDNSNames(item, []dashboard.SitePolicy{policy})) != 1 {
		t.Fatal("used policy from another subscription")
	}
	r := httptest.NewRequest("GET", "/sites/4?tab=dns&verify=public", nil)
	if workspaceSections(r, "site-detail", "dns", 0, false)&dashboard.LoadServices == 0 {
		t.Fatal("public check omitted effective policy")
	}
	r.Header.Set("Sec-Purpose", "prefetch")
	if workspaceSections(r, "site-detail", "dns", 0, false)&dashboard.LoadServices != 0 {
		t.Fatal("prefetch loaded policy")
	}
}

type scopedPreviewFixture struct {
	DNSTemplateManager
	calls int
}

func (f *scopedPreviewFixture) SitePreview(_ context.Context, actor, site, run int64) (types.DNSSyncRun, error) {
	f.calls++
	if actor <= 0 || site != 7 || run != 12 {
		return types.DNSSyncRun{}, sql.ErrNoRows
	}
	return types.DNSSyncRun{ID: run, Scope: "zone", Status: "preview", TotalZones: 1, PreviewToken: "scoped-fixture", Items: []types.DNSSyncItem{{ZoneID: 4, OwnerSiteID: site, Domain: "owned.test"}}}, nil
}

func TestDNSPreviewOnlyAfterSiteAuthorization(t *testing.T) {
	dns := &scopedPreviewFixture{}
	reader := &fakeDashboardReader{data: dashboard.Data{
		Sites:         []dashboard.Site{{ID: 7, Domain: "owned.test", SubscriptionID: 20, CustomerID: 88, Status: "active"}},
		Subscriptions: []types.SubscriptionSummary{{ID: 20, CustomerID: 88, AllowDNS: true, Status: "active"}},
		Phase6:        dashboard.Phase6Data{DNSZones: []dashboard.DNSZone{{SiteID: 7, ID: 4, Domain: "owned.test", Status: "active", Mode: "primary"}}},
	}}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{DashboardReader: reader, DNSTemplates: dns})
	cookie := login(t, handler, "client@nakpanel.test", "NakpanelClient!2026")
	for _, tc := range []struct {
		url                              string
		enabled, called, visible, notice bool
	}{
		{"/sites/7?tab=dns&dns_run=12", true, true, true, false},
		{"/sites/7?tab=dns&dns_run=13", true, true, false, true},
		{"/sites/8?tab=dns&dns_run=12", true, false, false, false},
		{"/sites/7?tab=dns&dns_run=12", false, false, false, false},
	} {
		reader.data.Subscriptions[0].AllowDNS = tc.enabled
		dns.calls = 0
		req := httptest.NewRequest("GET", "https://panel.test"+tc.url, nil)
		addAuthenticatedCookie(req, cookie)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		body := w.Body.String()
		if (dns.calls > 0) != tc.called || strings.Contains(body, "scoped-fixture") != tc.visible || strings.Contains(body, "This preview is unavailable") != tc.notice {
			t.Errorf("%+v: status %d calls %d", tc, w.Code, dns.calls)
		}
	}
}
