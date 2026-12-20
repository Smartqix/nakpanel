package integrations

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode"
)

const (
	publisherKey = "/etc/nakpanel/extension-publisher.pem"
	publisherDir = "/etc/nakpanel/extensions"
	maxMetadata  = 32 << 10
	maxArchive   = 2 << 20
)

type PublisherCatalog struct {
	Publisher   string
	Expires     time.Time
	Packages    []Package
	Unavailable bool
	Paused      bool
}

type catalogIndex struct {
	Schema    string    `json:"schema"`
	Publisher string    `json:"publisher"`
	Expires   time.Time `json:"expires"`
	Entries   []struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		Version     string `json:"version"`
		Description string `json:"description"`
		Requires    string `json:"requires"`
		Digest      string `json:"sha256"`
	} `json:"packages"`
}

var (
	packageID      = regexp.MustCompile(`^partner-[a-z0-9][a-z0-9-]{1,42}$`)
	packageVersion = regexp.MustCompile(`^[0-9]{1,5}\.[0-9]{1,5}\.[0-9]{1,5}$`)
)

// ExternalCatalog is optional. The installer never enrolls a key, and a
// publisher cannot provide or replace the operator's out-of-band trust anchor.
func ExternalCatalog() PublisherCatalog {
	switch preference(integrationState, "publisher", "active") {
	case "paused":
		return PublisherCatalog{Paused: true}
	case "active":
	default:
		return PublisherCatalog{Unavailable: true}
	}
	if _, err := os.Lstat(publisherKey); errors.Is(err, fs.ErrNotExist) {
		return PublisherCatalog{}
	}
	c, err := VerifyCatalog(publisherDir, publisherKey, time.Now())
	if err != nil {
		return PublisherCatalog{Unavailable: true}
	}
	return c
}

// VerifyCatalog is also used by the off-host review tool. Read and verify the
// exact bytes served to the administrator. Never extract an extension here.
func VerifyCatalog(dir, keyFile string, now time.Time) (PublisherCatalog, error) {
	var empty PublisherCatalog
	file, err := os.Open(keyFile)
	if err != nil {
		return empty, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 4097))
	if err != nil || len(data) > 4096 {
		return empty, errors.New("cannot read publisher key")
	}
	block, rest := pem.Decode(data)
	if block == nil || block.Type != "PUBLIC KEY" || len(bytes.TrimSpace(rest)) != 0 {
		return empty, errors.New("expected one public key")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	key, ok := parsed.(ed25519.PublicKey)
	if err != nil || !ok {
		return empty, errors.New("expected an Ed25519 public key")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return empty, err
	}
	defer root.Close()
	index, err := readPublisherFile(root, "catalog.json", maxMetadata)
	if err != nil {
		return empty, err
	}
	sig, err := readPublisherFile(root, "catalog.sig", ed25519.SignatureSize)
	if err != nil || !ed25519.Verify(key, index, sig) {
		return empty, errors.New("publisher signature failed")
	}
	return inspectCatalog(root, index, now)
}

func readPublisherFile(root *os.Root, name string, max int64) ([]byte, error) {
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > max {
		return nil, fmt.Errorf("missing, unsafe or oversized file %s", name)
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil || int64(len(data)) != info.Size() {
		return nil, errors.New("publisher file changed during read")
	}
	return data, nil
}

func validLabel(v string, n int) bool {
	return v != "" && len(v) <= n && strings.TrimSpace(v) == v &&
		!strings.ContainsAny(v, "<>") && !strings.ContainsFunc(v, func(r rune) bool { return !unicode.IsPrint(r) })
}

func inspectCatalog(root *os.Root, data []byte, now time.Time) (PublisherCatalog, error) {
	var idx catalogIndex
	var empty PublisherCatalog
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&idx) != nil || dec.Decode(new(any)) != io.EOF || idx.Schema != "nakpanel.extensions.v1" ||
		!validLabel(idx.Publisher, 64) || !idx.Expires.After(now) || idx.Expires.After(now.Add(90*24*time.Hour)) ||
		len(idx.Entries) == 0 || len(idx.Entries) > 8 {
		return empty, errors.New("catalog format or expiry is invalid")
	}
	out := PublisherCatalog{Publisher: idx.Publisher, Expires: idx.Expires}
	seen := map[string]bool{}
	for _, entry := range idx.Entries {
		if seen[entry.ID] || !packageID.MatchString(entry.ID) || !packageVersion.MatchString(entry.Version) ||
			!validLabel(entry.Name, 64) || !validLabel(entry.Description, 240) || !validLabel(entry.Requires, 180) {
			return empty, errors.New("invalid or duplicate package metadata")
		}
		seen[entry.ID] = true
		content, err := readPublisherFile(root, entry.ID+".zip", maxArchive)
		if err != nil {
			return empty, err
		}
		if fmt.Sprintf("%x", sha256.Sum256(content)) != entry.Digest || !safePackage(content) {
			return empty, fmt.Errorf("archive or checksum failed for %s", entry.ID)
		}
		out.Packages = append(out.Packages, Package{ID: entry.ID, Name: entry.Name, Description: entry.Description,
			Requires: entry.Requires, Version: entry.Version, Digest: entry.Digest, archive: content})
	}
	return out, nil
}

// Limit package structure even after signature verification. ZIP entries
// remain untrusted code for a separate host and require operator review.
func safePackage(content []byte) bool {
	r, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil || len(r.File) == 0 || len(r.File) > 128 {
		return false
	}
	seen := map[string]bool{}
	remaining := uint64(16 << 20)
	readme := false
	for _, f := range r.File {
		name := strings.TrimSuffix(f.Name, "/")
		key := strings.ToLower(name)
		if name == "." || !fs.ValidPath(name) || strings.ContainsAny(name, "\\:") ||
			!validLabel(name, 180) || seen[key] || f.Flags&1 != 0 || f.UncompressedSize64 > remaining ||
			(!f.Mode().IsRegular() && !f.Mode().IsDir()) || (f.Method != zip.Store && f.Method != zip.Deflate) {
			return false
		}
		seen[key] = true
		remaining -= f.UncompressedSize64
		if key == "readme.md" && f.Mode().IsRegular() && f.UncompressedSize64 > 0 {
			readme = true
		}
	}
	return readme
}
