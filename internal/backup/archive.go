package backup

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/nakroteck/nakpanel/internal/hostpg"
)

// ManifestName is the first entry of every server backup archive so restore
// tooling can stream-preview the archive without extracting it.
const ManifestName = "manifest.json"

// UsersEntryName carries the managed system identities (numeric uid/gid) that restore must recreate before extracting trees.
const UsersEntryName = "system/users.json"

// PostgresDumpName is the panel database dump entry.
const PostgresDumpName = "postgres/nakpanel.dump"

// MariaDBPrefix prefixes per-tenant-database dump entries.
const MariaDBPrefix = "mariadb/"

// TreePrefix prefixes verbatim filesystem trees; the remainder of the entry
// name is the absolute path without its leading slash.
const TreePrefix = "files/"

// Manifest describes an archive's contents and provenance.
type Manifest struct {
	RoundcubeMySQL      *RoundcubeMySQLMetadata `json:"roundcube_mysql,omitempty"`
	RoundcubeSQLitePath string                  `json:"roundcube_sqlite_path,omitempty"`
	Platform            *PlatformProvenance     `json:"platform,omitempty"`
	FormatVersion       int                     `json:"format_version"`
	CreatedAt           time.Time               `json:"created_at"`
	Hostname            string                  `json:"hostname"`
	PanelVersion        string                  `json:"panel_version,omitempty"`
	GooseVersion        int64                   `json:"goose_version,omitempty"`
	KeyFingerprint      string                  `json:"key_fingerprint"`
	HostingPG           []hostpg.Target         `json:"hosting_postgresql,omitempty"`
	TenantDatabases     []string                `json:"tenant_databases,omitempty"`
	Trees               []string                `json:"trees,omitempty"`
	SystemdUnits        []string                `json:"systemd_units,omitempty"`
	IncludeMailData     bool                    `json:"include_mail_data"`
	StalwartPausedMS    int64                   `json:"stalwart_paused_ms,omitempty"`
	Excluded            []string                `json:"excluded,omitempty"`
}

// SystemIdentity is the users.json payload.
type SystemIdentity struct {
	Users  []SystemUser  `json:"users"`
	Groups []SystemGroup `json:"groups"`
}

type SystemUser struct {
	Name   string   `json:"name"`
	UID    int      `json:"uid"`
	GID    int      `json:"gid"`
	Home   string   `json:"home"`
	Shell  string   `json:"shell"`
	Groups []string `json:"groups,omitempty"`
}

type SystemGroup struct {
	Name string `json:"name"`
	GID  int    `json:"gid"`
}

// ArchiveWriter streams an encrypted, gzip-compressed tar archive.
type ArchiveWriter struct {
	tw      *tar.Writer
	gz      *gzip.Writer
	enc     *StreamWriter
	entries int
}

// NewArchiveWriter layers tar -> gzip -> encryption onto dst.
func NewArchiveWriter(dst io.Writer, key []byte) (*ArchiveWriter, error) {
	enc, err := NewStreamWriter(dst, key)
	if err != nil {
		return nil, err
	}
	gz := gzip.NewWriter(enc)
	return &ArchiveWriter{tw: tar.NewWriter(gz), gz: gz, enc: enc}, nil
}

// Entries returns the number of entries written so far.
func (w *ArchiveWriter) Entries() int { return w.entries }

// AddBytes writes an in-memory entry.
func (w *ArchiveWriter) AddBytes(name string, data []byte, mode int64) error {
	header := &tar.Header{
		Name:    name,
		Mode:    mode,
		Size:    int64(len(data)),
		ModTime: time.Now().UTC(),
	}
	if err := w.tw.WriteHeader(header); err != nil {
		return err
	}
	if _, err := w.tw.Write(data); err != nil {
		return err
	}
	w.entries++
	return nil
}

// AddFileFrom streams a filesystem file into the archive under name.
func (w *ArchiveWriter) AddFileFrom(name, path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	header := &tar.Header{
		Name:    name,
		Mode:    int64(info.Mode().Perm()),
		Size:    info.Size(),
		ModTime: info.ModTime(),
	}
	if err := w.tw.WriteHeader(header); err != nil {
		return err
	}
	if _, err := io.Copy(w.tw, file); err != nil {
		return err
	}
	w.entries++
	return nil
}

