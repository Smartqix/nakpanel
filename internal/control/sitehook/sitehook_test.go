package sitehook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/testutil/removaldb"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func testConfig(t *testing.T, siteID int64) (config, string) {
	t.Helper()
	c := config{URL: "https://monitor.example.test/hook", Secret: strings.Repeat("ab", 32), UserID: 2, SiteID: siteID, Domain: "owned.test"}
	path := filepath.Join(t.TempDir(), "monitor.json")
	saveConfig(t, c, path)
	return c, path
}

func saveConfig(t *testing.T, c config, path string) {
	t.Helper()
	data, err := json.Marshal([]config{c})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestSiteWebhookConfig(t *testing.T) {
	valid, path := testConfig(t, 1)
	if got, err := loadConfig(path); err != nil || len(got) != 1 || got[0] != valid {
		t.Fatalf("valid config rejected: %v", err)
	}
	other := valid
	other.SiteID = 2
	for _, tc := range []struct {
		list  []config
		allow bool
	}{
		{[]config{valid, other}, true},
		{[]config{valid, valid}, false},
		{[]config{}, false},
		{[]config{valid, other, valid, other, valid}, false},
	} {
		input, err := json.Marshal(tc.list)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, input, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err = loadConfig(path); (err == nil) != tc.allow {
			t.Fatal("invalid binding list handling", err)
		}
	}
	saveConfig(t, valid, path)
	link := path + ".link"
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if _, err := loadConfig(link); err != errConfig {
		t.Error("followed symlink")
	}
	for _, url := range []string{"http://example.org", "https://token@example.org/", "https://localhost", "https://127.0.0.1", "https://[::1]", "https://demo.test:8080", "https://demo.test/?token=a", "https://demo.test/#a"} {
		c := valid
		c.URL = url
		saveConfig(t, c, path)
		if _, err := loadConfig(path); err != errConfig {
			t.Errorf("accepted %s", url)
		}
	}
	invalid := valid
	invalid.Secret = "deadbeef"
	saveConfig(t, invalid, path)
	if _, err := loadConfig(path); err != errConfig {
		t.Error("short key accepted")
	}
	saveConfig(t, valid, path)
	if err := os.Chmod(path, 0640); err != nil {
		t.Fatal(err)
	}
	if _, err := loadConfig(path); err != errConfig {
		t.Error("group readable key accepted")
	}
	if err := New(nil, "").Work(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
}

func TestSiteWebhookDestination(t *testing.T) {
	good := net.IPAddr{IP: net.ParseIP("1.1.1.1")}
	if got, err := publicAddress([]net.IPAddr{good}); err != nil || got != "1.1.1.1:443" {
		t.Fatalf("address=%s err=%v", got, err)
	}
	if _, err := publicAddress(nil); err != errDestination {
		t.Error("empty answer accepted")
	}
	for _, s := range []string{"0.0.0.0", "127.0.0.1", "10.1.2.3", "169.254.169.254", "192.168.0.1", "100.64.0.1", "::1", "fc00::1", "::ffff:10.1.2.3", "fe80::1234", "2001:db8::1", "64:ff9b::a00:1"} {
		if _, err := publicAddress([]net.IPAddr{good, {IP: net.ParseIP(s)}}); err != errDestination {
			t.Errorf("accepted mixed response with %s", s)
		}
	}
}

func TestSiteWebhookNoRedirectOrErrorLeak(t *testing.T) {
	c, _ := testConfig(t, 1)
	for _, code := range []int{0, 302, 500} {
		calls := 0
		err := send(t.Context(), transportFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			if code == 0 {
				return nil, errors.New("sensitive details")
			}
			return &http.Response{StatusCode: code, Header: http.Header{"Location": {"https://redirect.test/"}}, Body: io.NopCloser(strings.NewReader("sensitive details"))}, nil
		}), c, "test", []byte("{}"))
		if calls != 1 || err != errDelivery {
			t.Errorf("code=%d err=%v calls=%d", code, err, calls)
		}
	}
}

