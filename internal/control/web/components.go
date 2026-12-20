package web

import (
	"slices"
	"strings"

	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/version"
)

type componentCheck struct{ ID, Name, Version, Dependency, State, Action, URL, Guidance string }

func componentChecks(data dashboard.Data, v WorkspaceView) []componentCheck {
	c := data.Capabilities
	var rows []componentCheck
	add := func(id, name, ver, dep string, ok bool, action, url, hint string) {
		state := "unavailable"
		if ok && (data.CapabilityLoadError == "" || id == "database-manager") {
			state = "ready"
			hint = ""
		} else if data.CapabilityLoadError != "" && id != "database-manager" {
			state = "unknown"
			hint = "Runtime checks did not finish. Check the agent and run the checks again."
		}
		rows = append(rows, componentCheck{id, name, ver, dep, state, action, url, hint})
	}
	add("database-manager", "phpMyAdmin", "", "PHP 8.5 · private database bridge", v.ManagerReady, "Databases", "/databases", "Check the bridge key and both database manager services. For a new installation, run deploy/install/database-manager-install.sh --yes from the verified release as root, configure the bridge and restart Nakpanel.")
	add("waf", "ModSecurity + OWASP CRS", "", "Optional · nginx request inspection", c.WAFAvailable, "Hosting controls", "/tools-settings/hosting-controls#filter", "Install libnginx-mod-http-modsecurity and modsecurity-crs on Ubuntu 26.04, check nginx configuration and reload before granting access.")
	add("nodejs", "Node.js", "", "Optional · native HTTP applications", c.NodeAvailable, "Hosting controls", "/tools-settings/hosting-controls", "Check /usr/bin/node and the opt-in native application service. Use deploy/install/enable-native-apps.sh on the server, then verify plan permissions and resources.")
	add("python", "Python", "", "Optional · native HTTP applications", c.PythonAvailable, "Hosting controls", "/tools-settings/hosting-controls", "Check /usr/bin/python3 and the opt-in native application service. Verify the Python permission and resource limits.")
	add("postgresql", "Hosted PostgreSQL", "18", "Isolated local cluster · port 5447", c.PostgreSQLAvailable, "Service plans", "/service-plans", "Install the optional customer cluster with deploy/install/hosting-postgresql.sh --yes from the signed bundle. Verify nakpanel-hostpg.service before granting plan access.")
	add("valkey", "Native Valkey", "", "Subscription service and socket", c.ValkeyAvailable, "Service plans", "/service-plans", "Verify the native Valkey installation and subscription service template before enabling cache access.")
	add("composer", "Composer", c.ComposerVersion, "Managed PHP releases", c.ComposerAvailable, "PHP runtimes", "/tools-settings/php", "Check the trusted Composer installation and PHP CLI.")
	add("wp-cli", "WP-CLI", c.WPCLIVersion, "WordPress management", c.WPCLIAvailable, "PHP runtimes", "/tools-settings/php", "Verify WP-CLI and the internal PHP runtime before installing WordPress.")
	add("acme", "ACME", "", "Certificate issuance", c.ACMEAvailable, "Certificates", "/certificates", "Verify ACME configuration and the certificate client before requesting SSL.")
	add("goaccess", "GoAccess", c.GoAccessVersion, "Web statistics", c.GoAccessAvailable, "Statistics", "/tools-settings/web-statistics", "Verify the GoAccess package before enabling traffic reports.")
	versions := []string{"8.3", "8.4", "8.5"}
	for _, runtime := range c.PHPRuntimes {
		if runtime.Version == "8.6" {
			versions = append(versions, "8.6")
			break
		}
	}
	for _, php := range versions {
		ver := ""
		if v.ServerPulse != nil {
			for _, h := range v.ServerPulse.PHPHandlers {
				if h.Version == php && v.ServerPulseFresh {
					ver = h.FullVersion
				}
			}
		}
		hint := "Inspect validation results for CLI, FPM and required extensions."
		ready := slices.Contains(c.PHPVersions, php)
		for _, runtime := range c.PHPRuntimes {
			if runtime.Version == php {
				ready = ready && runtime.Ready
				if missing := slices.Concat(runtime.MissingExtensions, runtime.MissingFPMExtensions); len(missing) > 0 {
					hint = "Missing extensions include " + strings.Join(missing, ", ") + "."
				}
			}
		}
		add("runtime-"+php, "PHP "+php, ver, "CLI · FPM · extensions", ready, "Inspect PHP", "/tools-settings/php", hint)
	}
	if v.ServerPulse != nil {
		for _, svc := range v.ServerPulse.Services {
			if strings.HasPrefix(svc.ID, "php-") {
				continue
			}
			state, hint, ver := svc.ActiveState, "", ""
			if svc.ID == "panel" {
				ver = version.String()
				if base, commit, ok := strings.Cut(ver, "+"); ok && len(commit) > 12 {
					ver = base + "+" + commit[:12]
				}
			}
			switch {
			case !v.ServerPulseFresh || svc.LastError != "":
				state = "unknown"
				hint = "Refresh the service inventory before taking action."
			case !svc.Available:
				state = "unavailable"
				hint = "Check whether this service is installed on this host."
			case svc.Result != "" && svc.Result != "success":
				state = "failed"
				hint = "Review the last service result and logs before restarting the service."
			case state != "active":
				hint = "Review service status and logs before starting or restarting the service."
			}
			rows = append(rows, componentCheck{"unit-" + svc.ID, svc.DisplayName, ver, "System service", state, "Inspect service", "/tools-settings/services#service-" + svc.ID, hint})
		}
	}
	// Keep the original order within each group, with checks needing attention first.
	slices.SortStableFunc(rows, func(a, b componentCheck) int {
		okA, okB := a.State == "ready" || a.State == "active", b.State == "ready" || b.State == "active"
		if okA == okB {
			return 0
		}
		if okA {
			return 1
		}
		return -1
	})
	return rows
}
