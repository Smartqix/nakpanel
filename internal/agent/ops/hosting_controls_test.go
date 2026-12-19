package ops

import (
	"github.com/nakroteck/nakpanel/internal/types"
	"strings"
	"testing"
)

func TestPrimarySigningIsolation(t *testing.T) {
	req := types.ConfigureDNSZoneReq{Domain: "signed.test", Address: "192.0.2.1", ZoneID: 14, SiteID: 17, DesiredRevision: 1, Mode: "primary", DNSSEC: true}
	normalized, err := normalizeDNSZoneRequest(req, "/etc/bind/zones")
	if err != nil {
		t.Fatal(err)
	}
	if dnsMasterPath(normalized) != "/var/lib/bind/nakpanel/zone-14/master" {
		t.Fatal("wrong key directory")
	}
	inc := RenderDNSZoneIncludeRequest(normalized, dnsMasterPath(normalized))
	for _, part := range []string{"inline-signing yes;", "dnssec-policy default;", `key-directory "/var/lib/bind/nakpanel/zone-14";`, "allow-transfer { none; }"} {
		if !strings.Contains(inc, part) {
			t.Error(inc)
		}
	}
	for _, mode := range []string{"disabled", "secondary"} {
		req.Mode = mode
		req.UpstreamPrimaries = []string{"192.0.2.2"}
		if _, err := normalizeDNSZoneRequest(req, "/tmp"); err == nil {
			t.Error(mode)
		}
	}
	req.Mode = "primary"
	req.ZoneID = 0
	if _, err := normalizeDNSZoneRequest(req, "/tmp"); err == nil {
		t.Error("untracked signing")
	}
	normalized.DNSSEC = false
	if strings.Contains(RenderDNSZoneIncludeRequest(normalized, dnsMasterPath(normalized)), "signing") || dnsMasterPath(normalized) != "/etc/bind/zones/db.signed.test" {
		t.Error("unsigned zone changed")
	}
}
func TestHostingRequestFilter(t *testing.T) {
	for _, v := range []string{"", "off", "standard", "strict"} {
		s := renderNginxServerControls(SitePlan{Limits: types.SiteResourceLimits{RequestFilter: v}})
		if !strings.Contains(s, "acme-challenge") || strings.Contains(s, "wp-config") != (v == "standard" || v == "strict") || strings.Contains(s, "xmlrpc") != (v == "strict") {
			t.Error(v, s)
		}
	}
}
