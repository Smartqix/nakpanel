package nativeapp

import (
	"strings"
	"testing"
)

func TestDependencyReviewBoundedAndAdvisory(t *testing.T) {
	files := map[string][]byte{
		"app.mjs": []byte("source-marker"), "node_modules/@org/name/index.js": []byte("module"),
		"package.json": []byte(`{"dependencies":{"@org/name":"5","other":"https://private.test/marker"},"scripts":{"install":"command-marker"}}`)}
	report := DependencyReview(Node, files)
	for _, part := range []string{"2 direct", "index.js found for 1", "package-lock.json", "never run"} {
		if !strings.Contains(report, part) {
			t.Errorf("missing %s in %s", part, report)
		}
	}
	if strings.Contains(report, "marker") {
		t.Fatal("manifest value echoed")
	}
	for _, data := range []string{"null", `{"dependencies":{"../escape":"latest"}}`, strings.Repeat("x", 130<<10)} {
		files["package.json"] = []byte(data)
		if strings.Contains(DependencyReview(Node, files), "direct dependencies declared") {
			t.Fatal("invalid manifest accepted")
		}
	}
	python := DependencyReview(Python, map[string][]byte{"app.py": []byte("source-marker"), "requirements.txt": []byte("# note\nalpha==1.0\n--index-url private-marker\nunpinned")})
	if !strings.Contains(python, "1 exact pins and 2 other entries") || strings.Contains(python, "marker") {
		t.Fatalf("unexpected Python review: %s", python)
	}
}
