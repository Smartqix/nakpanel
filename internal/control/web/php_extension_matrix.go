package web

import (
	"slices"
	"strings"

	"github.com/nakroteck/nakpanel/internal/types"
)

type phpExtensionRow struct {
	Name   string
	States []string
}

// Only show "Missing" for an explicitly probed requirement. If the CLI
// could not be interrogated we cannot infer anything about its modules.
func phpExtensionRows(runtimes []types.PHPRuntimeCapability, sapi string) []phpExtensionRow {
	if len(runtimes) == 0 {
		return nil
	}
	var rows []phpExtensionRow
	for _, name := range types.HostingPHPExtensions() {
		row := phpExtensionRow{Name: name}
		match := func(s string) bool { return strings.EqualFold(s, name) }
		for _, runtime := range runtimes {
			loaded, missing, available := runtime.Extensions, runtime.MissingExtensions, runtime.CLIAvailable
			if sapi == "FPM" {
				loaded, missing, available = runtime.FPMExtensions, runtime.MissingFPMExtensions, runtime.FPMAvailable
			}
			state := "Unknown"
			switch {
			case !available || len(loaded) == 0:
			case slices.ContainsFunc(missing, match):
				state = "Missing"
			case slices.ContainsFunc(loaded, match):
				state = "Loaded"
			}
			row.States = append(row.States, state)
		}
		rows = append(rows, row)
	}
	return rows
}

func phpExtensionRepairPackages(runtime types.PHPRuntimeCapability) []string {
	if !manageablePHPVersion(runtime.Version) {
		return nil
	}
	var packages []string
	missing := []string{}
	if runtime.CLIAvailable && len(runtime.Extensions) > 0 {
		missing = append(missing, runtime.MissingExtensions...)
	}
	if runtime.FPMAvailable && len(runtime.FPMExtensions) > 0 {
		missing = append(missing, runtime.MissingFPMExtensions...)
	}
	for _, name := range missing {
		var suffix string
		switch strings.ToLower(name) {
		case "mysqli":
			suffix = "mysql"
		case "dom", "simplexml", "xml":
			suffix = "xml"
		case "fileinfo", "exif":
			suffix = "common"
		case "zend opcache":
			if runtime.Version == "8.5" || runtime.Version == "8.6" {
				suffix = "cli"
			} else {
				suffix = "opcache"
			}
		case "openssl":
			suffix = "cli"
		case "bcmath", "curl", "gd", "imagick", "intl", "mbstring", "redis", "soap", "zip":
			suffix = strings.ToLower(name)
		default:
			continue
		}
		pkg := "php" + runtime.Version + "-" + suffix
		if !slices.Contains(packages, pkg) {
			packages = append(packages, pkg)
		}
	}
	slices.Sort(packages)
	return packages
}

func manageablePHPVersion(version string) bool {
	return slices.Contains([]string{"8.3", "8.4", "8.5", "8.6"}, version)
}
func apcuState(extensions []string) string {
	if len(extensions) == 0 {
		return "Unknown"
	}
	if slices.ContainsFunc(extensions, func(s string) bool { return strings.EqualFold(s, "apcu") }) {
		return "Loaded"
	}
	return "Not loaded"
}
func apcuAction(runtime types.PHPRuntimeCapability) string {
	if !runtime.Ready || !manageablePHPVersion(runtime.Version) || len(runtime.Extensions) == 0 || len(runtime.FPMExtensions) == 0 || apcuState(runtime.Extensions) != apcuState(runtime.FPMExtensions) {
		return ""
	}
	if apcuState(runtime.Extensions) == "Loaded" {
		return "disable_apcu"
	}
	return "enable_apcu"
}
func apcuButton(action, version string) string {
	if action == "enable_apcu" {
		return "Enable APCu for PHP " + version
	}
	return "Disable APCu for PHP " + version
}

func phpExtensionIssue(runtime types.PHPRuntimeCapability) string {
	var issues []string
	if runtime.CLIAvailable && len(runtime.Extensions) > 0 && len(runtime.MissingExtensions) > 0 {
		issues = append(issues, "CLI missing "+phpMissingExtensionList(runtime.MissingExtensions))
	}
	if len(runtime.MissingFPMExtensions) > 0 {
		issues = append(issues, "FPM missing "+phpMissingExtensionList(runtime.MissingFPMExtensions))
	}
	if len(issues) == 0 {
		return "Review runtime checks"
	}
	return strings.Join(issues, " · ")
}