func TestSiteWebhookPostgres(t *testing.T) {
	db := removaldb.New(t, "")
	removaldb.Site(t, db, 2, "primary.test", nil)
	siteID := removaldb.Site(t, db, 2, "owned.test", nil)
	c, path := testConfig(t, siteID)
	w := New(db, path)
	var ids []string
	var snapshots []map[string]any
	w.transport = transportFunc(func(r *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		if r.URL.String() != c.URL || r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Fatal("unexpected request")
		}
		id := r.Header.Get("X-Nakpanel-Delivery")
		ts := r.Header.Get("X-Nakpanel-Timestamp")
		stamp, err := strconv.ParseInt(ts, 10, 64)
		if err != nil || id == "" || time.Since(time.Unix(stamp, 0)).Abs() > 5*time.Second {
			t.Fatal("invalid signature headers")
		}
		key, _ := hex.DecodeString(c.Secret)
		mac := hmac.New(sha256.New, key)
		io.WriteString(mac, ts+"."+id+"."+string(body))
		if r.Header.Get("X-Nakpanel-Signature") != "sha256="+hex.EncodeToString(mac.Sum(nil)) {
			t.Fatal("bad signature")
		}
		var snapshot map[string]any
		if json.Unmarshal(body, &snapshot) != nil || snapshot["domain"] != c.Domain || snapshot["site_id"] != float64(siteID) || strings.Contains(string(body), c.Secret) || snapshot["last_successful_check"] != nil {
			t.Fatal("invalid snapshot")
		}
		ids = append(ids, id)
		snapshots = append(snapshots, snapshot)
		code := 204
		if len(ids) == 1 {
			code = 503
		}
		return &http.Response{StatusCode: code, Body: http.NoBody}, nil
	})
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	run := func(wantErr error, count int) {
		t.Helper()
		if err := w.Work(t.Context(), nil); err != wantErr || len(ids) != count {
			t.Fatalf("got err=%v sends=%d want err=%v sends=%d", err, len(ids), wantErr, count)
		}
	}
	run(nil, 0)
	admin := auth.SessionUser{ID: 1, Role: auth.RoleAdmin}
	p, err := w.Settings(t.Context(), admin, siteID)
	if err != nil || p.Enabled {
		t.Fatalf("settings: %v", err)
	}
	p.Enabled = true
	if err = w.Save(t.Context(), admin, siteID, p.Preferences); err != nil {
		t.Fatal(err)
	}
	if err = w.Save(t.Context(), admin, siteID, p.Preferences); err != ErrConflict {
		t.Fatal("accepted stale revision", err)
	}
	run(errDelivery, 1)
	run(nil, 1)
	exec("UPDATE site_webhook_delivery SET next_attempt_at=now()-interval '1 minute'")
	exec("UPDATE users SET login_disabled=true WHERE id=2")
	run(nil, 1)
	exec("UPDATE users SET login_disabled=false WHERE id=2")
	mismatch := c
	mismatch.Domain = "other.test"
	saveConfig(t, mismatch, path)
	run(nil, 1)
	mismatch = c
	mismatch.UserID = 1
	saveConfig(t, mismatch, path)
	run(nil, 1)
	saveConfig(t, c, path)
	run(nil, 2)
	run(nil, 2)
	exec("UPDATE sites SET status='failed' WHERE id=$1", siteID)
	run(nil, 3)
	if ids[0] != ids[1] || ids[1] == ids[2] {
		t.Fatal("invalid idempotency")
	}
	var state string
	var failures int
	if err := db.QueryRow("SELECT state,failures FROM site_webhook_delivery").Scan(&state, &failures); err != nil || state != "sent" || failures != 0 {
		t.Fatalf("state=%s failures=%d err=%v", state, failures, err)
	}
	if snapshots[0]["tls"] != nil || snapshots[0]["mail"] != nil {
		t.Fatal("unselected data delivered")
	}
	p, err = w.Settings(t.Context(), admin, siteID)
	if err != nil || p.State != "sent" || p.Updated == nil {
		t.Fatal("missing receipt", err)
	}
	exec("UPDATE subscription_entitlements SET allow_tls=true, hosting_policy=jsonb_set(hosting_policy,'{permissions,tls}','true') WHERE subscription_id=2")
	p.Topics = []string{"tls"}
	if err = w.Save(t.Context(), admin, siteID, p.Preferences); err != nil {
		t.Fatal(err)
	}
	run(nil, 4)
	if snapshots[3]["tls"] == nil || ids[3] == ids[2] {
		t.Fatal("topic or fresh delivery missing")
	}
	p, err = w.Settings(t.Context(), admin, siteID)
	if err != nil || !p.Includes("tls") {
		t.Fatal("topics not persisted")
	}
	p.Enabled = false
	if err = w.Save(t.Context(), admin, siteID, p.Preferences); err != nil {
		t.Fatal(err)
	}
	exec("UPDATE sites SET status='active' WHERE id=$1", siteID)
	run(nil, 4)
	var audits int
	if err = db.QueryRow("SELECT count(*) FROM audit_events WHERE action='site.webhook_saved' AND target_id=$1 AND actor_user_id=1 AND metadata::text NOT LIKE '%monitor%'", siteID).Scan(&audits); err != nil || audits != 3 {
		t.Fatal("audit mismatch", audits, err)
	}
	// A queued node-level tick must become a no-op after site removal.
	exec("DELETE FROM sites WHERE id=$1", siteID)
	run(nil, 4)
	var receipts int
	if err := db.QueryRow("SELECT (SELECT count(*) FROM site_webhook_delivery) + (SELECT count(*) FROM site_webhook_preferences)").Scan(&receipts); err != nil || receipts != 0 {
		t.Fatalf("site deletion retained webhook receipts=%d err=%v", receipts, err)
	}
}
