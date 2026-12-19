package mailrules

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func TestStalwartMailRules(t *testing.T) {
	file := os.Getenv("NAKPANEL_RULES_TEST_PASSWORD_FILE")
	address := os.Getenv("NAKPANEL_RULES_TEST_MAILBOX")
	if file == "" || !strings.HasSuffix(address, ".test") {
		t.Skip("requires an owned disposable Stalwart mailbox")
	}
	pass, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	apply := func(s Settings) error {
		return Apply(context.Background(), 123, address, strings.TrimSuffix(string(pass), "\n"), s)
	}
	t.Cleanup(func() {
		if e := apply(Settings{}); e != nil {
			t.Errorf("remove: %v", e)
		}
	})
	settings := Settings{Reply: "Away today.\nPlease contact support.", Through: time.Now().UTC().Add(48 * time.Hour).Format("2006-01-02"), Forward: "qa@forward.test", JunkFrom: "robot@local.test"}
	if e = apply(settings); e != nil {
		t.Fatal("install:", e)
	}
	settings.Forward = ""
	if e = apply(settings); e != nil {
		t.Fatal("update:", e)
	}
	if e = apply(Settings{}); e != nil {
		t.Fatal("remove:", e)
	}
}

func TestRulesValidation(t *testing.T) {
	now := time.Date(2026, 12, 19, 10, 30, 0, 0, time.UTC)
	for _, s := range []Settings{{Reply: "\r\n"}, {Reply: "${test}"}, {Reply: "Hello", Through: "2026-12-18"}, {Through: "2026-12-20"}, {Forward: "alias@local.test"}, {Forward: "evil\"@other.test"}, {JunkFrom: "no@address"}, {Forward: "two@example.test,more@example.test"}} {
		if s.Validate("alias@local.test", now) == nil {
			t.Errorf("accepted %#v", s)
		}
	}
	s := Settings{Reply: "Hello \"quoted\"\n\\test", Through: "2026-12-19", Forward: "other@remote.test", JunkFrom: "robot@example.test"}
	if err := s.Validate("alias@local.test", now); err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{`"Hello \"quoted\"`, `redirect :copy "other@remote.test"`, `fileinto :create "Junk"; stop;`, `"2026-12-19"`, `"Auto-Submitted"`, `not duplicate :seconds 86400`, `not envelope :is "from"`, `exists "Message-ID"`} {
		if !strings.Contains(s.script(), expected) {
			t.Errorf("missing %q", expected)
		}
	}
}

func TestRulesLoopbackOwnership(t *testing.T) {
	table := "  14: 0100007F:20FE 0100007F:8ACE 01 00000000:00000000 00:00000000 00000000 0 0 464398 1"
	if !rootPeer(table, 35534) || rootPeer(table, 35533) || rootPeer(strings.Replace(table, " 0 0 ", " 1000 0 ", 1), 35534) {
		t.Fatal("unexpected peer ownership")
	}
}
