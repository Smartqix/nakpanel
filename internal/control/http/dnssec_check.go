package panelhttp

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/control/display"
	"github.com/nakroteck/nakpanel/internal/control/web"
	"github.com/nakroteck/nakpanel/internal/site"
	"golang.org/x/net/dns/dnsmessage"
)

const (
	dsType  dnsmessage.Type = 43
	keyType dnsmessage.Type = 48
)

// Use authenticated HTTPS for the recursive resolver's AD assertion. UDP
// answers from the ordinary public-record comparison are never proof of trust.
var validatingResolver = &http.Client{
	Timeout:       3 * time.Second,
	Transport:     &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, DisableCompression: true, MaxResponseHeaderBytes: 16384, MaxConnsPerHost: 6, IdleConnTimeout: 30 * time.Second},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

type dnsProof struct {
	count         int
	authenticated bool
	tags          []string
}

var errDNSProof = errors.New("public DNS evidence unavailable")

func queryProof(ctx context.Context, resolver, zone string, kind dnsmessage.Type) (dnsProof, error) {
	var url string
	switch resolver {
	case "1.1.1.1:53":
		url = "https://cloudflare-dns.com/dns-query"
	case "8.8.8.8:53":
		url = "https://dns.google/dns-query"
	default:
		return dnsProof{}, errDNSProof
	}
	if site.ValidateDomain(zone) != nil {
		return dnsProof{}, errDNSProof
	}
	name, err := dnsmessage.NewName(zone + ".")
	if err != nil {
		return dnsProof{}, errDNSProof
	}
	question := dnsmessage.Question{Name: name, Type: kind, Class: dnsmessage.ClassINET}
	var opt dnsmessage.ResourceHeader
	if err = opt.SetEDNS0(1232, 0, true); err != nil {
		return dnsProof{}, errDNSProof
	}
	msg := dnsmessage.Message{Header: dnsmessage.Header{RecursionDesired: true}, Questions: []dnsmessage.Question{question}, Additionals: []dnsmessage.Resource{{Header: opt, Body: &dnsmessage.OPTResource{}}}}
	wire, err := msg.Pack()
	if err != nil {
		return dnsProof{}, errDNSProof
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(wire))
	if err != nil {
		return dnsProof{}, errDNSProof
	}
	req.Header.Set("Content-Type", "application/dns-message")
	req.Header.Set("Accept", "application/dns-message")
	reply, err := validatingResolver.Do(req)
	if err != nil {
		return dnsProof{}, errDNSProof
	}
	defer reply.Body.Close()
	typ, _, err := mime.ParseMediaType(reply.Header.Get("Content-Type"))
	if err != nil || typ != "application/dns-message" || reply.StatusCode != http.StatusOK {
		return dnsProof{}, errDNSProof
	}
	encoded, err := io.ReadAll(io.LimitReader(reply.Body, 65536))
	if err != nil || len(encoded) > 65535 {
		return dnsProof{}, errDNSProof
	}
	return parseProof(encoded, question)
}

func parseProof(data []byte, want dnsmessage.Question) (dnsProof, error) {
	var msg dnsmessage.Message
	if msg.Unpack(data) != nil || !msg.Response || msg.ID != 0 || msg.OpCode != 0 || msg.Truncated || msg.CheckingDisabled || msg.RCode != dnsmessage.RCodeSuccess || len(msg.Questions) != 1 || msg.Questions[0] != want {
		return dnsProof{}, errDNSProof
	}
	result := dnsProof{authenticated: msg.AuthenticData}
	for _, record := range msg.Answers {
		if record.Header.Type == dnsmessage.TypeCNAME {
			return dnsProof{}, errDNSProof
		}
		if record.Header.Type != want.Type {
			continue
		}
		if !strings.EqualFold(record.Header.Name.String(), want.Name.String()) || record.Header.Class != dnsmessage.ClassINET {
			return dnsProof{}, errDNSProof
		}
		raw, ok := record.Body.(*dnsmessage.UnknownResource)
		if !ok || len(raw.Data) < 5 {
			return dnsProof{}, errDNSProof
		}
		switch want.Type {
		case dsType:
			if len(result.tags) < 8 {
				result.tags = append(result.tags, fmt.Sprint(binary.BigEndian.Uint16(raw.Data)))
			}
		case keyType:
			if raw.Data[2] != 3 {
				return dnsProof{}, errDNSProof
			}
		default:
			return dnsProof{}, errDNSProof
		}
		result.count++
	}
	slices.Sort(result.tags)
	return result, nil
}

func dnssecSummary(zone string, ds, key dnsProof) string {
	switch {
	case ds.count == 0 && key.count == 0:
		return zone + " · No DS or DNSKEY records found."
	case ds.count == 0:
		return zone + " · DNSKEY published without a parent DS. Review delegation with your DNS provider."
	case key.count == 0:
		return zone + " · The parent has a DS but the zone has no DNSKEY. Review the signing configuration."
	case !ds.authenticated || !key.authenticated:
		return zone + " · DS and DNSKEY found. This resolver did not authenticate both sets."
	default:
		return fmt.Sprintf("%s · Resolver validated DS and DNSKEY. DS key tags: %s.", zone, strings.Join(ds.tags, ", "))
	}
}
func checkDNSSEC(ctx context.Context, addr, zone string) string {
	ds, err := queryProof(ctx, addr, zone, dsType)
	if err == nil {
		if key, e := queryProof(ctx, addr, zone, keyType); e == nil {
			return dnssecSummary(zone, ds, key)
		}
	}
	return zone + " · Could not verify delegation. Check the parent DS and zone keys with your DNS provider."
}

// Inspect only the intended vhost on the fixed local listener. Never display
// SANs for other tenants or trust an unverified certificate.
func loadServedCertificate(r *http.Request, data dashboard.Data, v *web.WorkspaceView) {
	if r.URL.Query().Get("verify") != "certificate" || isPrefetchRequest(r) {
		return
	}
	for _, item := range data.Sites {
		if item.ID != v.DetailID || item.Status != "active" || item.Delivery.NoWebsite() || site.ValidateDomain(item.Domain) != nil || net.ParseIP(item.Domain) != nil {
			continue
		}
		names := publicDNSNames(item, data.SubscriptionServices.SitePolicies)
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		for _, name := range names {
			result := "Could not verify the hostname, expiry or trust chain on this server."
			d := tls.Dialer{Config: &tls.Config{MinVersion: tls.VersionTLS12, ServerName: name}}
			conn, err := d.DialContext(ctx, "tcp4", "127.0.0.1:443")
			if err == nil {
				chain := conn.(*tls.Conn).ConnectionState().VerifiedChains
				if len(chain) > 0 && len(chain[0]) > 0 {
					result = "Trusted here until " + display.Time(chain[0][0].NotAfter)
				}
				_ = conn.Close()
			}
			v.ServedCertificates = append(v.ServedCertificates, web.ServedCertificate{Name: name, Result: result})
		}
		return
	}
}
