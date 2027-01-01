package panelhttp

import (
	"context"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/control/web"
	"github.com/nakroteck/nakpanel/internal/site"
)

// Only query an authorized site name, never a user-supplied resolver or URL.
func (s *Server) loadDNSCheck(r *http.Request, actorID int64, data dashboard.Data, v *web.WorkspaceView) {
	if v.Route == "site-detail" && v.Tab == "ssl" {
		loadServedCertificate(r, data, v)
		return
	}
	if v.Route != "site-detail" || (v.Tab != "dns" && v.Tab != "mail") {
		return
	}
	for _, item := range data.Sites {
		if item.ID != v.DetailID || site.ValidateDomain(item.Domain) != nil {
			continue
		}
		for _, sub := range data.Subscriptions {
			if sub.ID != item.SubscriptionID || !sub.AllowDNS {
				continue
			}
			parent := item.ID
			if item.DNSZoneMode == "parent" && item.ParentSiteID > 0 {
				parent = item.ParentSiteID
			}
			zone := item.Domain
			var want []string
			var zoneID int64
			for _, z := range data.Phase6.DNSZones {
				if z.SiteID == parent && z.Mode != "disabled" {
					zone = z.Domain
					zoneID = z.ID
					if s.DNSReplication != nil && z.Status == "active" {
						expected := int64(-1)
						if z.Mode == "primary" {
							expected = z.Serial
						}
						v.DNSReplication, v.DNSInSync = s.DNSReplication(zone, expected)
					}
					for _, addr := range []string{z.Address, z.IPv6Address} {
						if ip := net.ParseIP(addr); ip != nil {
							want = append(want, ip.String())
						}
					}
				}
			}
			if v.Tab != "dns" || isPrefetchRequest(r) {
				return
			}
			if runID := parseQueryInt64(r, "dns_run"); runID > 0 {
				v.DNSPreviewUnavailable = true
				if s.dnsTemplates != nil && zoneID > 0 {
					run, err := s.dnsTemplates.SitePreview(r.Context(), actorID, item.ID, runID)
					if err == nil && len(run.Items) == 1 && run.Items[0].ZoneID == zoneID && run.Items[0].OwnerSiteID == item.ID {
						v.DNSPreview = &run
						v.DNSPreviewUnavailable = false
					}
				}
			}
			if r.URL.Query().Get("verify") != "public" {
				return
			}
			expected := map[string]string{}
			for _, record := range data.Phase6.DNSRecords {
				if zoneID == 0 || record.ZoneID != zoneID || record.Type != "TXT" {
					continue
				}
				host := zone
				if record.Host != "@" && record.Host != "" {
					host = record.Host + "." + zone
				}
				if (host == item.Domain && strings.HasPrefix(strings.ToLower(record.Value), "v=spf1")) || host == "_dmarc."+item.Domain || host == "nak1._domainkey."+item.Domain {
					expected[host] = record.Value
				}
			}
			slices.Sort(want)
			ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
			defer cancel()
			names := publicDNSNames(item, data.SubscriptionServices.SitePolicies)
			v.DNSAnswers = make([]web.DNSAnswer, 2*len(names))
			done := make(chan int, len(v.DNSAnswers))
			for i, addr := range []string{"1.1.1.1:53", "8.8.8.8:53"} {
				for j, name := range names {
					go func() {
						var proof chan string
						if j == 0 {
							proof = make(chan string, 1)
							go func() { proof <- checkDNSSEC(ctx, addr, zone) }()
						}
						resolver := &net.Resolver{PreferGo: true, StrictErrors: true, Dial: func(c context.Context, network, _ string) (net.Conn, error) {
							return (&net.Dialer{}).DialContext(c, network, addr)
						}}
						v.DNSAnswers[j*2+i] = readPublicDNS(ctx, resolver, strings.Split(addr, ":")[0], name, zone, want)
						if j == 0 {
							v.DNSAnswers[i].MailPolicy = readMailPolicy(ctx, resolver, name, expected)
							v.DNSAnswers[i].DNSSEC = <-proof
						}
						done <- i
					}()
				}
			}
			for range v.DNSAnswers {
				<-done
			}
			return
		}
	}
}

