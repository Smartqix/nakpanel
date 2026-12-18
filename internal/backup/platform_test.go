package backup

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func platformFixture(version string) PlatformProvenance {
	p := PlatformProvenance{OSID: "ubuntu", VersionID: version, Codename: "resolute", Architecture: "amd64", Profile: "ubuntu-26.04-sury", InternalPHPVersion: "8.5", HostingPHPVersions: []string{"8.3", "8.4", "8.5"}, RequiredPHPVersions: []string{"8.3"}, PHPInventoryComplete: true, PostgresServerVersion: "18.0", PostgresDumpVersion: "18.0", PostgresRestoreVersion: "18.0", MariaDBServerVersion: "11.8.3", MariaDBDumpVersion: "11.8.3", MariaDBClientVersion: "11.8.3", StalwartVersion: "0.15.4"}
	if version == "24.04" {
		p.Codename = "noble"
		p.Profile = "ubuntu-24.04"
		p.InternalPHPVersion = "8.3"
	}
	return p
}
func TestPlatformManifestRoundTripAndLegacy(t *testing.T) {
	key := testKey(t)
	for _, p := range []*PlatformProvenance{nil, ptrPlatform(platformFixture("26.04"))} {
		m := Manifest{FormatVersion: 1, Platform: p}
		data, _ := json.Marshal(m)
		var buf bytes.Buffer
		w, err := NewArchiveWriter(&buf, key)
		if err != nil {
			t.Fatal(err)
		}
		if err = w.AddBytes(ManifestName, data, 0600); err != nil {
			t.Fatal(err)
		}
		if err = w.Close(); err != nil {
			t.Fatal(err)
		}
		got, err := ReadManifest(bytes.NewReader(buf.Bytes()), key)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.Platform, p) {
			t.Fatalf("platform=%+v want %+v", got.Platform, p)
		}
	}
}
func ptrPlatform(p PlatformProvenance) *PlatformProvenance { return &p }
func TestRestoreCompatibility(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mode   RestoreMode
		source *PlatformProvenance
		target PlatformProvenance
		mail   bool
		want   string
	}{
		{"same release", "", ptrPlatform(platformFixture("26.04")), platformFixture("26.04"), true, ""},
		{"missing provenance", RestoreSamePlatform, nil, platformFixture("26.04"), true, "provenance"},
		{"retired source", RestoreSamePlatform, ptrPlatform(platformFixture("24.04")), platformFixture("26.04"), false, "OS"},
		{"retired target", RestoreSamePlatform, ptrPlatform(platformFixture("26.04")), platformFixture("24.04"), false, "OS"},
		{"retired forward mode", RestoreForwardMigration, ptrPlatform(platformFixture("26.04")), platformFixture("26.04"), false, "mode"},
		{"bad mode", RestoreMode("anything"), ptrPlatform(platformFixture("26.04")), platformFixture("26.04"), false, "mode"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckRestoreCompatibility(Manifest{Platform: tc.source, IncludeMailData: tc.mail}, tc.target, tc.mode)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err=%v want %s", err, tc.want)
			}
		})
	}
}
func TestRestoreCompatibilityRejectsUnavailableRequirements(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*PlatformProvenance, *PlatformProvenance)
		want   string
	}{
		{"foreign OS", func(s, t *PlatformProvenance) { t.OSID = "debian" }, "OS"},
		{"foreign arch", func(s, t *PlatformProvenance) { t.Architecture = "arm64" }, "architecture"},
		{"missing php83", func(s, t *PlatformProvenance) { t.HostingPHPVersions = []string{"8.5"} }, "PHP 8.3"},
		{"missing php84", func(s, t *PlatformProvenance) {
			s.RequiredPHPVersions = []string{"8.4"}
			t.HostingPHPVersions = []string{"8.3", "8.5"}
		}, "PHP 8.4"},
		{"missing inventory", func(s, t *PlatformProvenance) { s.PHPInventoryComplete = false }, "inventory"},
		{"postgres backwards", func(s, t *PlatformProvenance) { t.PostgresServerVersion = "15.9" }, "PostgreSQL"},
		{"old pg restore", func(s, t *PlatformProvenance) { t.PostgresRestoreVersion = "15.9" }, "pg_restore"},
		{"dump newer than target", func(s, t *PlatformProvenance) { s.PostgresDumpVersion = "19.1" }, "PostgreSQL"},
		{"mariadb backwards", func(s, t *PlatformProvenance) { t.MariaDBServerVersion = "10.6.1" }, "MariaDB"},
		{"old maria client", func(s, t *PlatformProvenance) { t.MariaDBClientVersion = "10.5.1" }, "client"},
		{"unknown dump", func(s, t *PlatformProvenance) { s.MariaDBDumpVersion = "" }, "provenance"},
		{"mail mismatch", func(s, t *PlatformProvenance) { t.StalwartVersion = "0.16.0" }, "Stalwart"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, tgt := platformFixture("26.04"), platformFixture("26.04")
			tc.mutate(&s, &tgt)
			err := CheckRestoreCompatibility(Manifest{Platform: &s, IncludeMailData: true}, tgt, RestoreSamePlatform)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err=%v want %q", err, tc.want)
			}
		})
	}
}
func TestRestoreNeverOverwritesTargetPlatform(t *testing.T) {
	for _, name := range []string{"files/etc/nakpanel/platform.json", "files/etc/nakpanel/./platform.json"} {
		// This entry would fail as an unprivileged user or modify the host if extracted.
		if err := extractTreeEntry(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0600, Size: 3}, strings.NewReader("bad")); err != nil {
			t.Fatal(err)
		}
	}
}
func TestRunRestoreCompatibilityBeforeMutation(t *testing.T) {
	oldUID := restoreEffectiveUID
	restoreEffectiveUID = func() int { return 0 }
	t.Cleanup(func() { restoreEffectiveUID = oldUID })
	for _, tc := range []struct {
		name, want string
		mutate     func(*PlatformProvenance)
	}{
		{"foreign architecture", "architecture", func(p *PlatformProvenance) { p.Architecture = "arm64" }},
		{"foreign OS", "OS", func(p *PlatformProvenance) { p.OSID = "debian" }},
		{"missing source PHP", "PHP 8.3", func(p *PlatformProvenance) { p.HostingPHPVersions = []string{"8.5"} }},
		{"older database", "PostgreSQL", func(p *PlatformProvenance) { p.PostgresServerVersion = "15.1" }},
		{"incompatible mail", "Stalwart", func(p *PlatformProvenance) { p.StalwartVersion = "0.16.0" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := testKey(t)
			s, tgt := platformFixture("26.04"), platformFixture("26.04")
			tc.mutate(&tgt)
			var buf bytes.Buffer
			w, _ := NewArchiveWriter(&buf, key)
			data, _ := json.Marshal(Manifest{FormatVersion: 1, Platform: &s, IncludeMailData: true})
			_ = w.AddBytes(ManifestName, data, 0600)
			_ = w.Close()
			calls := t.TempDir()
			for _, name := range []string{"systemctl", "runuser", "mariadb", "dropdb", "createdb"} {
				if err := os.WriteFile(filepath.Join(calls, name), []byte("#!/bin/sh\necho mutation >> \"$MUTATION_LOG\"\n"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("PATH", calls)
			t.Setenv("MUTATION_LOG", filepath.Join(calls, "mutations"))
			opens := 0
			_, err := RunRestore(context.Background(), RestoreOptions{Key: key, OpenArchive: func() (io.ReadCloser, error) { opens++; return io.NopCloser(bytes.NewReader(buf.Bytes())), nil }, TargetPlatform: &tgt, Mode: RestoreSamePlatform, ReadyPHPVersions: func(context.Context) ([]string, error) { return tgt.HostingPHPVersions, nil }, RegenerateTargetConfiguration: func(context.Context) error { t.Fatal("regeneration before compatibility"); return nil }})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err=%v want %s", err, tc.want)
			}
			if opens != 1 {
				t.Fatalf("extraction opened before preflight: %d", opens)
			}
			if _, err := os.Stat(filepath.Join(calls, "mutations")); !os.IsNotExist(err) {
				t.Fatal("stop/drop/query mutation occurred")
			}
		})
	}
}

func TestForwardRestoreSkipsSourceNativeConfiguration(t *testing.T) {
	for _, name := range []string{"files/etc/nakpanel/platform.json", "files/etc/roundcube/config.inc.php", "files/etc/nginx/sites-enabled/mail.conf", "files/etc/nginx/sites-available/example.conf", "files/etc/systemd/system/nakpanel-proftpd.service", "files/etc/systemd/system/multi-user.target.wants/nakpanel-proftpd.service"} {
		if !preserveTargetNativeEntry(name, RestoreForwardMigration) {
			t.Fatalf("would replace target-native entry %s", name)
		}
	}
	if preserveTargetNativeEntry("files/home/tenant/index.php", RestoreForwardMigration) {
		t.Fatal("tenant tree skipped")
	}
	if preserveTargetNativeEntry("files/etc/nginx/sites-available/example.conf", RestoreSamePlatform) {
		t.Fatal("changed legacy restoration")
	}
}

func TestCompatibilityRejectsIncompleteForwardProfile(t *testing.T) {
	s, tgt := platformFixture("26.04"), platformFixture("26.04")
	tgt.Profile = "unknown"
	if err := CheckRestoreCompatibility(Manifest{Platform: &s}, tgt, RestoreSamePlatform); err == nil {
		t.Fatal("unknown profile accepted")
	}
}
func TestCheckArchiveIntegrityDetectsTruncatedTailBeforeRestore(t *testing.T) {
	key := testKey(t)
	var buf bytes.Buffer
	w, _ := NewArchiveWriter(&buf, key)
	_ = w.AddBytes(ManifestName, []byte(`{"format_version":1}`), 0600)
	_ = w.Close()
	if err := CheckArchiveIntegrity(bytes.NewReader(buf.Bytes()), key); err != nil {
		t.Fatal(err)
	}
	if err := CheckArchiveIntegrity(bytes.NewReader(buf.Bytes()[:buf.Len()-5]), key); err == nil {
		t.Fatal("truncated archive accepted")
	}
}

func TestForwardAgentEnvKeepsNativeSelectorAndSourceSettings(t *testing.T) {
	source := []byte("# recovered settings\nNAKPANEL_INTERNAL_PHP_VERSION=8.3\nNAKPANEL_FTPS_PUBLIC_ADDRESS=192.0.2.1\n")
	got, err := forwardAgentEnvironment(source, "8.5")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), "=8.3") || !strings.Contains(string(got), "NAKPANEL_INTERNAL_PHP_VERSION=8.5\n") || !strings.Contains(string(got), "NAKPANEL_FTPS_PUBLIC_ADDRESS=192.0.2.1\n") {
		t.Fatalf("wrong recovered env %s", got)
	}
}

