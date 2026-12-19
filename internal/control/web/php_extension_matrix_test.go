package web

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/types"
)

func TestExtensionComparisonAndRepairScope(t *testing.T) {
	rt := types.PHPRuntimeCapability{Version: "8.4", CLIAvailable: true, Extensions: []string{"CURL"}, MissingExtensions: []string{"SimpleXML", "dom", "mysqli", "xml", "made-up"}}
	missingCLI := types.PHPRuntimeCapability{Version: "8.5", MissingExtensions: types.HostingPHPExtensions()}
	rows := phpExtensionRows([]types.PHPRuntimeCapability{rt, missingCLI}, "CLI")
	for _, row := range rows {
		if row.States[1] != "Unknown" || row.Name == "curl" && row.States[0] != "Loaded" || row.Name == "dom" && row.States[0] != "Missing" {
			t.Fatalf("bad comparison: %+v", row)
		}
	}
	if !slices.Equal(phpExtensionRepairPackages(rt), []string{"php8.4-mysql", "php8.4-xml"}) || len(phpExtensionRepairPackages(missingCLI)) != 0 {
		t.Fatal("unsafe or duplicate package guidance")
	}
	var html bytes.Buffer
	if err := phpRuntimeInventoryContent(types.RuntimeCapabilities{PHPRuntimes: []types.PHPRuntimeCapability{rt, missingCLI}}).Render(t.Context(), &html); err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"Compare required extensions", "/tools-settings/services#service-php-8.4", "php8.4-xml", "Unknown"} {
		if !strings.Contains(html.String(), part) {
			t.Errorf("missing %s", part)
		}
	}
	rt.Version = "8.7"
	if len(phpExtensionRepairPackages(rt)) != 0 {
		t.Fatal("unqualified candidate was recommended")
	}
}

func TestFPMOnlyFailureIsVisibleInSharedExtensionSummary(t *testing.T) {
	rt := types.PHPRuntimeCapability{Version: "8.6", CLIAvailable: true, Extensions: types.HostingPHPExtensions(), FPMAvailable: true, FPMExtensions: []string{"curl"}, MissingFPMExtensions: []string{"intl"}}
	var body bytes.Buffer
	if err := phpExtensionSummary(rt).Render(t.Context(), &body); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body.String(), "FPM missing intl") || strings.Contains(body.String(), "0 missing required") || apcuAction(rt) != "" {
		t.Fatal(body.String())
	}
	if !slices.Equal(phpExtensionRepairPackages(rt), []string{"php8.6-intl"}) {
		t.Fatal("missing FPM package guidance")
	}
}
