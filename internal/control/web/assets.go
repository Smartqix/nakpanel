package web

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The settings*.css files are compiled into app.css and are not served.
//
//go:embed static/*.js static/app.css static/signin.css static/git.css static/domains.css static/mail.css static/backups.css static/operations.css static/*.svg static/fonts/* static/ace/*
var staticFiles embed.FS

// asset is one embedded file with the address browsers may keep forever.
type asset struct {
	name        string
	url         string
	contentType string
	body        []byte
	hash        string
	gzipped     func() []byte
}

var assets = loadAssets()

// AssetURL returns the content-addressed URL of an embedded file. The address
// changes when the file does, so browsers can cache it permanently.
func AssetURL(name string) string {
	item, ok := assets.byName[name]
	if !ok {
		panic("unknown asset " + name)
	}
	return item.url
}

// AssetBuild identifies the set of files this panel serves. A tab that was
// opened before an update reloads instead of mixing old and new scripts.
func AssetBuild() string { return assets.build }

type assetIndex struct {
	byName, byHashedName map[string]*asset
	build                string
}

func loadAssets() assetIndex {
	index := assetIndex{byName: map[string]*asset{}, byHashedName: map[string]*asset{}}
	var names []string
	err := fs.WalkDir(staticFiles, "static", func(name string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			names = append(names, strings.TrimPrefix(name, "static/"))
		}
		return err
	})
	if err != nil {
		panic(err)
	}
	// Leaf files come first so the styles and scripts that mention them can
	// carry their hashed addresses.
	var leaves, referencing []string
	for _, name := range names {
		if strings.HasPrefix(name, "fonts/") || strings.HasPrefix(name, "ace/") || strings.HasSuffix(name, ".svg") {
			leaves = append(leaves, name)
		} else {
			referencing = append(referencing, name)
		}
	}
	for _, name := range leaves {
		index.add(name, mustReadStatic("static/"+name))
	}
	replacements := make([]string, 0, 2*len(leaves))
	for _, name := range leaves {
		// Ace loads its own modes by plain name, so only its entry file moves.
		if strings.HasPrefix(name, "ace/") && name != "ace/ace.js" {
			continue
		}
		replacements = append(replacements, "/assets/"+name, index.byName[name].url)
	}
	replacer := strings.NewReplacer(replacements...)
	for _, name := range referencing {
		index.add(name, []byte(replacer.Replace(string(mustReadStatic("static/"+name)))))
	}
	urls := make([]string, 0, len(index.byName))
	for _, item := range index.byName {
		urls = append(urls, item.url)
	}
	slices.Sort(urls)
	sum := sha256.Sum256([]byte(strings.Join(urls, "\n")))
	index.build = hex.EncodeToString(sum[:6])
	return index
}

func (index assetIndex) add(name string, body []byte) {
	sum := sha256.Sum256(body)
	hash := hex.EncodeToString(sum[:6])
	extension := path.Ext(name)
	hashedName := strings.TrimSuffix(name, extension) + "." + hash + extension
	item := &asset{name: name, url: "/assets/" + hashedName, contentType: assetContentType(name), body: body, hash: hash}
	item.gzipped = sync.OnceValue(func() []byte { return gzipAsset(item) })
	index.byName[name] = item
	index.byHashedName[hashedName] = item
}

func assetContentType(name string) string {
	switch path.Ext(name) {
	case ".js":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".woff2":
		return "font/woff2"
	default:
		return "text/plain; charset=utf-8"
	}
}

// gzipAsset returns nil when compression does not help, as for fonts.
func gzipAsset(item *asset) []byte {
	if path.Ext(item.name) == ".woff2" {
		return nil
	}
	var out bytes.Buffer
	writer, err := gzip.NewWriterLevel(&out, gzip.BestCompression)
	if err != nil {
		return nil
	}
	if _, err = writer.Write(item.body); err != nil || writer.Close() != nil || out.Len() >= len(item.body) {
		return nil
	}
	return out.Bytes()
}

// StaticHandler serves the embedded files. Only these public files are
// compressed: pages carry a security token, and compressing a secret beside
// request-controlled text can reveal it.
func StaticHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		item, immutable := assets.byHashedName[name]
		if !immutable {
			item = assets.byName[name]
		}
		if item == nil {
			http.NotFound(w, r)
			return
		}
		header := w.Header()
		header.Set("Content-Type", item.contentType)
		header.Set("Vary", "Accept-Encoding")
		if immutable {
			header.Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			header.Set("Cache-Control", "no-cache")
		}
		body, tag := item.body, item.hash
		if acceptsGzip(r) {
			if compressed := item.gzipped(); compressed != nil {
				body, tag = compressed, item.hash+"-gz"
				header.Set("Content-Encoding", "gzip")
				header.Set("Content-Length", strconv.Itoa(len(body)))
				// A byte range of the compressed form is of no use to a browser.
				r.Header.Del("Range")
			}
		}
		header.Set("ETag", `"`+tag+`"`)
		http.ServeContent(w, r, path.Base(item.name), time.Time{}, bytes.NewReader(body))
	})
}

func acceptsGzip(r *http.Request) bool {
	for _, value := range r.Header.Values("Accept-Encoding") {
		for _, part := range strings.Split(value, ",") {
			coding, quality, _ := strings.Cut(strings.TrimSpace(part), ";")
			if !strings.EqualFold(strings.TrimSpace(coding), "gzip") {
				continue
			}
			level, found := strings.CutPrefix(strings.ReplaceAll(quality, " ", ""), "q=")
			weight, err := strconv.ParseFloat(level, 64)
			return !found || (err == nil && weight > 0)
		}
	}
	return false
}

func mustReadStatic(name string) []byte {
	data, err := staticFiles.ReadFile(name)
	if err != nil {
		panic(err)
	}
	return data
}
