package ops

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type dnsTestClient struct {
	fakeACMEProtocolClient
	proof string
}

func (c *dnsTestClient) DNS01ChallengeRecord(token string) (string, error) { return c.proof, nil }
func TestDNSChallengeLifecycle(t *testing.T) {
	for _, scenario := range []string{"success", "timeout", "wrong-zone", "bad-proof", "cleanup"} {
		t.Run(scenario, func(t *testing.T) {
			c := &dnsTestClient{proof: strings.Repeat("A", 43)}
			c.names = []string{"panel.test"}
			if scenario == "wrong-zone" {
				c.names = []string{"other.test"}
			}
			if scenario == "bad-proof" {
				c.proof = "\n"
			}
			var trace string
			add := func(ctx context.Context, key, name, proof string, write bool) error {
				if name != "_acme-challenge.panel.test." || key != "enrolled" || proof != c.proof {
					t.Fatal("unexpected DNS mutation")
				}
				if write {
					trace += "+"
				} else {
					trace += "-"
					if scenario == "cleanup" {
						return errors.New("failed")
					}
				}
				return nil
			}
			wait := func(context.Context, string, string) error {
				trace += "?"
				if scenario == "timeout" {
					return context.DeadlineExceeded
				}
				return nil
			}
			c.onAccept = func() { trace += "!" }
			err := completeDNSAuthorization(context.Background(), c, ACMEIssueRequest{Domain: "panel.test", DNSKey: "enrolled"}, "auth", add, wait)
			want := map[string]string{"success": "+?!-", "timeout": "+?-", "cleanup": "+?!-"}[scenario]
			if trace != want || (err == nil) != (scenario == "success") {
				t.Fatalf("trace=%s err=%v", trace, err)
			}
		})
	}
}
func TestDNSWildcardCSRNames(t *testing.T) {
	names := []string{"panel.test", "*.panel.test"}
	der := testCertificateDER(t, names[0], time.Now().Add(time.Hour), names[1])
	if _, _, err := encodeCertificateChain([][]byte{der}, names); err != nil {
		t.Fatal(err)
	}
	der = testCertificateDER(t, names[0], time.Now().Add(time.Hour), "www.panel.test")
	if _, _, err := encodeCertificateChain([][]byte{der}, names); err == nil {
		t.Fatal("missing wildcard accepted")
	}
}
