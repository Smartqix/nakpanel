package failure

import (
	"os"
	"regexp"
	"testing"
)

func TestExplainPicksTheMostSpecificCause(t *testing.T) {
	for _, tc := range []struct{ kind, raw, title string }{
		{"tls", "acme: error: 403 :: urn:ietf:params:acme:error:unauthorized :: Invalid response from http://a.test/.well-known/acme-challenge/x: 404", "The certificate authority could not read its check file"},
		{"issue_cert", "DNS problem: NXDOMAIN looking up A for a.test", "The domain does not point to this server yet"},
		{"issue_cert", "urn:ietf:params:acme:error:rateLimited: too many certificates already issued", "The certificate authority is limiting requests for this domain"},
		{"issue_cert", "urn:ietf:params:acme:error:caa: CAA record for a.test prevents issuance", "A CAA record blocks this certificate authority"},
		{"issue_cert", "DNS problem: SERVFAIL looking up CAA for a.test", "The domain does not point to this server yet"},
		{"create_backup", "write /var/lib/nakpanel/backups/x: no space left on device", "There is no space left"},
		{"restore_backup", `restore database "shop" (original files retained; database imports may have partially committed): exit status 1`, "A database could not be restored"},
		{"restore_backup", "open backup archive: no such file", "This backup file is damaged or missing"},
		{"deploy_php_release", "Composer audit found a blocking security advisory", "Composer could not prepare this release"},
		{"configure_dns_zone", "dial unix /run/nakpanel/agent.sock: connect: connection refused", "The panel lost contact with the server agent"},
		{"mail", "", "The mail settings were not applied"},
		{"something_new", "odd", "It did not finish"},
	} {
		if got := Explain(tc.kind, tc.raw); got.Title != tc.title || got.Next == "" {
			t.Errorf("Explain(%q, %q) = %q, want %q", tc.kind, tc.raw, got.Title, tc.title)
		}
	}
}

// The browser offers more help by topic, so every topic must exist there too.
func TestEveryTopicIsKnownToTheBrowser(t *testing.T) {
	script, err := os.ReadFile("../web/static/operations.js")
	if err != nil {
		t.Fatal(err)
	}
	topics := map[string]bool{unknown.Topic: true}
	for _, r := range rules {
		topics[r.cause.Topic] = true
	}
	for _, group := range byKind {
		topics[group.cause.Topic] = true
	}
	for topic := range topics {
		if !regexp.MustCompile(`(?m)^    ` + topic + `: \['`).Match(script) {
			t.Errorf("operations.js has no diagnostics for %q", topic)
		}
	}
}
