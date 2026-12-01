package web

import (
	"bytes"
	"context"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestDatabasePasswordToolsDoNotCreateSecondDialogFooter(t *testing.T) {
	var output bytes.Buffer
	if err := databasePasswordInput().Render(context.Background(), &output); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output.String(), `class="np-dialog-actions"`) {
		t.Fatal("password tools must not become a sticky primary action footer")
	}
	for _, label := range []string{"Show password", "Copy password", "Generate password"} {
		if !strings.Contains(output.String(), label) {
			t.Errorf("missing password control %s", label)
		}
	}
}

func TestTemplateIconsExistInBundledSprite(t *testing.T) {
	f, err := os.Open("static/icons.svg")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	ids := map[string]bool{}
	decoder := xml.NewDecoder(f)
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if element, ok := token.(xml.StartElement); ok && element.Name.Local == "symbol" {
			var id, viewBox string
			for _, attr := range element.Attr {
				if attr.Name.Local == "id" {
					id = attr.Value
					ids[id] = true
				}
				if attr.Name.Local == "viewBox" {
					viewBox = attr.Value
				}
			}
			if viewBox != "0 0 24 24" {
				t.Errorf("symbol %q viewBox = %q, want 0 0 24 24", id, viewBox)
			}
		}
	}
	for _, required := range []string{"lock", "panel-left-close", "panel-left-open", "briefcase", "log-out"} {
		if !ids[required] {
			t.Errorf("icons.svg missing required #%s symbol", required)
		}
	}
	rawSprite, err := os.ReadFile("static/icons.svg")
	if err != nil {
		t.Fatal(err)
	}
	if regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b`).Match(rawSprite) {
		t.Errorf("static/icons.svg must use stroke=\"currentColor\" with zero hardcoded hex colors")
	}
	references := regexp.MustCompile(`@icon\("([a-z0-9-]+)"\)`)
	files, err := filepath.Glob("*.templ")
	if err != nil {
		t.Fatal(err)
	}
	missing := map[string]bool{}
	for _, file := range files {
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range references.FindAllSubmatch(source, -1) {
			name := string(match[1])
			if !ids[name] {
				missing[name] = true
			}
		}
	}
	jsFiles, err := filepath.Glob("static/*.js")
	if err != nil {
		t.Fatal(err)
	}
	jsRefs := regexp.MustCompile(`icons\.svg#([a-z0-9-]+)`)
	for _, file := range jsFiles {
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range jsRefs.FindAllSubmatch(source, -1) {
			name := string(match[1])
			if !ids[name] {
				missing[name] = true
			}
		}
	}
	for name := range missing {
		t.Errorf("icon %s is missing from the embedded SVG sprite", strings.TrimSpace(name))
	}
}
