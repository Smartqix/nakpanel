package nativeapp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

var (
	npmDependency = regexp.MustCompile(`^(@[a-zA-Z0-9_-]+/)?[a-zA-Z0-9_-][a-zA-Z0-9._-]*$`)
	pythonPin     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*==[A-Za-z0-9][A-Za-z0-9+_.-]*$`)
)

// DependencyReview reports archive metadata only. Nothing is extracted to
// disk, evaluated, installed or fetched. Manifest contents are never echoed.
func DependencyReview(runtime Runtime, files map[string][]byte) string {
	prefix := fmt.Sprintf("ZIP checked. %d files, including %s. ", len(files), EntryPoint(runtime))
	if runtime == Python {
		return prefix + pythonReview(files)
	}
	data, ok := files["package.json"]
	if !ok {
		return prefix + "No package.json found. Use built-in modules or include all required modules in the ZIP."
	}
	var manifest struct {
		Dependencies map[string]string
		Scripts      map[string]string
	}
	if len(data) > 128<<10 || !bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) || json.Unmarshal(data, &manifest) != nil || len(manifest.Dependencies) > 128 {
		return prefix + "Cannot review package.json. Use a JSON object up to 128 KiB with up to 128 direct dependencies."
	}
	names := make([]string, 0, len(manifest.Dependencies))
	for name := range manifest.Dependencies {
		if len(name) > 100 || !npmDependency.MatchString(name) {
			return prefix + "Unsupported dependency name. Check package.json before deploying."
		}
		names = append(names, name)
	}
	sort.Strings(names)
	missing := []string{}
	for _, name := range names {
		dir := "node_modules/" + name + "/"
		if len(files[dir+"package.json"]) == 0 && len(files[dir+"index.js"]) == 0 {
			missing = append(missing, name)
		}
	}
	report := fmt.Sprintf("%d direct dependencies declared. ", len(names))
	if len(missing) > 0 {
		report += fmt.Sprintf("No package metadata or index.js found for %d. Bundle locally before upload. ", len(missing))
	}
	if len(names) > 0 && len(files["package-lock.json"]) == 0 {
		report += "Include a reviewed package-lock.json for reproducible builds. "
	}
	if len(manifest.Scripts) > 0 {
		report += "Build locally. Package scripts are never run. "
	}
	return prefix + report + "Check imports and transitive dependencies locally."
}

func pythonReview(files map[string][]byte) string {
	data, ok := files["requirements.txt"]
	if !ok {
		return "No requirements.txt found. Use the standard library or bundle reviewed pure Python modules."
	}
	if len(data) > 64<<10 || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return "Cannot review requirements.txt. Use UTF-8 text up to 64 KiB."
	}
	pins, other := 0, 0
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if pythonPin.MatchString(line) {
			pins++
		} else {
			other++
		}
	}
	return fmt.Sprintf("requirements.txt contains %d exact pins and %d other entries. Bundle reviewed pure Python modules locally and configure imports for isolated mode. Nakpanel does not run pip.", pins, other)
}
