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
func phpExtensionRows(runtimes []types.PHPRuntimeCapability) []phpExtensionRow {
	if len(runtimes) == 0 {
		return nil
	}
	var rows []phpExtensionRow
	for _, name := range types.HostingPHPExtensions() {
		row := phpExtensionRow{Name: name}
		match := func(s string) bool { return strings.EqualFold(s, name) }
		for _, runtime := range runtimes {
			state := "Unknown"
			switch {
			case !runtime.CLIAvailable || len(runtime.Extensions) == 0:
			case slices.ContainsFunc(runtime.MissingExtensions, match):
				state = "Missing"
			case slices.ContainsFunc(runtime.Extensions, match):
				state = "Loaded"
			}
			row.States = append(row.States, state)
		}
		rows = append(rows, row)
	}
	return rows
}

func phpExtensionRepairPackages(runtime types.PHPRuntimeCapability) []string {
	if !runtime.CLIAvailable || len(runtime.Extensions) == 0 || !slices.Contains([]string{"8.3", "8.4", "8.5"}, runtime.Version) {
		return nil
	}
	var packages []string
	for _, name := range runtime.MissingExtensions {
		var suffix string
		switch strings.ToLower(name) {
		case "mysqli":
			suffix = "mysql"
		case "dom", "simplexml", "xml":
			suffix = "xml"
		case "fileinfo", "exif":
			suffix = "common"
		case "zend opcache":
			if runtime.Version == "8.5" {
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
