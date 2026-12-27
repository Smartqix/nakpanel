package web

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
)

func readTemplates(t *testing.T) map[string]string {
	t.Helper()
	paths, err := filepath.Glob("*.templ")
	if err != nil || len(paths) == 0 {
		t.Fatalf("templates: %v %v", paths, err)
	}
	templates := map[string]string{}
	for _, path := range paths {
		source, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		templates[path] = string(source)
	}
	return templates
}

func TestEveryScriptIsLoadedByThePagesThatNeedIt(t *testing.T) {
	used := map[string]bool{}
	for _, name := range shellScripts {
		used[name] = true
	}
	call := regexp.MustCompile(`useScripts\(ctx, ([^)]*)\)|AssetURL\(("[^"]+\.js")\)`)
	name := regexp.MustCompile(`"([^"]+)"`)
	for path, source := range readTemplates(t) {
		for _, match := range call.FindAllStringSubmatch(source, -1) {
			for _, quoted := range name.FindAllStringSubmatch(match[1]+match[2], -1) {
				used[quoted[1]] = true
				if !slices.Contains(panelScripts(), quoted[1]) {
					t.Errorf("%s asks for %s, which does not exist", path, quoted[1])
				}
			}
		}
	}
	for _, script := range panelScripts() {
		if !used[script] {
			t.Errorf("no page loads %s", script)
		}
	}
}

func TestPagesLoadOnlyTheirOwnScripts(t *testing.T) {
	admin := auth.SessionUser{Role: auth.RoleAdmin}
	render := func(view WorkspaceView, fragment bool) string {
		t.Helper()
		view.ProviderView = true
		page := RoutedDashboardPage("Panel", admin, dashboard.Data{}, DashboardActions{}, view)
		if fragment {
			page = RoutedFragment("Panel", admin, dashboard.Data{}, DashboardActions{}, view)
		}
		var body bytes.Buffer
		if err := page.Render(context.Background(), &body); err != nil {
			t.Fatal(err)
		}
		return body.String()
	}
	list := `<template data-np-shell="scripts" data-src="` + AssetURL("lists.js") + `">`
	if body := render(WorkspaceView{Route: "customers"}, true); !strings.Contains(body, list) {
		t.Errorf("the customer list does not name its script for the router")
	}
	body := render(WorkspaceView{Route: "customers"}, false)
	for name, want := range map[string]bool{"app.js": true, "lists.js": true, "files.js": false, "server.js": false, "dns.js": false} {
		if got := strings.Count(body, AssetURL(name)); (got == 1) != want || got > 1 {
			t.Errorf("customer list names %s %d times", name, got)
		}
	}
	if core, area := strings.Index(body, AssetURL("app.js")), strings.Index(body, AssetURL("lists.js")); core > area {
		t.Error("an area script runs before the core it needs")
	}
	if !strings.Contains(body, `data-np-build="`+AssetBuild()+`"`) || !strings.Contains(render(WorkspaceView{Route: "customers"}, true), `data-build="`+AssetBuild()+`"`) {
		t.Error("a tab cannot tell that the panel was updated")
	}
}

// Budgets keep one area from growing back into a file every page pays for.
// Raise one only after looking for code to split or remove. Sizes are as sent.
func TestFilesStayWithinTheirSizeBudget(t *testing.T) {
	sent := func(names ...string) (total int) {
		for _, name := range names {
			total += getAsset(t, AssetURL(name), map[string]string{"Accept-Encoding": "gzip"}).Body.Len()
		}
		return total
	}
	if size := sent(shellScripts...); size > 76<<10 {
		t.Errorf("scripts on every page are %d bytes, budget %d", size, 76<<10)
	}
	for _, name := range panelScripts() {
		if size := sent(name); size > 19<<10 {
			t.Errorf("%s is %d bytes, budget %d", name, size, 19<<10)
		}
	}
	if size := sent("app.css", "git.css", "domains.css", "mail.css", "backups.css", "operations.css"); size > 60<<10 {
		t.Errorf("panel styles are %d bytes, budget %d", size, 60<<10)
	}
	for path, source := range readTemplates(t) {
		if lines := strings.Count(source, "\n"); lines > 1100 {
			t.Errorf("%s has %d lines; split it by area", path, lines)
		}
	}
}