// AddTree walks root and stores every directory, regular file, and symlink
// under TreePrefix + the absolute path (without leading slash). Sockets,
// devices, and fifos are skipped. Missing roots are skipped silently so one
// inventory list serves installs with optional components.
func (w *ArchiveWriter) AddTree(root string) error {
	return w.AddTreeMapped(root, root, nil)
}

// AddTreeMapped walks root but stores entries as if the tree lived at asRoot
// (used to archive a paused-service copy under its original path). skip, when
// non-nil, prunes matching paths (and their subtrees for directories).
func (w *ArchiveWriter) AddTreeMapped(root, asRoot string, skip func(string) bool) error {
	info, err := os.Lstat(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return w.addTreeEntry(root, asRoot, info)
	}
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			// A file vanishing mid-walk is routine on a live system.
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		mapped := asRoot + strings.TrimPrefix(path, root)
		if skip != nil && skip(mapped) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		return w.addTreeEntry(path, mapped, info)
	})
}

func (w *ArchiveWriter) addTreeEntry(path, asPath string, info fs.FileInfo) error {
	var linkTarget string
	if info.Mode()&fs.ModeSymlink != 0 {
		target, err := os.Readlink(path)
		if err != nil {
			return err
		}
		linkTarget = target
	} else if !info.Mode().IsRegular() && !info.IsDir() {
		return nil
	}
	header, err := tar.FileInfoHeader(info, linkTarget)
	if err != nil {
		return err
	}
	header.Name = TreePrefix + strings.TrimPrefix(asPath, "/")
	if info.IsDir() {
		header.Name += "/"
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		header.Uid = int(stat.Uid)
		header.Gid = int(stat.Gid)
	}
	header.Uname = ""
	header.Gname = ""
	if err := w.tw.WriteHeader(header); err != nil {
		return err
	}
	if info.Mode().IsRegular() && info.Size() > 0 {
		file, err := os.Open(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("file vanished during archive: %s", path)
			}
			return err
		}
		defer file.Close()
		if _, err := io.CopyN(w.tw, file, header.Size); err != nil {
			return fmt.Errorf("archive %s: %w", path, err)
		}
	}
	w.entries++
	return nil
}

// Close flushes tar, gzip, and the encryption stream, in that order.
func (w *ArchiveWriter) Close() error {
	if err := w.tw.Close(); err != nil {
		return err
	}
	if err := w.gz.Close(); err != nil {
		return err
	}
	return w.enc.Close()
}

// ArchiveReader decrypts and decompresses an archive for sequential reading.
type ArchiveReader struct {
	tr *tar.Reader
	gz *gzip.Reader
}

func NewArchiveReader(src io.Reader, key []byte) (*ArchiveReader, error) {
	dec, err := NewStreamReader(src, key)
	if err != nil {
		return nil, err
	}
	gz, err := gzip.NewReader(dec)
	if err != nil {
		if errors.Is(err, ErrCorrupt) || errors.Is(err, ErrTruncated) {
			return nil, err
		}
		return nil, fmt.Errorf("backup: archive is not gzip: %w", err)
	}
	return &ArchiveReader{tr: tar.NewReader(gz), gz: gz}, nil
}

func (r *ArchiveReader) Next() (*tar.Header, error) { return r.tr.Next() }

func (r *ArchiveReader) Read(p []byte) (int, error) { return r.tr.Read(p) }

// Finish MUST be called after the tar stream reaches io.EOF. archive/tar stops
// at its two zero blocks and reads no further, and io.ReadFull nils out an
// error whenever it still got a full block — so a corrupt or truncated
// encryption stream surfaces to the tar reader as a clean EOF. Draining the
// decompressor here forces the remaining AEAD chunks, the gzip CRC/ISIZE
// trailer, and the stream's final-chunk and trailing-byte checks to run, and
// reports their verdict. Without it, a tail-corrupted archive verifies and
// restores as if it were intact.
func (r *ArchiveReader) Finish() error {
	if _, err := io.Copy(io.Discard, r.gz); err != nil {
		return fmt.Errorf("archive did not terminate cleanly: %w", err)
	}
	return nil
}

