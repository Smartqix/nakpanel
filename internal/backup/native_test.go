package backup

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/nativeapp"
)

func recoveryFixture() nativeapp.State {
	return nativeapp.State{SiteID: 22, Revision: 5, Domain: "app.example.test", Running: true,
		Owner:   nativeapp.Identity{SubscriptionID: 11, Username: "nps11", UID: 10011, GID: 10012},
		Current: nativeapp.Release{ID: 4, Runtime: nativeapp.Node}, Previous: nativeapp.Release{ID: 2, Runtime: nativeapp.Python}}
}

func TestNativeArchiveRecoveryInventory(t *testing.T) {
	state := recoveryFixture()
	unit := state.UnitName()
	units := []string{nativeUnitDir + unit + ".service", nativeUnitDir + unit + ".socket", socketWants + unit + ".socket"}
	for _, tc := range []string{"complete", "package", "package-corrupt", "package-incomplete", "package-wrong-owner", "wrong-owner", "missing-link", "wrong-link", "missing-previous", "unsafe-selection"} {
		t.Run(tc, func(t *testing.T) {
			key := make([]byte, 32)
			var archive bytes.Buffer
			w, err := NewArchiveWriter(&archive, key)
			if err != nil {
				t.Fatal(err)
			}
			manifest, _ := json.Marshal(Manifest{SystemdUnits: units})
			if err = w.AddBytes(ManifestName, manifest, 0600); err != nil {
				t.Fatal(err)
			}
			state := state
			files := []string{"4/app.mjs", "2/app.py"}
			if strings.HasPrefix(tc, "package") {
				var inv nativeapp.Inventory
				for _, name := range []string{"app.mjs", "lib/server.js"} {
					if err := inv.Add(name, []byte("#!")); err != nil {
						t.Fatal(err)
					}
				}
				state.Current.PackageSHA256 = inv.Sum()
				if tc != "package-incomplete" {
					files = append(files, "4/lib/server.js")
				}
			}
			selection, _ := json.Marshal(state)
			mode := int64(0600)
			if tc == "unsafe-selection" {
				mode = 0644
			}
			if err = w.AddBytes(TreePrefix+"var/lib/nakpanel-native/site-22.json", selection, mode); err != nil {
				t.Fatal(err)
			}
			for _, name := range files {
				if tc == "missing-previous" && strings.HasPrefix(name, "2/") {
					continue
				}
				h := tar.Header{Name: TreePrefix + "var/lib/nakpanel-native/releases/11/22/" + name, Typeflag: tar.TypeReg, Mode: 0640, Gid: state.Owner.GID, Size: 2}
				if tc == "wrong-owner" || tc == "package-wrong-owner" && name == "4/lib/server.js" {
					h.Gid++
				}
				if err = w.tw.WriteHeader(&h); err != nil {
					t.Fatal(err)
				}
				data := []byte("#!")
				if name == "4/lib/server.js" && tc == "package-corrupt" {
					data = []byte("#?")
				}
				if _, err = w.tw.Write(data); err != nil {
					t.Fatal(err)
				}
			}
			for i, p := range units {
				name := TreePrefix + strings.TrimPrefix(p, "/")
				if i < 2 {
					if err = w.AddBytes(name, []byte("[Unit]"), 0644); err != nil {
						t.Fatal(err)
					}
				} else if tc != "missing-link" {
					link := "../" + unit + ".socket"
					if tc == "wrong-link" {
						link = "../other.socket"
					}
					if err = w.tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeSymlink, Linkname: link, Mode: 0777}); err != nil {
						t.Fatal(err)
					}
				}
				if !preserveTargetNativeEntry(name, "") {
					t.Fatalf("raw unit extracted: %s", p)
				}
			}
			if err = w.Close(); err != nil {
				t.Fatal(err)
			}
			if err = CheckArchiveIntegrity(bytes.NewReader(archive.Bytes()), key); (err == nil) != (tc == "complete" || tc == "package") {
				t.Fatalf("integrity = %v", err)
			}
		})
	}
}

func TestNativeRecoveryHoldsRoutesUntilRevalidated(t *testing.T) {
	if !preserveTargetNativeEntry(TreePrefix+"etc/nakpanel/native-apps.enabled", "") {
		t.Fatal("host opt-in could be overwritten")
	}
	for _, suffix := range []string{".socket", ".service"} {
		if shouldStartRestoredInstanceUnit(recoveryFixture().UnitName() + suffix) {
			t.Fatal("archived unit would be started")
		}
	}
	for _, tc := range []struct {
		name                    string
		running, ready, pending bool
	}{
		{"enabled", true, true, true}, {"missing-runtime-or-marker", true, false, false}, {"stopped", false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := recoveryFixture()
			s.Running = tc.running
			s.RecoveryPending = true // An old, interrupted recovery cannot grant permission.
			data, _ := json.Marshal(s)
			h := &tar.Header{Name: TreePrefix + "var/lib/nakpanel-native/site-22.json", Typeflag: tar.TypeReg, Mode: 0600, Size: int64(len(data))}
			r, selection, err := prepareNativeEntry(h, bytes.NewReader(data), func(runtime nativeapp.Runtime) bool { return tc.ready && runtime == nativeapp.Node })
			if err != nil {
				t.Fatal(err)
			}
			var got nativeapp.State
			if err = json.NewDecoder(r).Decode(&got); err != nil {
				t.Fatal(err)
			}
			if got != *selection || got.Running || got.RecoveryPending != tc.pending || got.Current != s.Current || got.Previous != s.Previous || got.Revision != s.Revision {
				t.Fatalf("selection %+v", got)
			}
		})
	}
	for _, route := range []string{"proxy_pass http://unix:/run/nakpanel-native/nakpanel-native-11-22-4.sock:;", "proxy_pass http://unix:/run/nakpanel-native/nakpanel-native-11-22-9.sock:;", "return 503;", "fastcgi_pass unix:/run/php.sock;"} {
		raw := "location / { " + route + " }"
		h := &tar.Header{Name: TreePrefix + "etc/nginx/sites-available/app.example.test", Typeflag: tar.TypeReg, Size: int64(len(raw))}
		r, _, err := prepareNativeEntry(h, strings.NewReader(raw), nil)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(r)
		want := raw
		if strings.HasPrefix(route, "proxy_pass") {
			unit := strings.TrimSuffix(strings.TrimPrefix(route, "proxy_pass http://unix:/run/nakpanel-native/"), ".sock:;")
			want = "location / { " + nativeapp.HeldRoute(unit) + "\n }"
		}
		if err != nil || string(body) != want || h.Size != int64(len(body)) {
			t.Fatalf("route %q => %q (%v)", raw, body, err)
		}
	}
}
