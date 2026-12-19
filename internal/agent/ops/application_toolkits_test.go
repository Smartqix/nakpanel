package ops

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/types"
)

func TestWordPressManagedComponentChanges(t *testing.T) {
	r := &wordpressRunner{outputs: map[string][]byte{}}
	p := newWordPressProvisionerForTest(t, r)
	spec := wordpressSpec()
	root, _ := p.documentRoot(spec)
	if err := os.MkdirAll(root, 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "wp-load.php"), []byte("<?php"), 0640); err != nil {
		t.Fatal(err)
	}
	p.setTestWPIdentityOutputs(r, spec)
	p.setTestWPOutput(r, spec, []string{"core", "version"}, []byte("7.1\n"))
	p.setTestWPOutput(r, spec, []string{"core", "version", "--extra"}, []byte("WordPress version: 7.1\nDatabase revision: 19\nTinyMCE version: 4.0\nPackage language:  fr_FR\n"))
	p.setTestWPOutput(r, spec, []string{"theme", "list", "--format=json"}, []byte("[]"))
	p.setTestWPOutput(r, spec, []string{"plugin", "list", "--format=json"}, []byte("[]"))
	req := types.WordPressOperationReq{OperationID: 7, Site: spec, Action: types.WordPressActionRepairCore, TargetType: "core", RequestedVersion: "7.1"}
	result, err := p.RunWordPress(context.Background(), req)
	if err != nil || !result.Changed || !result.Security.CoreChecksumsValid {
		t.Fatalf("repair %+v %v", result, err)
	}
	if args := strings.Join(r.commands[1].args, " "); !strings.Contains(args, "-u npdemo -- /usr/bin/php8.4") || !strings.HasSuffix(args, "core download --version=7.1 --locale=fr_FR --skip-content --force") {
		t.Fatal(args)
	}
	req.RequestedVersion = "7.0"
	if _, err = p.RunWordPress(context.Background(), req); err == nil {
		t.Fatal("version mismatch accepted")
	}
	req.RequestedVersion = ""
	req.TargetType = "plugin"
	req.TargetSlug = "demo-plugin"
	r.onRun = func(_ string, args []string) {
		cmd := strings.Join(args, " ")
		state := "inactive"
		switch {
		case strings.HasSuffix(cmd, "plugin activate demo-plugin"):
			state = "active"
		case strings.HasSuffix(cmd, "plugin deactivate demo-plugin"), strings.HasSuffix(cmd, "plugin install demo-plugin"):
		default:
			return
		}
		p.setTestWPOutput(r, spec, []string{"plugin", "list", "--format=json"}, []byte(`[{"name":"demo-plugin","version":"1.0","status":"`+state+`"}]`))
	}
	for _, action := range []types.WordPressAction{types.WordPressActionAddComponent, types.WordPressActionActivate, types.WordPressActionDeactivate} {
		req.Action = action
		result, err = p.RunWordPress(context.Background(), req)
		if err != nil || !result.Changed || result.Action != action {
			t.Fatalf("%v change=%+v err=%v", action, result, err)
		}
		if _, err = p.RunWordPress(context.Background(), req); err == nil {
			t.Fatalf("accepted duplicate %v", action)
		}
	}
	req.Action = types.WordPressActionAddComponent
	for _, slug := range []string{"https://host/a.zip", "archive.zip", "--force", "../plugin", "a/b", "-q", "foo;id", "a b"} {
		req.TargetSlug = slug
		before := len(r.commands)
		if _, err = p.RunWordPress(context.Background(), req); err == nil || len(r.commands) != before {
			t.Fatalf("accepted %q", slug)
		}
	}
}

func TestLaravelCacheBeforeMigrations(t *testing.T) {
	r := &scriptedPHPAppRunner{fail: "artisan route:cache"}
	p, spec := newPHPApplicationTestProvisioner(t, r, nil)
	spec.RepositoryRef = strings.Repeat("a", 40)
	req := types.DeployPHPReleaseReq{CacheLaravelRoutes: true, Application: spec, Deployment: types.PHPDeployment{ID: 25, SubscriptionID: spec.SubscriptionID, ApplicationID: spec.ApplicationID, RequestedRevision: spec.RepositoryRef}, MigrationBackupID: 25}
	if _, err := p.DeployPHPRelease(context.Background(), req); err == nil {
		t.Fatal("cache command without permission")
	}
	req.Application.Policy.Permissions.ComposerCodeExecution = true
	req.Environment = []types.PHPEnvironmentPayload{{Name: "APP_ROUTES_CACHE", Value: "somewhere"}}
	if _, err := p.DeployPHPRelease(context.Background(), req); err == nil {
		t.Fatal("custom cache override accepted")
	}
	req.Environment = []types.PHPEnvironmentPayload{{Name: "APP_KEY", Secret: "secret-value"}}
	_, err := p.DeployPHPRelease(context.Background(), req)
	if err == nil || !strings.Contains(err.Error(), "route cache failed") || strings.Contains(err.Error(), "secret-value") {
		t.Fatalf("cache gate returned %v", err)
	}
	calls := strings.Join(r.calls, "\n")
	if strings.Contains(calls, "secret-value") || strings.Contains(calls, "artisan migrate") || strings.Contains(calls, "reload nginx") || !strings.Contains(calls, "artisan route:cache --no-interaction") || !strings.Contains(calls, "--uid=clientabc") {
		t.Fatal("failed route cache changed database, exposed secret or activated candidate")
	}
}

