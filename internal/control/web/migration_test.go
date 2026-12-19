package web

import (
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/types"
	"strings"
	"testing"
)

func TestMigrationPreflight(t *testing.T) {
	d := dashboard.Data{Sites: []dashboard.Site{{ID: 7, Domain: "taken.test"}}, Capabilities: types.RuntimeCapabilities{PHPRuntimes: []types.PHPRuntimeCapability{{Version: "8.5", Ready: true}}}}
	for _, source := range []string{"cPanel", "Plesk"} {
		r := PreviewMigration(source, "store.test,8.5,mariadb,imap\nold.test,7.4,none,external\nTAKEN.test,8.5,none,external\na.test,static,none,none\nd.test,8.5,postgres,imap", d)
		if len(r.Rows) != 5 || !strings.HasPrefix(r.Rows[0].URL, "/sites/new?") || r.Rows[1].URL != "" || r.Rows[2].URL != "/sites/7" || !strings.Contains(r.Rows[3].URL, "type=static") || r.Rows[4].URL != "" {
			t.Fatalf("%+v", r)
		}
	}
	for _, bad := range []string{"", "a.test,8.5,none,none\nA.test,8.5,none,none", "bad/../foo,8.5,none,none", "a.test,static,none", "127.0.0.1,static,none,none"} {
		if r := PreviewMigration("Plesk", bad, d); r.Error == "" || len(r.Rows) != 0 {
			t.Fatal("invalid batch accepted")
		}
	}
}
