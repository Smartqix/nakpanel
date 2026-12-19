package nativeapp

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/nakroteck/nakpanel/internal/types"
)

func packageFixture(t *testing.T, names []string, options func(*zip.FileHeader, *[]byte)) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, name := range names {
		hdr := zip.FileHeader{Name: name, Method: zip.Deflate}
		data := []byte("sample")
		if name[len(name)-1] == '/' {
			data = nil
		}
		if options != nil {
			options(&hdr, &data)
		}
		f, err := w.CreateHeader(&hdr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestNativePackageLocalDependencies(t *testing.T) {
	for _, runtime := range []Runtime{Node, Python} {
		releases := []string{EntryPoint(runtime), "lib/", "lib/module.py", "lib/server.mjs", "static/site.css", "node_modules/@org/pkg/index.js"}
		raw := packageFixture(t, releases, nil)
		files, err := Unpack(runtime, raw)
		if err != nil || len(files) != 5 {
			t.Fatal(runtime, err)
		}
		var a, b Inventory
		for name, data := range files {
			if err = a.Add(name, data); err != nil {
				t.Fatal(err)
			}
		}
		for _, name := range releases {
			if data, ok := files[name]; ok {
				if err = b.Add(name, data); err != nil {
					t.Fatal(err)
				}
			}
		}
		r := Release{ID: 1, Runtime: runtime, PackageSHA256: a.Sum()}
		if !b.Match(r) || b.Match(Release{Runtime: runtime}) {
			t.Fatal("inventory mismatch")
		}
		if err = b.Add(EntryPoint(runtime), nil); err == nil {
			t.Fatal("duplicate entry")
		}
		if err = b.Add("other.txt", nil); err != nil || b.Match(r) {
			t.Fatal("extra entry")
		}
	}
}

func TestNativePackageRejectsUnsafeInput(t *testing.T) {
	reject := func(raw []byte) {
		t.Helper()
		if _, err := Unpack(Node, raw); !errors.Is(err, ErrPackage) {
			t.Error("invalid ZIP accepted")
		}
	}
	reject([]byte("bad"))
	reject(make([]byte, types.MaxNativeArchive+1))
	reject(packageFixture(t, []string{"app.py"}, nil))
	for _, bad := range []string{"app.mjs", "App.Mjs", "app.mjs/file.js", "lib/../escape.js", "/app.js", "lib//module.js", "lib/./file.js", "lib\\path.js", ".env", "lib/.secret.py", "__pycache__/temp.py", "lib/invalid.node", "bad.sh"} {
		t.Run(bad, func(t *testing.T) { reject(packageFixture(t, []string{"app.mjs", bad}, nil)) })
	}
	reject(packageFixture(t, []string{"app.mjs", "lib.js", "lib.js/"}, nil))
	reject(packageFixture(t, []string{"app.mjs", "lib/a.js", "Lib/b.js"}, nil))
	for _, content := range [][]byte{nil, []byte("  "), {0xff}, {0}, bytes.Repeat([]byte("a"), types.MaxNativeSource+1)} {
		reject(packageFixture(t, []string{"app.mjs"}, func(_ *zip.FileHeader, d *[]byte) { *d = content }))
	}
	for _, mode := range []os.FileMode{os.ModeSymlink, os.ModeNamedPipe, os.ModeDevice} {
		reject(packageFixture(t, []string{"app.mjs"}, func(h *zip.FileHeader, _ *[]byte) { h.SetMode(mode | 0777) }))
	}
	reject(packageFixture(t, []string{"app.mjs"}, func(h *zip.FileHeader, _ *[]byte) { h.Flags |= 1 }))
	reject(packageFixture(t, []string{"app.mjs", "1.js", "2.js", "3.js", "4.js"}, func(h *zip.FileHeader, d *[]byte) {
		if h.Name != "app.mjs" {
			*d = bytes.Repeat([]byte("a"), MaxPackageFileBytes)
		}
	}))
	files := []string{"app.mjs"}
	for i := 0; i < MaxPackageFiles; i++ {
		files = append(files, fmt.Sprintf("%d.js", i))
	}
	reject(packageFixture(t, files, nil))
}

func TestNativeCommandRequiresOneDeploymentSource(t *testing.T) {
	raw := packageFixture(t, []string{"app.py"}, nil)
	for _, c := range []types.NativeCommand{
		{Action: "deploy", Runtime: "python", Archive: raw, Source: "print(1)"},
		{Action: "deploy", Runtime: "python", Archive: make([]byte, types.MaxNativeArchive+1)},
		{Action: "start", Archive: raw},
		{Action: "deploy", Runtime: "ruby", Archive: raw},
	} {
		if c.Validate() == nil {
			t.Fatal("unexpected command accepted")
		}
	}
}
