package web

import (
	"context"
	"slices"
	"strings"
)

// Each area of the panel has its own script. A template names the scripts its
// markup needs with useScripts, and the page then loads those and no others.
// The router loads what is missing before it shows the next page.

// shellScripts run on every page.
var shellScripts = []string{"interaction.js", "format.js", "morph.js", "forms.js", "navigation.js", "toast.js", "notifications.js", "operations.js", "command-palette.js", "app.js"}

type pageScriptsKey struct{}

func withPageScripts(ctx context.Context) context.Context {
	return context.WithValue(ctx, pageScriptsKey{}, &[]string{})
}

// useScripts records area scripts in the order they must run: name what a
// script depends on before the script itself.
func useScripts(ctx context.Context, names ...string) {
	used, ok := ctx.Value(pageScriptsKey{}).(*[]string)
	if !ok {
		return // Rendered on its own, into a page that already has the script.
	}
	for _, name := range names {
		if !slices.Contains(*used, name) {
			*used = append(*used, name)
		}
	}
}

func usedScripts(ctx context.Context) []string {
	used, ok := ctx.Value(pageScriptsKey{}).(*[]string)
	if !ok {
		return nil
	}
	return *used
}

func usedScriptURLs(ctx context.Context) string {
	var urls []string
	for _, name := range usedScripts(ctx) {
		urls = append(urls, AssetURL(name))
	}
	return strings.Join(urls, " ")
}