// ReadManifest reads and decodes the archive's leading manifest entry.
func ReadManifest(src io.Reader, key []byte) (Manifest, error) {
	var manifest Manifest
	reader, err := NewArchiveReader(src, key)
	if err != nil {
		return manifest, err
	}
	header, err := reader.Next()
	if err != nil {
		return manifest, err
	}
	if header.Name != ManifestName {
		return manifest, fmt.Errorf("backup: first archive entry is %q, want %q", header.Name, ManifestName)
	}
	decoder := json.NewDecoder(io.LimitReader(reader, 1<<20))
	if err := decoder.Decode(&manifest); err != nil {
		return manifest, fmt.Errorf("backup: manifest: %w", err)
	}
	if manifest.FormatVersion != 1 && manifest.FormatVersion != 2 && manifest.FormatVersion != 3 {
		return manifest, fmt.Errorf("backup: unsupported archive format version %d", manifest.FormatVersion)
	}
	if err := validateRoundcubeManifest(manifest); err != nil {
		return manifest, err
	}
	return manifest, nil
}

// CheckArchiveIntegrity authenticates every encrypted chunk and gzip trailer
// without extracting anything. Restore invokes it before any service stop.
func CheckArchiveIntegrity(src io.Reader, key []byte) error {
	return checkArchiveIntegrity(src, key, nil)
}
func checkArchiveIntegrity(src io.Reader, key []byte, dns *dnsRestore) error {
	reader, err := NewArchiveReader(src, key)
	if err != nil {
		return err
	}
	var manifest Manifest
	var coverage ArchiveCoverage
	manifestSeen := false
	var snapshot, mysqlSnapshot string
	mysqlConfigs := map[string][]byte{}
	var mysqlPackageConfig []byte
	defer func() {
		if mysqlSnapshot != "" {
			_ = os.Remove(mysqlSnapshot)
		}
		if snapshot != "" {
			_ = os.Remove(snapshot)
		}
	}()
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("archive integrity: %w", err)
		}
		if err := dns.prepare(header); err != nil {
			return err
		}
		if strings.HasPrefix(header.Name, HostingPGPrefix) {
			if err := coverage.ObserveHostingPG(header, reader, manifest); err != nil {
				return err
			}
			continue
		}
		coverage.Observe(header)
		if err := coverage.ObserveNative(header, reader); err != nil {
			return err
		}
		if manifest.RoundcubeMySQL != nil {
			canonical := strings.TrimPrefix(filepath.Clean("/"+header.Name), "/")
			protected := map[string]bool{TreePrefix + "etc/roundcube/debian-db.php": true, TreePrefix + "etc/roundcube/debian-db-roundcube.php": true, TreePrefix + "etc/roundcube/config.inc.php": true, TreePrefix + strings.TrimPrefix(RoundcubePackageConfigPath, "/"): true, RoundcubeMySQLDumpName: true}
			if protected[canonical] && canonical != header.Name {
				return errors.New("archive integrity: noncanonical protected Roundcube entry")
			}
		}
		if header.Name == ManifestName {
			if manifestSeen {
				return errors.New("archive integrity: duplicate manifest")
			}
			manifestSeen = true
			data, err := io.ReadAll(io.LimitReader(reader, 1<<20))
			if err != nil {
				return fmt.Errorf("archive integrity: %w", err)
			}
			if err = json.Unmarshal(data, &manifest); err != nil {
				return fmt.Errorf("archive integrity: invalid manifest: %w", err)
			}
		} else if header.Name == RoundcubeMySQLDumpName {
			if manifest.RoundcubeMySQL == nil || mysqlSnapshot != "" {
				return errors.New("archive integrity: unlisted or duplicate Roundcube MySQL SQL payload")
			}
			if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA {
				return errors.New("archive integrity: Roundcube MySQL SQL payload must be a regular file")
			}
			file, err := os.CreateTemp("", "nakpanel-roundcube-preflight-*.sql.gz")
			if err != nil {
				return err
			}
			mysqlSnapshot = file.Name()
			_, copyErr := io.Copy(file, reader)
			closeErr := file.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		} else if manifest.RoundcubeMySQL != nil && header.Name == TreePrefix+strings.TrimPrefix(RoundcubePackageConfigPath, "/") {
			if mysqlPackageConfig != nil || (header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA) || header.Size > roundcubeConfigLimit || header.Uid != 0 || header.Mode&0077 != 0 {
				return errors.New("archive integrity: invalid Roundcube package database configuration entry")
			}
			data, err := io.ReadAll(io.LimitReader(reader, roundcubeConfigLimit+1))
			if err != nil {
				return err
			}
			mysqlPackageConfig = data
		} else if manifest.RoundcubeMySQL != nil && (header.Name == TreePrefix+"etc/roundcube/debian-db.php" || header.Name == TreePrefix+"etc/roundcube/debian-db-roundcube.php" || header.Name == TreePrefix+"etc/roundcube/config.inc.php") {
			name := filepath.Base(header.Name)
			if _, duplicate := mysqlConfigs[name]; duplicate || (header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA) || header.Size > roundcubeConfigLimit || header.Uid != 0 || header.Mode&0022 != 0 {
				return errors.New("archive integrity: invalid Roundcube MySQL configuration entry")
			}
			data, err := io.ReadAll(io.LimitReader(reader, roundcubeConfigLimit+1))
			if err != nil {
				return err
			}
			mysqlConfigs[name] = data
		} else if header.Name == RoundcubeSQLiteDumpName {
			if manifest.RoundcubeSQLitePath == "" {
				return errors.New("archive integrity: unlisted Roundcube SQLite snapshot")
			}
			if snapshot != "" {
				return errors.New("archive integrity: duplicate Roundcube SQLite snapshot")
			}
			if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA {
				return errors.New("archive integrity: Roundcube SQLite snapshot must be a regular file")
			}
			file, err := os.CreateTemp("", "nakpanel-roundcube-preflight-*.sqlite")
			if err != nil {
				return err
			}
			snapshot = file.Name()
			_, copyErr := io.Copy(file, reader)
			closeErr := file.Close()
			if copyErr != nil {
				return fmt.Errorf("archive integrity: %w", copyErr)
			}
			if closeErr != nil {
				return closeErr
			}
		} else if _, err := io.Copy(io.Discard, reader); err != nil {
			return fmt.Errorf("archive integrity: %w", err)
		}
	}
	if !manifestSeen {
		return errors.New("backup: manifest missing")
	}
	if err := coverage.Validate(manifest); err != nil {
		return err
	}
	// Authenticate the complete encrypted stream before inspecting database bytes.
	if err := reader.Finish(); err != nil {
		return err
	}
	if err := validateRoundcubeManifest(manifest); err != nil {
		return err
	}
	if manifest.RoundcubeMySQL != nil {
		if mysqlSnapshot == "" {
			return errors.New("archive integrity: advertised Roundcube MySQL SQL payload is missing")
		}
		config, err := ParseRoundcubeDatabaseFiles(mysqlConfigs)
		if err != nil {
			return err
		}
		if config.MySQL == nil || *config.MySQL != *manifest.RoundcubeMySQL {
			return errors.New("archive integrity: Roundcube MySQL configuration does not match declared metadata")
		}
		if err := ValidateRoundcubePackageConfig(mysqlPackageConfig, *manifest.RoundcubeMySQL); err != nil {
			return err
		}
		if err := validateRoundcubeSQLDump(mysqlSnapshot); err != nil {
			return err
		}
	}
	if manifest.RoundcubeSQLitePath != "" {
		if manifest.FormatVersion != 2 || !IsRoundcubeSQLitePath(manifest.RoundcubeSQLitePath) {
			return errors.New("archive integrity: invalid Roundcube SQLite metadata")
		}
		if snapshot == "" {
			return errors.New("archive integrity: advertised Roundcube SQLite snapshot is missing")
		}
		header := make([]byte, 16)
		file, err := os.Open(snapshot)
		if err != nil {
			return err
		}
		_, readErr := io.ReadFull(file, header)
		_ = file.Close()
		if readErr != nil || string(header) != "SQLite format 3\x00" {
			return errors.New("archive integrity: Roundcube SQLite snapshot integrity check failed")
		}
		output, err := exec.Command("sqlite3", "-readonly", snapshot, "PRAGMA quick_check;").Output()
		if err != nil || strings.TrimSpace(string(output)) != "ok" {
			return errors.New("archive integrity: Roundcube SQLite snapshot integrity check failed")
		}
	}
	return nil
}
