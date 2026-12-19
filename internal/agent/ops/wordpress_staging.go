package ops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/nakroteck/nakpanel/internal/types"
)

// A target must keep its own database credentials, salts and environment.
func skipStagingFile(rel string) bool {
	name := strings.ToLower(filepath.Base(rel))
	return name == "wp-config.php" || name == ".env" || strings.HasPrefix(name, ".env.") || name == ".maintenance" || name == ".git"
}

func validateStagingWordPress(source, target string, req types.RunStagingOperationReq) error {
	var found int
	for _, root := range []string{source, target} {
		info, err := os.Lstat(filepath.Join(root, "wp-config.php"))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() {
			return errors.New("staging requires regular WordPress configurations")
		}
		found++
	}
	if found == 0 && req.WordPress == nil {
		return nil
	}
	if found != 2 || req.WordPress == nil || len(req.Databases) != 1 {
		return errors.New("WordPress staging requires two Toolkit installations and their paired databases")
	}
	pair := req.WordPress
	if pair.Source.Database != req.Databases[0].SourceName || pair.Target.Database != req.Databases[0].TargetName ||
		!phpVersionRE.MatchString(pair.Source.PHPVersion) || !phpVersionRE.MatchString(pair.Target.PHPVersion) ||
		!matchingWordPressInstall(source, pair.Source.Database) || !matchingWordPressInstall(target, pair.Target.Database) {
		return errors.New("staging database does not match a WordPress configuration")
	}
	for _, root := range []string{source, target} {
		data, err := readWordPressConfig(filepath.Join(root, "wp-config.php"))
		if err != nil || !strings.Contains(string(data), "$table_prefix = 'wp_';") || !strings.Contains(string(data), "define('DB_HOST', 'localhost');") ||
			strings.Contains(string(data), "MULTISITE") || strings.Contains(string(data), "WP_HOME") || strings.Contains(string(data), "WP_SITEURL") {
			return errors.New("WordPress staging requires standard single-site Toolkit configurations")
		}
	}
	return nil
}

func (p *HostingToolkitProvisioner) rewriteStagedWordPress(ctx context.Context, target string, req types.RunStagingOperationReq) error {
	if !matchingWordPressInstall(target, req.WordPress.Target.Database) {
		return errors.New("WordPress target database changed during staging")
	}
	runtime, err := resolvePHPRuntime(p.runtimeResolver, req.WordPress.Target.PHPVersion)
	if err != nil {
		return err
	}
	run := func(args ...string) (string, error) {
		binary, cli := runtime.CLICommand(defaultWordPressCLI, "--path="+target, "--skip-plugins", "--skip-themes", "--no-color")
		command := append([]string{"-u", req.Username, "--", binary}, cli...)
		out, err := p.runner.Run(ctx, "runuser", append(command, args...)...)
		if err != nil || len(out) > defaultWordPressOutputLimit {
			return "", errors.New("WordPress staging command failed")
		}
		return strings.TrimSpace(string(out)), nil
	}
	oldURL := wordpressInstallURL(types.WordPressSiteSpec{TLSActive: req.WordPress.Source.TLS, Domain: req.SourceDomain})
	newURL := wordpressInstallURL(types.WordPressSiteSpec{TLSActive: req.WordPress.Target.TLS, Domain: req.TargetDomain})
	checkURLs := func(want string) error {
		for _, key := range []string{"siteurl", "home"} {
			observed, err := run("option", "get", key)
			if err != nil || strings.TrimSuffix(observed, "/") != want {
				return errors.New("WordPress site address does not match the expected domain and protocol")
			}
		}
		return nil
	}
	if err := checkURLs(oldURL); err != nil {
		return err
	}
	if _, err := run("search-replace", oldURL, newURL, "--all-tables-with-prefix", "--skip-columns=guid", "--quiet"); err != nil {
		return err
	}

	return checkURLs(newURL)
}
