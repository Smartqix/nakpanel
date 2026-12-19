package panelhttp

import (
	"context"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"golang.org/x/net/dns/dnsmessage"
)

func TestPublicDNSSECProof(t *testing.T) {
	name := dnsmessage.MustNewName("example.test.")
	want := dnsmessage.Question{Name: name, Type: dsType, Class: dnsmessage.ClassINET}
	lookup := func(modify func(*dnsmessage.Message)) (dnsProof, error) {
		r := dnsmessage.Resource{Header: dnsmessage.ResourceHeader{Name: name, Class: dnsmessage.ClassINET}, Body: &dnsmessage.UnknownResource{Type: dsType, Data: append([]byte{0x12, 0x34, 13, 2}, make([]byte, 32)...)}}
		value := dnsmessage.Message{Header: dnsmessage.Header{Response: true, AuthenticData: true}, Questions: []dnsmessage.Question{want}, Answers: []dnsmessage.Resource{r}}
		if modify != nil {
			modify(&value)
		}
		payload, err := value.Pack()
		if err != nil {
			t.Fatal(err)
		}
		return parseProof(payload, want)
	}
	ds, err := lookup(nil)
	if err != nil || ds.count != 1 || !ds.authenticated || len(ds.tags) != 1 || ds.tags[0] != "4660" {
		t.Fatalf("DS details %+v %v", ds, err)
	}
	for _, modify := range []func(*dnsmessage.Message){
		func(m *dnsmessage.Message) { m.Truncated = true },
		func(m *dnsmessage.Message) { m.CheckingDisabled = true },
		func(m *dnsmessage.Message) { m.Questions[0].Type = keyType },
		func(m *dnsmessage.Message) { m.Answers[0].Header.Name = dnsmessage.MustNewName("different.test.") },
		func(m *dnsmessage.Message) { m.RCode = dnsmessage.RCodeServerFailure },
		func(m *dnsmessage.Message) {
			m.Answers[0].Body = &dnsmessage.UnknownResource{Type: dsType, Data: []byte{1}}
		},
	} {
		if _, err := lookup(modify); err == nil {
			t.Error("trusted an incomplete or unrelated DNS response")
		}
	}
	signed := dnsProof{count: 1, authenticated: true}
	for _, tc := range []struct {
		ds, key dnsProof
		want    string
	}{
		{ds, signed, "Resolver validated"}, {dnsProof{}, signed, "without a parent DS"}, {ds, dnsProof{}, "no DNSKEY"}, {ds, dnsProof{count: 1}, "did not authenticate"}, {dnsProof{}, dnsProof{}, "No DS or DNSKEY"},
	} {
		if !strings.Contains(dnssecSummary("example.test", tc.ds, tc.key), tc.want) {
			t.Error(tc.want)
		}
	}
	if _, err = queryProof(context.Background(), "custom:53", "domain.test", dsType); err == nil {
		t.Fatal("accepted a caller-controlled resolver")
	}
}

func TestCertificateScopeRequiresExplicitCheck(t *testing.T) {
	r := httptest.NewRequest("GET", "/sites/1?tab=ssl&verify=certificate", nil)
	if workspaceSections(r, "site-detail", "ssl", 0, false)&dashboard.LoadServices == 0 {
		t.Fatal("missing effective policy")
	}
	r.Header.Set("Sec-Purpose", "prefetch")
	if workspaceSections(r, "site-detail", "ssl", 0, false)&dashboard.LoadServices != 0 {
		t.Fatal("prefetch triggered certificate check")
	}
}

func TestDNSSECResolvers(t *testing.T) {
	if os.Getenv("NAKPANEL_TEST_DNSSEC") != "1" {
		t.Skip("requires live public DNS validation")
	}
	for _, endpoint := range []string{"1.1.1.1:53", "8.8.8.8:53"} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		result := checkDNSSEC(ctx, endpoint, "cloudflare.com")
		cancel()
		if !strings.Contains(result, "Resolver validated") {
			t.Errorf("%s: %s", endpoint, result)
		}
		t.Log(endpoint, result)
	}
}
