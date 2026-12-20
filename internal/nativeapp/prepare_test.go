package nativeapp

import (
	"bytes"
	"testing"
)

func TestPreparePackageIsolatedDependencies(t *testing.T) {
	for _, tc := range []struct {
		runtime Runtime
		dep     string
	}{{Node, "node_modules/@org/lib/index.js"}, {Python, "vendor/lib/__init__.py"}} {
		app := packageFixture(t, []string{EntryPoint(tc.runtime), "static/index.html"}, nil)
		dep := packageFixture(t, []string{tc.dep}, nil)
		combined, err := PreparePackage(tc.runtime, app, dep)
		if err != nil {
			t.Fatal(err)
		}
		files, err := Unpack(tc.runtime, combined)
		if err != nil || string(files[tc.dep]) != "sample" || len(files) != 3 {
			t.Fatalf("%v: %v", err, files)
		}
		duplicate, err := PreparePackage(tc.runtime, app, dep)
		if err != nil || !bytes.Equal(duplicate, combined) {
			t.Fatal("unstable merged package")
		}
		for _, bad := range []string{EntryPoint(tc.runtime), "node_modules/../app.mjs", "vendor/.env", "dependencies.json", "vendor/plugin.so", "node_modules/bin.exe"} {
			if _, err := PreparePackage(tc.runtime, app, packageFixture(t, []string{bad}, nil)); err == nil {
				t.Fatal("accepted " + bad)
			}
		}
		if _, err := PreparePackage(tc.runtime, combined, dep); err == nil {
			t.Fatal("overwrote existing dependency")
		}
	}
	app := packageFixture(t, []string{"app.mjs", "Node_Modules/existing.js"}, nil)
	for _, name := range []string{"node_modules/other.js", "vendor/module.py"} {
		if _, err := PreparePackage(Node, app, packageFixture(t, []string{name}, nil)); err == nil {
			t.Fatal("wrong namespace or case collision")
		}
	}
}