func publicDNSNames(item dashboard.Site, policies []dashboard.SitePolicy) []string {
	names := []string{item.Domain}
	if item.Delivery.NoWebsite() || strings.HasPrefix(item.Domain, "www.") || len(item.Domain) > 249 {
		return names
	}
	for _, p := range policies {
		if p.SiteID != item.ID || p.SubscriptionID != item.SubscriptionID {
			continue
		}
		switch p.EffectivePolicy.Web.PreferredDomain {
		case "www", "root", "non-www":
			return append(names, "www."+item.Domain)
		}
		break
	}
	return names
}

type dnsLookup interface {
	LookupHost(context.Context, string) ([]string, error)
	LookupNS(context.Context, string) ([]*net.NS, error)
	LookupMX(context.Context, string) ([]*net.MX, error)
}

func readPublicDNS(ctx context.Context, r dnsLookup, server, name, zone string, want []string) web.DNSAnswer {
	answer := web.DNSAnswer{Name: name, Resolver: server, State: "Lookup unavailable", Addresses: "No answer", Nameservers: "No answer", MX: "No answer"}
	ips, err := r.LookupHost(ctx, name+".")
	if err == nil && len(ips) > 0 {
		slices.Sort(ips)
		ips = slices.Compact(ips)
		answer.Addresses = strings.Join(ips, ", ")
		answer.State = "Addresses observed"
		if len(want) > 0 {
			answer.State = "Different from zone address"
			if slices.Equal(ips, want) {
				answer.State = "Addresses match"
			}
		}
	}
	if ns, err := r.LookupNS(ctx, zone+"."); err == nil && len(ns) > 0 {
		var hosts []string
		for _, record := range ns {
			hosts = append(hosts, strings.TrimSuffix(record.Host, "."))
		}
		slices.Sort(hosts)
		answer.Nameservers = strings.Join(hosts, ", ")
	}
	if mx, err := r.LookupMX(ctx, name+"."); err == nil && len(mx) > 0 {
		var hosts []string
		for _, record := range mx {
			hosts = append(hosts, strconv.Itoa(int(record.Pref))+" "+record.Host)
		}
		answer.MX = strings.Join(hosts, ", ")
	}
	return answer
}

type txtLookup interface {
	LookupTXT(context.Context, string) ([]string, error)
}

// Compare only the managed selector. Other DKIM selectors may coexist.
func readMailPolicy(ctx context.Context, r txtLookup, domain string, expected map[string]string) string {
	var results []string
	for _, item := range checkMailPolicy(ctx, r, domain, expected, "zone") {
		results = append(results, item.Name+" "+item.Detail)
	}
	return strings.Join(results, " · ")
}

func checkMailPolicy(ctx context.Context, r txtLookup, domain string, expected map[string]string, reference string) []web.MailCheck {
	var results []web.MailCheck
	for _, check := range []struct{ label, host, version string }{
		{"SPF", domain, "v=spf1"}, {"DKIM (nak1)", "nak1._domainkey." + domain, ""}, {"DMARC", "_dmarc." + domain, "v=dmarc1"},
	} {
		txts, err := r.LookupTXT(ctx, check.host+".")
		var records []string
		for _, txt := range txts {
			fields := strings.FieldsFunc(txt, func(r rune) bool { return r == ' ' || r == ';' || r == '\t' })
			if check.version == "" || (len(fields) > 0 && strings.EqualFold(fields[0], check.version)) {
				records = append(records, txt)
			}
		}
		state := "record observed"
		switch {
		case err != nil:
			state = "lookup unavailable"
			if e, ok := err.(*net.DNSError); ok && e.IsNotFound {
				state = "not found"
			}
		case len(records) == 0:
			state = "not found"
		case len(records) > 1:
			state = "multiple records"
		case expected[check.host] != "":
			state = "differs from " + reference
			if records[0] == expected[check.host] {
				state = "matches " + reference
			}
		}
		results = append(results, web.MailCheck{Name: check.label, Detail: state, OK: state == "matches "+reference})
	}
	return results
}
