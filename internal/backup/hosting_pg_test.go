package backup

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"github.com/nakroteck/nakpanel/internal/hostpg"
	"testing"
)

func TestHostingPostgreSQLArchiveCoverage(t *testing.T) {
	key := testKey(t)
	target := hostpg.Target{DatabaseID: 51, Name: "client_web", Principal: "client_user"}
	role := pgEntry(target) + ".role"
	dump := pgEntry(target) + ".dump"
	b64 := func(n int) string { return base64.StdEncoding.EncodeToString(make([]byte, n)) }
	verifier := "SCRAM-SHA-256$4096:" + b64(16) + "$" + b64(32) + ":" + b64(32)
	for _, tc := range []struct {
		name    string
		entries []string
		ok      bool
	}{
		{"complete", []string{role, dump}, true},
		{"missing role", []string{dump}, false},
		{"missing both", nil, false},
		{"missing dump", []string{role}, false},
		{"unlisted", []string{role, dump, HostingPGPrefix + "52.dump"}, false},
		{"duplicate", []string{role, dump, role}, false},
		{"invalid dump", []string{role, dump}, false},
		{"invalid role", []string{role, dump}, false},
		{"foreign path", []string{role, dump, HostingPGPrefix + "../rogue"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var b bytes.Buffer
			w, err := NewArchiveWriter(&b, key)
			if err != nil {
				t.Fatal(err)
			}
			m, _ := json.Marshal(Manifest{FormatVersion: 1, HostingPG: []hostpg.Target{target}})
			if err = w.AddBytes(ManifestName, m, 0600); err != nil {
				t.Fatal(err)
			}
			for _, name := range tc.entries {
				data := "PGDMP" + string(make([]byte, 50))
				if name == role {
					data = verifier
				}
				if tc.name == "invalid role" && name == role || tc.name == "invalid dump" && name == dump {
					data = "invalid"
				}
				if err = w.AddBytes(name, []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if err = w.Close(); err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(b.Bytes(), []byte(verifier)) {
				t.Error("credential visible in archive")
			}
			if err = CheckArchiveIntegrity(&b, key); (err == nil) != tc.ok {
				t.Fatalf("valid=%v error=%v", tc.ok, err)
			}
		})
	}
}

func TestHostingOwnerCannotBeReassignedDuringRecovery(t *testing.T) {
	for _, identity := range []SystemIdentity{
		{Groups: []SystemGroup{{Name: "nphostpg"}}},
		{Users: []SystemUser{{Name: "nphostpg"}}},
		{Users: []SystemUser{{Name: "nps1", Groups: []string{"nphostpg"}}}},
	} {
		if _, err := applySystemIdentity(t.Context(), identity, t.Logf); err == nil {
			t.Fatal("accepted hosting service identity")
		}
	}
}
