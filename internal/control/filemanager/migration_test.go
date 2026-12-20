package filemanager

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/types"
	"os"
	"strings"
	"testing"
)

type migrationTestStore struct {
	fakeStore
	enabled bool
}

func (s *migrationTestStore) withMigrationTarget(_ context.Context, _ auth.SessionUser, _ Site, _ string, _ int64, stage func() error) error {
	if !s.enabled {
		return ErrForbidden
	}
	return stage()
}

type migrationTestAgent struct {
	fakeAgent
	req types.FileTransferImportReq
}

func (a *migrationTestAgent) ImportFileTransfer(_ context.Context, req types.FileTransferImportReq) (types.FileMutationResult, error) {
	a.req = req
	return types.FileMutationResult{}, nil
}
func TestMigrationTargetEnforcement(t *testing.T) {
	store := &migrationTestStore{fakeStore: fakeStore{site: Site{ID: 1, Username: "u", Domain: "a.test", SubscriptionID: 2, CustomerID: 3, Status: "active"}}}
	dir := t.TempDir()
	a := &migrationTestAgent{}
	m := NewManager(ManagerOptions{Store: store, Agent: a, TransferDir: dir, UploadMaxBytes: 32 << 20})
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte("fixture")))
	submit := func(role auth.Role, domain, hash string, want error) {
		t.Helper()
		err := m.StageMigration(t.Context(), auth.SessionUser{Role: role, ID: 1}, 1, domain, hash, strings.NewReader("fixture"))
		if !errors.Is(err, want) {
			t.Fatalf("want %v, got %v", want, err)
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
			t.Fatal("transfer token retained")
		}
	}
	submit(auth.RoleAdmin, "a.test", digest, ErrForbidden)
	store.enabled = true
	submit(auth.RoleClient, "a.test", digest, ErrForbidden)
	submit(auth.RoleReseller, "a.test", digest, ErrForbidden)
	submit(auth.RoleAdmin, "b.test", digest, ErrForbidden)
	submit(auth.RoleAdmin, "a.test", strings.Repeat("f", 64), ErrMigrationChecksum)
	if a.req.SiteID != 0 {
		t.Fatal("unauthorized import")
	}
	submit(auth.RoleAdmin, "a.test", digest, nil)
	if a.req.SiteID != 1 || a.req.Domain != "a.test" || a.req.Username != "u" || a.req.MigrationSHA256 != digest || a.req.Destination != "" || a.req.Overwrite || !uploadTokenRE.MatchString(a.req.TransferToken) {
		t.Fatal("invalid import parameters")
	}
}
