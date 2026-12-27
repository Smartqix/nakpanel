package web

import (
	"os"
	"regexp"
	"testing"
)

// Search jumps straight to website tools, so it must use the names and order of
// the website bar.
func TestCommandPaletteUsesTheWebsiteToolNames(t *testing.T) {
	script, err := os.ReadFile("static/command-palette.js")
	if err != nil {
		t.Fatal(err)
	}
	found := regexp.MustCompile(`\{ key: '([^']+)', aliases: \[[^\]]*\], label: '([^']+)'`).FindAllStringSubmatch(string(script), -1)
	var want [][2]string
	for _, group := range domainToolGroups {
		for _, tool := range group.Tools {
			if tool.Key != "overview" {
				want = append(want, [2]string{tool.Key, tool.Label})
			}
		}
	}
	if len(found) != len(want) {
		t.Fatalf("search lists %d website tools, the website bar has %d", len(found), len(want))
	}
	for i, tool := range want {
		if found[i][1] != tool[0] || found[i][2] != tool[1] {
			t.Errorf("search tool %d is %q %q, want %q %q", i, found[i][1], found[i][2], tool[0], tool[1])
		}
	}
}
