package backup

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/nakroteck/nakpanel/internal/hostpg"
)

// Credentials stay in private entries of the authenticated stream, never in
// the preview manifest, audit metadata, command line or restore summary.
const HostingPGPrefix = "hosting-postgresql/"

func pgEntry(t hostpg.Target) string { return fmt.Sprintf("%s%d", HostingPGPrefix, t.DatabaseID) }

func validateTargets(targets []hostpg.Target) error {
	ids, names, roles := map[int64]bool{}, map[string]bool{}, map[string]bool{}
	for _, t := range targets {
		if t.Validate() != nil || ids[t.DatabaseID] || names[t.Name] || roles[t.Principal] {
			return errors.New("invalid or repeated hosting PostgreSQL identity")
		}
		ids[t.DatabaseID], names[t.Name], roles[t.Principal] = true, true, true
	}
	return nil
}

func WriteHostingPG(ctx context.Context, w *ArchiveWriter, dir string, targets []hostpg.Target) error {
	if err := validateTargets(targets); err != nil {
		return err
	}
	for _, t := range targets {
		v, err := hostpg.Verifier(ctx, t)
		if err != nil || !hostpg.ValidVerifier(v) {
			return errors.New("hosting PostgreSQL credential unavailable")
		}
		f, err := os.CreateTemp(dir, "hosting-pg-*")
		if err != nil {
			return err
		}
		dumpErr := hostpg.Dump(ctx, t, f)
		closeErr := f.Close()
		if err = errors.Join(dumpErr, closeErr); err != nil {
			return err
		}
		after, err := hostpg.Verifier(ctx, t)
		if err != nil || v != after {
			return errors.New("hosting PostgreSQL credential changed during backup")
		}
		if err = w.AddFileFrom(pgEntry(t)+".dump", f.Name()); err != nil {
			return err
		}
		if err = w.AddBytes(pgEntry(t)+".role", []byte(v), 0600); err != nil {
			return err
		}
		if err = os.Remove(f.Name()); err != nil {
			return err
		}
	}
	return nil
}

// Every promised principal must have exactly one dump and one role entry.
// Derive all file names from validated inventory, never from a tar path.
type pgExtract struct {
	paths    map[string]string
	secrets  map[string]string
	expected map[string]bool
}

func (x *pgExtract) read(h *tar.Header, r io.Reader, targets []hostpg.Target, dir string) error {
	if x.expected == nil {
		if err := validateTargets(targets); err != nil {
			return err
		}
		x.expected = map[string]bool{}
		x.paths = map[string]string{}
		x.secrets = map[string]string{}
		for _, t := range targets {
			x.expected[pgEntry(t)+".dump"] = true
			x.expected[pgEntry(t)+".role"] = true
		}
	}
	name := h.Name
	if !x.expected[name] || !h.FileInfo().Mode().IsRegular() || h.Mode&0077 != 0 || h.Size <= 0 {
		return errors.New("unexpected, duplicate or unsafe hosting PostgreSQL archive entry")
	}
	delete(x.expected, name)
	if strings.HasSuffix(name, ".role") {
		if h.Size > 512 {
			return errors.New("invalid hosting PostgreSQL role length")
		}
		b, err := io.ReadAll(io.LimitReader(r, 513))
		if err != nil || int64(len(b)) != h.Size || !hostpg.ValidVerifier(string(b)) {
			return errors.New("invalid hosting PostgreSQL credential")
		}
		x.secrets[name] = string(b)
		return nil
	}
	var magic [5]byte
	if _, err := io.ReadFull(r, magic[:]); err != nil || string(magic[:]) != "PGDMP" || h.Size < 32 {
		return errors.New("invalid hosting PostgreSQL custom dump")
	}
	if dir == "" {
		_, err := io.Copy(io.Discard, r)
		return err
	}
	path := filepath.Join(dir, "hostpg-"+filepath.Base(name))
	if err := writeFileFrom(io.MultiReader(strings.NewReader("PGDMP"), r), path, 0600); err != nil {
		return err
	}
	x.paths[name] = path
	return nil
}
func (x *pgExtract) complete(targets []hostpg.Target) error {
	if len(x.expected) > 0 || len(targets) != len(x.secrets) {
		return errors.New("incomplete hosting PostgreSQL backup")
	}
	return nil
}
func (x *pgExtract) restore(ctx context.Context, targets []hostpg.Target) error {
	if err := x.complete(targets); err != nil {
		return err
	}
	for _, t := range targets {
		f, err := os.Open(x.paths[pgEntry(t)+".dump"])
		if err != nil {
			return err
		}
		if err = hostpg.Ensure(ctx, t, x.secrets[pgEntry(t)+".role"]); err == nil {
			err = hostpg.Restore(ctx, t, f)
		}
		f.Close()
		if err != nil {
			return fmt.Errorf("restore hosting PostgreSQL database %d: %w", t.DatabaseID, err)
		}
	}
	return nil
}

// ObserveHostingPG shares the inventory and entry checks between scheduled
// remote readback and manual restore preflight.
func (c *ArchiveCoverage) ObserveHostingPG(h *tar.Header, r io.Reader, m Manifest) error {
	if !strings.HasPrefix(h.Name, HostingPGPrefix) {
		return nil
	}
	return c.hostingPG.read(h, r, m.HostingPG, "")
}
func CheckHostingPGTarget(ctx context.Context, m Manifest) error {
	if len(m.HostingPG) > 0 && !hostpg.Ready(ctx) {
		return errors.New("restore requires the separate customer PostgreSQL cluster before service shutdown")
	}
	return nil
}