func TestRunRestoreRequiresAuthoritativeReadyPHPBeforeMutation(t *testing.T) {
	old := restoreEffectiveUID
	restoreEffectiveUID = func() int { return 0 }
	t.Cleanup(func() { restoreEffectiveUID = old })
	for _, name := range []string{"stray-binary", "profile-disallowed", "missing-extension", "isolated-fpm-not-ready"} {
		t.Run(name, func(t *testing.T) {
			key := testKey(t)
			source, target := platformFixture("26.04"), platformFixture("26.04")
			source.RequiredPHPVersions = []string{"8.4"}
			target.HostingPHPVersions = []string{"8.4", "8.5"}
			var buf bytes.Buffer
			w, _ := NewArchiveWriter(&buf, key)
			data, _ := json.Marshal(Manifest{FormatVersion: 1, Platform: &source})
			_ = w.AddBytes(ManifestName, data, 0600)
			_ = w.Close()
			calls := t.TempDir()
			for _, binary := range []string{"systemctl", "mariadb", "runuser", "dropdb"} {
				if err := os.WriteFile(filepath.Join(calls, binary), []byte("#!/bin/sh\necho mutation >> \"$MUTATION_LOG\"\n"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("PATH", calls)
			t.Setenv("MUTATION_LOG", filepath.Join(calls, "mutations"))
			opens := 0
			_, err := RunRestore(context.Background(), RestoreOptions{Key: key, OpenArchive: func() (io.ReadCloser, error) { opens++; return io.NopCloser(bytes.NewReader(buf.Bytes())), nil }, TargetPlatform: &target, Mode: RestoreSamePlatform, ReadyPHPVersions: func(context.Context) ([]string, error) { return []string{"8.5"}, nil }, RegenerateTargetConfiguration: func(context.Context) error { t.Fatal("mutated before readiness"); return nil }})
			if err == nil || !strings.Contains(err.Error(), "PHP 8.4") {
				t.Fatalf("err=%v", err)
			}
			if opens != 1 {
				t.Fatalf("extraction opened %d times", opens)
			}
			if _, err := os.Stat(filepath.Join(calls, "mutations")); !os.IsNotExist(err) {
				t.Fatal("service/database command ran")
			}
		})
	}
}

func TestRestoreCompatibilitySuryProfileIsExplicit(t *testing.T) {
	source, target := platformFixture("26.04"), platformFixture("26.04")
	if err := CheckRestoreCompatibility(Manifest{Platform: &source}, target, RestoreSamePlatform); err != nil {
		t.Fatal(err)
	}
	target.Profile = "ubuntu-26.04-native"
	target.HostingPHPVersions = []string{"8.5"}
	if err := CheckRestoreCompatibility(Manifest{Platform: &source}, target, RestoreSamePlatform); err == nil {
		t.Fatal("provider change accepted as same-platform recovery")
	}
}

func TestRestoreRejectsRetiredUbuntuEvenForSamePlatform(t *testing.T) {
	s, target := platformFixture("24.04"), platformFixture("24.04")
	if err := CheckRestoreCompatibility(Manifest{Platform: &s}, target, RestoreSamePlatform); err == nil {
		t.Fatal("retired same-platform Ubuntu 24.04 restore accepted")
	}
}

func TestRestoreKeepsDatabaseManagerPairedWithTarget(t *testing.T) {
	for _, path := range DatabaseManagerLocalPaths() {
		if !preserveTargetNativeEntry("files"+path, RestoreSamePlatform) {
			t.Fatalf("overwrote host-local %s", path)
		}
	}
	for _, path := range []string{"files/etc/nakpanel/secret-keys.json", "files/etc/systemd/system/multi-user.target.wants/nakpanel-valkey@12.service"} {
		if preserveTargetNativeEntry(path, RestoreSamePlatform) {
			t.Fatalf("lost %s", path)
		}
	}
}
