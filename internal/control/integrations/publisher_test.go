package integrations

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPublisherCatalog(t *testing.T) {
	now := time.Now()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	save := func(name string, b []byte) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	trust := save("public.pem", pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	archive := func(name string) []byte {
		var buf bytes.Buffer
		z := zip.NewWriter(&buf)
		for _, file := range []string{"README.md", name} {
			w, err := z.Create(file)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = w.Write([]byte("sample")); err != nil {
				t.Fatal(err)
			}
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	publish := func(id string, content []byte) {
		save(id+".zip", content)
		data, err := json.Marshal(map[string]any{
			"schema": "nakpanel.extensions.v1", "publisher": "Example vendor", "expires": now.Add(time.Hour),
			"packages": []any{map[string]string{"id": id, "name": "Reports", "version": "1.0.1", "description": "Usage reports",
				"requires": "Python", "sha256": fmt.Sprintf("%x", sha256.Sum256(content))}},
		})
		if err != nil {
			t.Fatal(err)
		}
		save("catalog.json", data)
		save("catalog.sig", ed25519.Sign(key, data))
	}
	data := archive("reports.py")
	publish("partner-reports", data)
	feed, err := VerifyCatalog(dir, trust, now)
	if err != nil || len(feed.Packages) != 1 || feed.Publisher != "Example vendor" || !bytes.Equal(feed.Packages[0].Archive(), data) {
		t.Fatalf("result %+v error %v", feed, err)
	}
	reject := func(at time.Time) {
		t.Helper()
		if f, err := VerifyCatalog(dir, trust, at); err == nil || len(f.Packages) > 0 {
			t.Fatal("invalid feed served")
		}
	}
	reject(now.Add(2 * time.Hour))
	save("catalog.sig", make([]byte, 64))
	reject(now)
	publish("partner-reports", data)
	save("partner-reports.zip", archive("changed.py"))
	reject(now)
	publish("monitor", data)
	reject(now)
	for _, name := range []string{"../outside", "/absolute", "readme.md", "C:/windows", "a\\b"} {
		publish("partner-reports", archive(name))
		reject(now)
	}
	publish("partner-reports", data)
	path := filepath.Join(dir, "partner-reports.zip")
	if err := os.Rename(path, path+".copy"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path+".copy", path); err != nil {
		t.Fatal(err)
	}
	reject(now)
}