func TestStagingProtectsTargetConfiguration(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source, target := filepath.Join(base, "source"), filepath.Join(base, "target")
	for _, root := range []string{source, target} {
		if err := os.MkdirAll(root, 0750); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"wp-config.php", ".env", ".env.local", "index.php"} {
			if err := os.WriteFile(filepath.Join(root, name), []byte(root), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := validateStagingWordPress(source, target, types.RunStagingOperationReq{}); err == nil {
		t.Fatal("generic WordPress copy bypassed pairing")
	}
	if err := copySelectedTree(source, target, skipStagingFile); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"wp-config.php", ".env", ".env.local", "index.php"} {
		got, err := os.ReadFile(filepath.Join(target, name))
		want := target
		if name == "index.php" {
			want = source
		}
		if err != nil || string(got) != want {
			t.Fatalf("unexpected %s contents", name)
		}
	}
}

func TestWordPressStagingRewritesSerializedDataAndVerifiesBothURLs(t *testing.T) {
	source, target := t.TempDir(), t.TempDir()
	req := types.RunStagingOperationReq{
		Username: "nps123", SourceDomain: "shop.test", TargetDomain: "preview.test",
		Databases: []types.StagingDatabaseCopy{{SourceName: "shop", TargetName: "preview"}},
		WordPress: &types.StagingWordPressPair{
			Source: types.StagingWordPressSite{Database: "shop", PHPVersion: "8.4", TLS: true},
			Target: types.StagingWordPressSite{Database: "preview", PHPVersion: "8.5"},
		},
	}
	for root, db := range map[string]string{source: "shop", target: "preview"} {
		config := renderWordPressConfig(types.WordPressCredentials{DatabaseName: db}, make([]string, 8))
		for name, body := range map[string]string{"wp-config.php": config, "wp-load.php": "<?php"} {
			if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := validateStagingWordPress(source, target, req); err != nil {
		t.Fatal(err)
	}
	r := &wordpressRunner{outputs: map[string][]byte{}}
	p := NewHostingToolkitProvisioner(HostingToolkitOptions{Runner: r})
	expectedURL := "https://shop.test"
	r.onRun = func(name string, args []string) {
		line := strings.Join(args, " ")
		if name != "runuser" || !strings.HasPrefix(line, "-u nps123 -- ") || !strings.Contains(line, "php8.5") || !strings.Contains(line, defaultWordPressCLI+" --path="+target+" --skip-plugins --skip-themes --no-color ") {
			t.Fatalf("wrong execution identity or runtime %s %s", name, line)
		}
		if strings.Contains(line, " search-replace ") {
			if !strings.HasSuffix(line, "search-replace https://shop.test http://preview.test --all-tables-with-prefix --skip-columns=guid --quiet") {
				t.Fatalf("unexpected rewrite: %s", line)
			}
			expectedURL = "http://preview.test"
		} else if strings.HasSuffix(line, "option get siteurl") || strings.HasSuffix(line, "option get home") {
			r.outputs[wordpressCommandKey(name, args)] = []byte(expectedURL + "\n")
		} else {
			t.Fatalf("unexpected command %s", line)
		}
	}
	if err := p.rewriteStagedWordPress(context.Background(), target, req); err != nil {
		t.Fatal(err)
	}
	if len(r.commands) != 5 || expectedURL != "http://preview.test" {
		t.Fatal("rewrite was not verified")
	}
	if err := p.rewriteStagedWordPress(context.Background(), target, req); err == nil || len(r.commands) != 6 {
		t.Fatal("source URL mismatch did not stop the rewrite")
	}
	req.Databases[0].TargetName = "other"
	if err := validateStagingWordPress(source, target, req); err == nil {
		t.Fatal("wrong database pairing accepted")
	}
}
