package ops

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/types"
)

const networkFixture = `[{"blog_id":"1","site_id":"1","domain":"example.test","path":"/","archived":"0","spam":"0","deleted":"0"},{"blog_id":2,"site_id":1,"domain":"example.test","path":"/news/","archived":0,"spam":0,"deleted":0}]`

func TestWordPressNetworkParsingAndOwnership(t *testing.T) {
	sites, err := parseNetworkSites([]byte(networkFixture), "example.test")
	if err != nil || len(sites) != 2 || sites[0].Target() != "" || sites[1].Target() != "2.news" {
		t.Fatal(sites, err)
	}
	for _, s := range []string{`[]`, `null`, strings.Replace(networkFixture, "example.test", "other.test", 1),
		strings.Replace(networkFixture, "/news/", "/../../", 1), strings.Replace(networkFixture, "/news/", "/", 1),
		strings.Replace(networkFixture, `"site_id":1`, `"site_id":2`, 1), strings.Replace(networkFixture, `"blog_id":2`, `"blog_id":1`, 1),
		strings.Replace(networkFixture, `"spam":0`, `"spam":1`, 1), strings.Replace(networkFixture, `"deleted":0`, `"deleted":1`, 1),
		strings.Replace(networkFixture, `"archived":0`, `"archived":null`, 1)} {
		if _, err := parseNetworkSites([]byte(s), "example.test"); err == nil {
			t.Fatalf("accepted ambiguous network %s", s)
		}
	}
}

func TestWordPressNetworkMutationRequiresMatchingDatabaseAndReadback(t *testing.T) {
	runner := &wordpressRunner{outputs: map[string][]byte{}, fail: map[string]error{}}
	p := newWordPressProvisionerForTest(t, runner)
	spec := wordpressSpec()
	spec.Policy.Permissions.Backups = true
	spec.Policy.Backups.Enabled = true
	spec.Policy.Resources.MaxBackups = 4
	root, _ := p.documentRoot(spec)
	if err := os.MkdirAll(root, 0750); err != nil {
		t.Fatal(err)
	}
	for file, content := range map[string]string{"wp-load.php": "<?php", "wp-config.php": "<?php define('MULTISITE', true); define('DB_NAME', 'wp_test'); define('DB_HOST', 'localhost');"} {
		if err := os.WriteFile(filepath.Join(root, file), []byte(content), 0640); err != nil {
			t.Fatal(err)
		}
	}
	req := types.WordPressOperationReq{Site: spec, TargetType: types.WordPressTargetSubsite, TargetSlug: "2.news", Action: types.WordPressActionArchiveSubsite, NetworkDatabase: "wp_test"}
	if _, err := p.changeWordPressSubsite(t.Context(), req); err == nil || len(runner.commands) != 0 {
		t.Fatal("permission bypass")
	}
	spec.Policy.Permissions.WordPressMultisite = true
	req.Site = spec
	p.setTestWPOutput(runner, spec, networkListArgs(spec), []byte(networkFixture))
	for _, edit := range []func(*types.WordPressOperationReq){
		func(r *types.WordPressOperationReq) { r.NetworkDatabase = "wp_other" },
		func(r *types.WordPressOperationReq) { r.TargetSlug = "2.obsolete" },
		func(r *types.WordPressOperationReq) { r.TargetSlug = "1.main" },
		func(r *types.WordPressOperationReq) { r.TargetSlug = "2.--help" },
		func(r *types.WordPressOperationReq) { r.Action = types.WordPressActionUnarchiveSubsite },
		func(r *types.WordPressOperationReq) { r.Site.Policy.Permissions.Backups = false },
	} {
		altered := req
		edit(&altered)
		if _, err := p.changeWordPressSubsite(t.Context(), altered); err == nil {
			t.Fatal("accepted invalid request")
		}
	}
	for _, command := range runner.commands {
		if !slices.Contains(command.args, "list") {
			t.Fatal(command)
		}
	}
	for _, verb := range []string{"archive", "unarchive"} {
		restore := verb == "unarchive"
		if restore {
			req.Action = types.WordPressActionUnarchiveSubsite
			p.setTestWPOutput(runner, spec, networkListArgs(spec), []byte(strings.Replace(networkFixture, `"archived":0`, `"archived":1`, 1)))
		}
		result, err := p.changeWordPressSubsite(t.Context(), req)
		if err != nil || !result.Changed {
			t.Fatal(err)
		}
		cmd := runner.commands[len(runner.commands)-1]
		if cmd.name != "runuser" || !slices.Contains(cmd.args, "npdemo") || !strings.Contains(strings.Join(cmd.args, " "), "site "+verb+" 2 --url=http://example.test --skip-plugins --skip-themes") {
			t.Fatal(cmd)
		}
		result.Inventory = types.WordPressInventory{Multisite: true, Sites: []types.WordPressSubsite{{ID: 2, Path: "/news/", Archived: restore}}}
		if componentChangeVerified(req, result) {
			t.Fatal("stale observation passed")
		}
		result.Inventory.Sites[0].Archived = !restore
		if !componentChangeVerified(req, result) {
			t.Fatal("updated state was not verified")
		}
	}
}
