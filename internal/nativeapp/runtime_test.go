package nativeapp

import (
	"archive/zip"
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// This opt-in proof launches only the fixed, reviewed test fixtures. It never
// installs software, writes systemd units or listens on a public interface.
func TestNativeRuntimeProof(t *testing.T) {
	t.Run("single-file", func(t *testing.T) { runtimeProof(t, false) })
	t.Run("package", func(t *testing.T) { runtimeProof(t, true) })
}
func runtimeProof(t *testing.T, packaged bool) {
	if os.Getenv("NAKPANEL_NATIVE_APP_PROOF") != "1" {
		t.Skip("set NAKPANEL_NATIVE_APP_PROOF=1 as an unprivileged user with node and python3")
	}
	if os.Geteuid() == 0 || os.Getuid() == 0 {
		t.Fatal("refusing to launch runtime fixtures as root")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	start := func(runtime Runtime, id int64) Plan {
		t.Helper()
		plan := planFor(t, runtime, id)
		plan.socket = shortSocket(t)
		listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: plan.socket, Net: "unix"})
		if err != nil {
			t.Fatal(err)
		}
		listener.SetUnlinkOnClose(false)
		defer listener.Close()
		if err := os.Chmod(plan.socket, 0600); err != nil {
			t.Fatal(err)
		}
		file, err := listener.File()
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		var cmd *exec.Cmd
		switch runtime {
		case Node:
			cmd = exec.CommandContext(ctx, "node", "./app.mjs")
		case Python:
			cmd = exec.CommandContext(ctx, "python3", "-I", "-B", "./app.py")
		default:
			t.Fatal("unknown runtime")
		}
		cmd.Dir = "testdata"
		if packaged {
			name := EntryPoint(runtime)
			fixture, err := os.ReadFile(filepath.Join("testdata", name))
			if err != nil {
				t.Fatal(err)
			}
			entry, module := "import './lib/server.mjs';", "lib/server.mjs"
			if runtime == Python {
				entry, module = "import sys,os\nsys.path.append(os.path.dirname(os.path.abspath(__file__)))\nimport lib.server", "lib/server.py"
			}
			raw := packageFixture(t, []string{name, module}, func(h *zip.FileHeader, b *[]byte) {
				if h.Name == name {
					*b = []byte(entry)
				} else {
					*b = fixture
				}
			})
			files, err := Unpack(runtime, raw)
			if err != nil {
				t.Fatal(err)
			}
			cmd.Dir = t.TempDir()
			for rel, data := range files {
				dest := filepath.Join(cmd.Dir, rel)
				if err = os.MkdirAll(filepath.Dir(dest), 0750); err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(dest, data, 0640); err != nil {
					t.Fatal(err)
				}
			}
		}
		cmd.ExtraFiles = []*os.File{file}
		cmd.Env = []string{"NAKPANEL_RELEASE_ID=" + strconv.FormatInt(id, 10), "PATH=/usr/bin:/bin"}
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		return plan
	}
	var slot Slot
	node := start(Node, 1)
	if err := slot.Activate(ctx, 0, node); err != nil {
		t.Fatal(err)
	}
	python := start(Python, 2)
	if err := slot.Activate(ctx, 1, python); err != nil {
		t.Fatal(err)
	}
	if err := slot.Rollback(ctx, 2); err != nil {
		t.Fatal(err)
	}
	active, revision := slot.Current()
	if active != node || revision != 3 {
		t.Fatal("rollback did not restore the Node release")
	}
}

// Explicit Ubuntu guest check. systemd-analyze parses unit files in a private
// temporary directory. No units are installed, enabled or started.
func TestNativeUnitVerification(t *testing.T) {
	if os.Getenv("NAKPANEL_NATIVE_UNIT_VERIFY") != "1" {
		t.Skip("set NAKPANEL_NATIVE_UNIT_VERIFY=1 on an Ubuntu 26.04 guest")
	}
	if os.Geteuid() == 0 || os.Getuid() == 0 {
		t.Fatal("run unit verification as an unprivileged user")
	}
	for _, runtime := range []Runtime{Node, Python} {
		plan := planFor(t, runtime, 1)
		socket, service, err := plan.Units()
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		pair := dir + "/" + plan.UnitName()
		if err := os.WriteFile(pair+".service", []byte(service), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(pair+".socket", []byte(socket), 0600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		cmd := exec.CommandContext(ctx, "/usr/bin/systemd-analyze", "verify", "--man=no", pair+".socket", pair+".service")
		cmd.Env = []string{"PATH=/usr/bin:/bin", "SYSTEMD_UNIT_PATH=" + dir + ":"}
		out, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			t.Fatalf("%s unit check: %v\n%s", runtime, err, out)
		}
	}
}
