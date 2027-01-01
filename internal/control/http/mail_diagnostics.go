package panelhttp

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/control/web"
	"github.com/nakroteck/nakpanel/internal/site"
	"github.com/nakroteck/nakpanel/internal/types"
)

type mailLookup interface {
	txtLookup
	LookupHost(context.Context, string) ([]string, error)
	LookupMX(context.Context, string) ([]*net.MX, error)
	LookupAddr(context.Context, string) ([]string, error)
}

// Independent public DNS views, using only server-selected resolver addresses.
// Never connect to an address supplied by a tenant or returned by DNS.
func publicMailChecks(ctx context.Context, probe func(mailLookup) []web.MailCheck) []web.MailCheck {
	var checked [2][]web.MailCheck
	var wg sync.WaitGroup
	for i, resolver := range []string{"1.1.1.1", "8.8.8.8"} {
		wg.Go(func() {
			r := &net.Resolver{PreferGo: true, StrictErrors: true, Dial: func(c context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(c, network, net.JoinHostPort(resolver, "53"))
			}}
			for _, result := range probe(r) {
				result.Name = resolver + " · " + result.Name
				checked[i] = append(checked[i], result)
			}
		})
	}
	wg.Wait()
	return append(checked[0], checked[1]...)
}

func (s *Server) loadMailServerChecks(r *http.Request, actor auth.SessionUser, v *web.WorkspaceView) {
	if manager, ok := s.mail.(mailSendingManager); ok {
		var err error
		v.MailSending, err = manager.MailSending(r.Context(), actor)
		v.MailSendingError = err != nil
	} else {
		v.MailSendingError = true
	}
	if r.URL.Query().Get("verify") != "mail" || isPrefetchRequest(r) {
		return
	}
	host := v.MailSettings.MailHostname
	if site.ValidateDomain(host) != nil {
		v.MailChecks = []web.MailCheck{{Name: "Mail hostname", Detail: "Set the mail server hostname before checking reverse DNS."}}
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	v.MailChecks = publicMailChecks(ctx, func(resolver mailLookup) []web.MailCheck {
		return checkMailPTR(ctx, resolver, host)
	})
}

func checkMailPTR(ctx context.Context, r mailLookup, host string) []web.MailCheck {
	ips, err := r.LookupHost(ctx, host+".")
	if err != nil || len(ips) == 0 || len(ips) > 8 {
		return []web.MailCheck{{Name: "Mail hostname", Detail: "Expected one to eight public addresses for " + host}}
	}
	slices.Sort(ips)
	var result []web.MailCheck
	for _, ip := range slices.Compact(ips) {
		check := web.MailCheck{Name: "PTR · " + ip, Detail: "Ask the IP provider to set reverse DNS to " + host + "."}
		if addr := net.ParseIP(ip); addr != nil && addr.IsGlobalUnicast() && !addr.IsPrivate() {
			names, err := r.LookupAddr(ctx, ip)
			if err == nil && slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(strings.TrimSuffix(n, "."), host) }) {
				check.OK = true
				check.Detail = "Forward and reverse DNS agree on " + host + "."
			} else if err != nil {
				check.Detail = "Reverse lookup unavailable. Check the address with your IP provider."
			}
		}
		result = append(result, check)
	}
	return result
}

func (s *Server) loadMailDeliveryChecks(r *http.Request, actor auth.SessionUser, data dashboard.Data, v *web.WorkspaceView) {
	for _, item := range data.Sites {
		if item.ID != v.DetailID || site.ValidateDomain(item.Domain) != nil {
			continue
		}
		for _, domain := range data.SubscriptionServices.MailDomains {
			if item.SubscriptionID != domain.SubscriptionID || (domain.SiteID != 0 && item.ID != domain.SiteID) || item.Domain != domain.Domain || !domain.Enabled || !domain.EffectiveEnabled || domain.Status != "in_sync" {
				continue
			}
			ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
			defer cancel()
			var profile types.MailClientProfile
			var wg sync.WaitGroup
			if manager, ok := s.mail.(interface {
				MailClientSettings(context.Context, auth.SessionUser, int64) (types.MailClientProfile, error)
			}); ok {
				wg.Go(func() {
					p, err := manager.MailClientSettings(ctx, actor, item.SubscriptionID)
					if err == nil {
						profile = p
					}
				})
			}
			zoneSiteID := item.ID
			if item.DNSZoneMode == "parent" && item.ParentSiteID > 0 {
				zoneSiteID = item.ParentSiteID
			}
			serviceIP := ""
			for _, zone := range data.Phase6.DNSZones {
				if zone.SiteID == zoneSiteID && zone.Mode == "primary" {
					serviceIP = zone.ServiceAddress
					if serviceIP == "" {
						serviceIP = zone.Address
					}
					break
				}
			}
			v.MailChecks = publicMailChecks(ctx, func(resolver mailLookup) []web.MailCheck { return checkHostedMail(ctx, resolver, domain, serviceIP) })
			wg.Wait()
			for _, check := range []web.MailCheck{{Name: "IMAPS 993", OK: profile.IMAPTLS}, {Name: "SMTP TLS 465", OK: profile.SMTPTLS}, {Name: "SMTP STARTTLS 587", OK: profile.SMTPSTARTTLS}} {
				check.Detail = "Could not verify the local service and certificate. Contact the provider."
				if check.OK {
					check.Detail = "Local connection verified for " + profile.Hostname + "."
				}
				v.MailChecks = append(v.MailChecks, check)
			}
			return
		}
	}
}

func checkHostedMail(ctx context.Context, r mailLookup, d dashboard.MailDomain, serviceIP string) []web.MailCheck {
	name := d.Domain
	host := "mail." + name
	mx, err := r.LookupMX(ctx, name+".")
	check := web.MailCheck{Name: "MX", Detail: "Expected only 10 " + host + ". Review existing routing before switching."}
	if err == nil && len(mx) == 1 && mx[0].Pref == 10 && strings.EqualFold(strings.TrimSuffix(mx[0].Host, "."), host) {
		check.OK = true
		check.Detail = "10 " + host
	}
	ips, err := r.LookupHost(ctx, host+".")
	address := web.MailCheck{Name: host, Detail: "Check the public mail host address."}
	if err == nil && len(ips) > 0 {
		slices.Sort(ips)
		ips = slices.Compact(ips)
		address.Detail = "Confirm these addresses belong to the mail server · " + strings.Join(ips, ", ")
		if expected := net.ParseIP(serviceIP); expected != nil {
			address.OK = len(ips) == 1 && expected.Equal(net.ParseIP(ips[0])) && expected.IsGlobalUnicast() && !expected.IsPrivate()
			if address.OK {
				address.Detail = "Matches the mail service address · " + serviceIP
			} else {
				address.Detail = "Expected " + serviceIP + " · Found " + strings.Join(ips, ", ")
			}
		}
	}
	expected := map[string]string{name: "v=spf1 mx ~all", "nak1._domainkey." + name: d.DKIMPublicRecord, "_dmarc." + name: fmt.Sprintf("v=DMARC1; p=%s; rua=mailto:postmaster@%s", d.DMARCPolicy, name)}
	return append([]web.MailCheck{check, address}, checkMailPolicy(ctx, r, name, expected, "mail setup")...)
}
