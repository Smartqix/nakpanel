package web

import (
	"io/fs"
	"strings"
)

// Source text of the shared styles and of every panel script, for contract tests.
var (
	appCSS  = mustReadStatic("static/app.css")
	panelJS = readScripts()
)

// panelScripts lists the panel's own scripts, without the code editor's.
func panelScripts() []string {
	names, err := fs.Glob(staticFiles, "static/*.js")
	if err != nil {
		panic(err)
	}
	for i, name := range names {
		names[i] = strings.TrimPrefix(name, "static/")
	}
	return names
}

func readScripts() string {
	var source strings.Builder
	for _, name := range panelScripts() {
		source.Write(mustReadStatic("static/" + name))
	}
	return source.String()
}

// iconRef is the address templates use for one symbol of the icon sprite.
func iconRef(name string) string { return AssetURL("icons.svg") + "#" + name }
