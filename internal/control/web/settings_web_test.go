package web

import (
	"bytes"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/webstatistics"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestPHPSettingsExposeProblemsBeforeExpandingRuntime(t *testing.T) {
	inventory := types.RuntimeCapabilities{
		PHPVersions: []string{"8.3", "8.4"},
		PHPRuntimes: []types.PHPRuntimeCapability{
			{Version: "8.3", Ready: true},
			{Version: "8.4", Ready: true},
			{Version: "8.5", MissingExtensions: []string{"intl"}, ValidationErrors: []string{"Failed pool validation"}},
		},
	}
	var body bytes.Buffer
	if err := phpRuntimeInventory(WorkspaceView{PHPRuntimeInventory: &inventory}).Render(t.Context(), &body); err != nil {
		t.Fatal(err)
	}
	html := body.String()
	if strings.Count(html, `<details class="np-php-runtime `) != 3 || !strings.Contains(html, "2 ready") {
		t.Fatalf("expected separate checks for all versions, with only the ready versions counted: %s", html)
	}
	_, row, ok := strings.Cut(html, "PHP 8.5")
	summary, checks, closed := strings.Cut(row, "</summary>")
	if !ok || !closed || !strings.Contains(summary, "Missing extensions") || !strings.Contains(summary, "unavailable") || !strings.Contains(checks, "Failed pool validation") {
		t.Fatalf("missing extension count or failed check: %s", row)
	}
}

func TestDNSSettingsPreventApplyingAnOutdatedPreview(t *testing.T) {
	run := &types.DNSSyncRun{ID: 8, Status: "preview", Scope: "all", PreviewToken: "preview-token", ExpectedStateRevision: 3}
	view := WorkspaceView{DNSSettings: types.DNSTemplateView{
		Template: types.DNSTemplateRevision{ID: 1, OptimisticRevision: 3}, Preview: run,
	}}
	render := func() string {
		t.Helper()
		var body bytes.Buffer
		if err := dnsSettingsFocus(view).Render(t.Context(), &body); err != nil {
			t.Fatal(err)
		}
		return body.String()
	}
	const apply = `action="/tools-settings/dns/sync/8/apply"`
	if html := render(); !strings.Contains(html, apply) || !strings.Contains(html, "APPLY DNS TEMPLATE") || !strings.Contains(html, `value="preview-token"`) {
		t.Fatal("current preview lacks its guarded action")
	}
	view.DNSSettings.Template.OptimisticRevision++
	if html := render(); strings.Contains(html, apply) || strings.Contains(html, "preview-token") || !strings.Contains(html, "out of date") {
		t.Fatal("stale preview still actionable or missing recovery message")
	}
}

func TestStatisticsSettingsSeparateEngineAndSavedSchedule(t *testing.T) {
	settings := webstatistics.Settings{
		Enabled: true, RetentionDays: 30, ScheduleHour: 2,
		Engine: types.WebStatisticsStatus{Available: true, Version: "1.10"},
	}
	render := func() string {
		t.Helper()
		var body bytes.Buffer
		if err := statisticsSettings(settings, WorkspaceView{}).Render(t.Context(), &body); err != nil {
			t.Fatal(err)
		}
		return body.String()
	}
	html := render()
	for _, want := range []string{"GoAccess available", "GoAccess version", "1.10", "Daily at 02:00 UTC", "30 days", `name="schedule_hour"`, "00:00", "23:00", `name="anonymize_ip"`} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q in Web Statistics", want)
		}
	}
	if strings.Count(html, "<option ") != 24 {
		t.Fatal("expected only the 24 valid UTC hours")
	}
	settings.Enabled = false
	settings.Engine = types.WebStatisticsStatus{}
	if html := render(); !strings.Contains(html, "GoAccess unavailable") || !strings.Contains(html, "Disabled") || strings.Contains(html, "Daily at") {
		t.Fatal("unavailable engine and disabled generation need distinct states")
	}
}
