package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/control/migration"
	"github.com/nakroteck/nakpanel/internal/control/web"
	"github.com/nakroteck/nakpanel/internal/types"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	data, err := readLocal(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
func TestPanelPreview(t *testing.T) {
	for _, tc := range []struct{ source, review, first string }{
		{"site", fixture(t, "choices.csv"), "shop.example.test"},
		{"webspace", fixture(t, "choices.csv"), "shop.example.test"},
		{"cpanel", "blog.example.test,8.5,none,external", "blog.example.test"},
	} {
		t.Run(tc.source, func(t *testing.T) {
			var i migration.Inventory
			var err error
			if tc.source == "cpanel" {
				i, err = migration.Parse("cpanel", []byte(fixture(t, "cpanel.json")))
			} else {
				b := strings.ReplaceAll(fixture(t, "plesk.xml"), "site>", tc.source+">")
				i, err = migration.Parse("plesk", []byte(b))
			}
			if err != nil {
				t.Fatal(err)
			}
			if i.Rows[0].Domain != tc.first || i.Rows[0].PHP != strings.Split(tc.review, ",")[1] || i.Rows[len(i.Rows)-1].Hold == "" {
				t.Fatal(i)
			}
			d := dashboard.Data{Capabilities: types.RuntimeCapabilities{PHPRuntimes: []types.PHPRuntimeCapability{{Version: "8.5", Ready: true}, {Version: "8.4", Ready: true}}}}
			preview := func() web.MigrationPreview {
				csv, err := i.Output("csv")
				if err != nil {
					t.Fatal(err)
				}
				result := web.PreviewMigration(i.Source, string(csv), d)
				if result.Error != "" || len(result.Rows) != len(i.Rows) {
					t.Fatal(result)
				}
				return result
			}
			for _, r := range preview().Rows {
				if r.URL != "" {
					t.Fatal("unreviewed destination", r)
				}
			}
			if err := i.ApplyChoices([]byte(tc.review)); err != nil {
				t.Fatal(err)
			}
			rows := preview().Rows
			if !strings.HasPrefix(rows[0].URL, "/sites/new?") || rows[1].URL != "" || rows[len(rows)-1].URL != "" {
				t.Fatal(rows)
			}
			if err := i.ApplyChoices([]byte(tc.review)); err == nil {
				t.Fatal("accepted duplicate review")
			}
		})
	}
}
func TestPleskValidation(t *testing.T) {
	b := fixture(t, "plesk.xml")
	for _, bad := range []string{
		b + b, b[:len(b)-9], strings.Replace(b, "<packet ", `<!DOCTYPE packet [<!ENTITY x SYSTEM "file:///tmp/PRIVATE">]><packet `, 1),
		strings.Replace(b, "shop.example.test", "other.example.test", 1), strings.Replace(b, "<name>shop", "<name><nested/>shop", 1), strings.Replace(b, "php_handler_id", "ftp_password", 1), strings.Replace(b, "<status>ok", "<status>error", 1),
		strings.Replace(b, "<name>shop", "<name>PRIVATE</name><name>shop", 1), strings.ReplaceAll(b, "shop.example.test", "=PRIVATE"),
		strings.Replace(b, "faq.example.test", "SHOP.EXAMPLE.TEST", 1), strings.Replace(b, "<id>10", "<id>&external;", 1),
		strings.Replace(b, "<site>", "<site xmlns='urn:PRIVATE'>", 1),
	} {
		if _, err := migration.Parse("plesk", []byte(bad)); err == nil || strings.Contains(err.Error(), "PRIVATE") {
			t.Fatal("malformed XML accepted or leaked", err)
		}
	}
}
func TestCPValidation(t *testing.T) {
	b := fixture(t, "cpanel.json")
	for _, bad := range []string{b + b, b[:12], strings.Replace(b, "php_get_vhost_versions", "listaccts", 1),
		strings.Replace(b, `"result":1`, `"result":0`, 1), strings.Replace(b, `"result":1`, `"result":0,"Result":1`, 1),
		strings.Replace(b, "Blog.example.test", "127.0.0.1", 1), strings.Replace(b, "Blog.example.test", "=PRIVATE", 1),
		strings.Replace(b, "Blog.example.test", "preview.example.test", 1),
	} {
		if _, err := migration.Parse("cpanel", []byte(bad)); err == nil || strings.Contains(err.Error(), "PRIVATE") {
			t.Fatal("malformed JSON accepted or leaked", err)
		}
	}
	i, err := migration.Parse("cpanel", []byte(strings.Replace(b, "ea-php85", `PRIVATE","documentroot":"/home/PRIVATE`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"json", "csv"} {
		out, err := i.Output(format)
		if err != nil || strings.Contains(string(out), "PRIVATE") {
			t.Fatal("leak")
		}
	}
	for _, bad := range []string{"other.test,8.4,none,none", "disabled.example.test,8.4,none,none", "blog.example.test,8.5,none,=PRIVATE", "blog.example.test,8.5,none", "blog.example.test,8.5,postgres,imap,none"} {
		if i.ApplyChoices([]byte(bad)) == nil {
			t.Fatal("bad choices accepted")
		}
	}
}
func TestSizeAndFileType(t *testing.T) {
	path := filepath.Join(t.TempDir(), "over-limit")
	if err := os.WriteFile(path, make([]byte, maxInput+1), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readLocal(path); err == nil {
		t.Fatal("oversize input accepted")
	}
	link := path + ".link"
	if err := os.Symlink("testdata/plesk.xml", link); err != nil {
		t.Fatal(err)
	}
	if _, err := readLocal(link); err == nil {
		t.Fatal("link accepted")
	}
	if _, err := migration.Parse("cpanel", make([]byte, maxInput+1)); err == nil {
		t.Fatal("oversize metadata accepted")
	}
}
