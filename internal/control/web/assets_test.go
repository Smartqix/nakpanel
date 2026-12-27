package web

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func getAsset(t *testing.T, address string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, strings.TrimPrefix(address, "/assets"), nil)
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	rec := httptest.NewRecorder()
	StaticHandler().ServeHTTP(rec, req)
	return rec
}

func TestAssetsAreCachedForeverOnlyAtTheirContentAddress(t *testing.T) {
	address := AssetURL("app.css")
	if address == "/assets/app.css" || !strings.HasPrefix(address, "/assets/app.") || !strings.HasSuffix(address, ".css") {
		t.Fatalf("asset address carries no content hash: %s", address)
	}
	hashed := getAsset(t, address, nil)
	if hashed.Code != http.StatusOK || hashed.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("hashed asset = %d, cache %q", hashed.Code, hashed.Header().Get("Cache-Control"))
	}
	plain := getAsset(t, "/assets/app.css", nil)
	if plain.Code != http.StatusOK || plain.Header().Get("Cache-Control") != "no-cache" || plain.Header().Get("ETag") == "" {
		t.Fatalf("plain asset = %d, cache %q, tag %q", plain.Code, plain.Header().Get("Cache-Control"), plain.Header().Get("ETag"))
	}
	if again := getAsset(t, "/assets/app.css", map[string]string{"If-None-Match": plain.Header().Get("ETag")}); again.Code != http.StatusNotModified {
		t.Fatalf("unchanged asset was sent again: %d", again.Code)
	}
	if stale := getAsset(t, "/assets/app.000000000000.css", nil); stale.Code != http.StatusNotFound {
		t.Fatalf("an unknown content hash returned %d; a browser would keep the wrong file", stale.Code)
	}
}

func TestAssetsAreCompressedOnRequestWithoutChangingTheirContent(t *testing.T) {
	address := AssetURL("app.js")
	plain := getAsset(t, address, nil)
	packed := getAsset(t, address, map[string]string{"Accept-Encoding": "br, gzip"})
	if plain.Header().Get("Content-Encoding") != "" || packed.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("encodings: plain %q, packed %q", plain.Header().Get("Content-Encoding"), packed.Header().Get("Content-Encoding"))
	}
	if packed.Body.Len() > plain.Body.Len()/2 {
		t.Errorf("compressed script is %d of %d bytes", packed.Body.Len(), plain.Body.Len())
	}
	reader, err := gzip.NewReader(packed.Body)
	if err != nil {
		t.Fatal(err)
	}
	unpacked, err := io.ReadAll(reader)
	if err != nil || string(unpacked) != plain.Body.String() {
		t.Fatalf("compressed script differs from the original: %v", err)
	}
	if packed.Header().Get("ETag") == plain.Header().Get("ETag") || packed.Header().Get("Vary") != "Accept-Encoding" {
		t.Error("caches could mix the compressed and plain forms")
	}
	if refused := getAsset(t, address, map[string]string{"Accept-Encoding": "gzip;q=0"}); refused.Header().Get("Content-Encoding") != "" {
		t.Error("gzip was sent to a client that refused it")
	}
	if font := getAsset(t, AssetURL("fonts/inter-latin.woff2"), map[string]string{"Accept-Encoding": "gzip"}); font.Header().Get("Content-Encoding") != "" {
		t.Error("the font is already compressed")
	}
}

func TestStylesAndScriptsUseContentAddressesForFontsAndIcons(t *testing.T) {
	css := getAsset(t, AssetURL("app.css"), nil).Body.String()
	if !strings.Contains(css, AssetURL("fonts/inter-latin.woff2")) || strings.Contains(css, "/assets/fonts/inter-latin.woff2") {
		t.Error("the stylesheet loads the font from an address browsers cannot keep")
	}
	if !strings.Contains(panelJS, `"/assets/icons.svg`) && !strings.Contains(panelJS, `'/assets/icons.svg`) {
		t.Fatal("no script loads an icon; this check needs a new example")
	}
	for _, name := range panelScripts() {
		if js := getAsset(t, AssetURL(name), nil).Body.String(); strings.Contains(js, "/assets/icons.svg") {
			t.Errorf("%s loads icons from an address browsers cannot keep", name)
		}
	}
}

// The first visit is a sign-in on an unknown connection, so its files have a
// budget: styles and script as sent, and the one font browsers preload.
func TestSignInStaysLight(t *testing.T) {
	sent := 0
	for _, name := range []string{"signin.css", "signin.js", "shell-init.js"} {
		response := getAsset(t, AssetURL(name), map[string]string{"Accept-Encoding": "gzip"})
		if response.Code != http.StatusOK {
			t.Fatalf("%s returned %d", name, response.Code)
		}
		sent += response.Body.Len()
	}
	if sent > 8<<10 {
		t.Errorf("sign-in styles and scripts are %d bytes compressed, budget 8192", sent)
	}
	if font := getAsset(t, AssetURL("fonts/inter-latin.woff2"), nil).Body.Len(); font > 80<<10 {
		t.Errorf("preloaded font is %d bytes, budget 81920", font)
	}
}
