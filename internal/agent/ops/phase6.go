package ops

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nakroteck/nakpanel/internal/certificates"
	"github.com/nakroteck/nakpanel/internal/hostpg"
	"github.com/nakroteck/nakpanel/internal/site"
	"github.com/nakroteck/nakpanel/internal/types"
	"golang.org/x/sys/unix"
)

var (
	phase6UsernameRE     = regexp.MustCompile(`^[a-z][a-z0-9]{2,31}$`)
	phase6DBIdentifierRE = regexp.MustCompile(`^[a-z][a-z0-9_]{1,47}$`)
)

type DatabaseDumper interface {
	DumpDatabase(ctx context.Context, name string) ([]byte, error)
}

type DatabaseRestorer interface {
	RestoreDatabase(ctx context.Context, name string, dump []byte) error
}

type BackupProvisionerOptions struct {
	OutputDir      string
	HomeRoot       string
	DatabaseDumper DatabaseDumper
	Now            func() time.Time
}

type BackupProvisioner struct {
	outputDir string
	homeRoot  string
	dumper    DatabaseDumper
	now       func() time.Time
}

type DeleteBackupProvisioner struct {
	root string
}

func NewDeleteBackupProvisioner(root string) *DeleteBackupProvisioner {
	if strings.TrimSpace(root) == "" {
		root = "/var/lib/nakpanel/backups"
	}
	return &DeleteBackupProvisioner{root: root}
}

func (p *DeleteBackupProvisioner) DeleteBackup(_ context.Context, req types.DeleteBackupReq) (types.DeleteBackupResult, error) {
	root, err := filepath.Abs(p.root)
	if err != nil {
		return types.DeleteBackupResult{}, fmt.Errorf("resolve backup root: %w", err)
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return types.DeleteBackupResult{}, fmt.Errorf("resolve backup root symlinks: %w", err)
	}
	raw := strings.TrimSpace(req.ArchivePath)
	if raw == "" || !filepath.IsAbs(raw) || strings.Contains(filepath.ToSlash(raw), "/../") {
		return types.DeleteBackupResult{}, errors.New("archive path must be an absolute path without traversal")
	}
	clean := filepath.Clean(raw)
	parent, err := filepath.EvalSymlinks(filepath.Dir(clean))
	if err != nil {
		return types.DeleteBackupResult{}, fmt.Errorf("resolve archive parent: %w", err)
	}
	if parent != root || filepath.Ext(strings.TrimSuffix(clean, ".gz")) != ".tar" || !strings.HasSuffix(clean, ".tar.gz") {
		return types.DeleteBackupResult{}, errors.New("archive must be a direct .tar.gz child of the backup root")
	}
	name := filepath.Base(clean)
	clean = filepath.Join(root, name)
	dirFD, err := unix.Open(root, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return types.DeleteBackupResult{}, fmt.Errorf("open backup root: %w", err)
	}
	defer unix.Close(dirFD)
	fileFD, err := unix.Openat(dirFD, name, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if errors.Is(err, unix.ENOENT) {
		return types.DeleteBackupResult{ArchivePath: clean, Deleted: false}, nil
	}
	if err != nil {
		return types.DeleteBackupResult{}, fmt.Errorf("open backup archive without following links: %w", err)
	}
	var stat unix.Stat_t
	statErr := unix.Fstat(fileFD, &stat)
	_ = unix.Close(fileFD)
	if statErr != nil {
		return types.DeleteBackupResult{}, fmt.Errorf("stat backup archive: %w", statErr)
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFREG {
		return types.DeleteBackupResult{}, errors.New("backup archive must be a regular file")
	}
	if err := unix.Unlinkat(dirFD, name, 0); err != nil {
		if errors.Is(err, unix.ENOENT) {
			return types.DeleteBackupResult{ArchivePath: clean, Deleted: false}, nil
		}
		return types.DeleteBackupResult{}, fmt.Errorf("unlink backup archive: %w", err)
	}
	if err := unix.Fsync(dirFD); err != nil {
		return types.DeleteBackupResult{}, fmt.Errorf("sync backup root: %w", err)
	}
	return types.DeleteBackupResult{ArchivePath: clean, Deleted: true}, nil
}

func NewBackupProvisioner(opts BackupProvisionerOptions) *BackupProvisioner {
	outputDir := opts.OutputDir
	if outputDir == "" {
		outputDir = "/var/lib/nakpanel/backups"
	}
	homeRoot := opts.HomeRoot
	if homeRoot == "" {
		homeRoot = "/home"
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &BackupProvisioner{outputDir: outputDir, homeRoot: homeRoot, dumper: opts.DatabaseDumper, now: now}
}

// Bound the compressed stream, including the gzip trailer, before publication.
type archiveBudget struct {
	dst       io.Writer
	remaining int64
}

func (w *archiveBudget) Write(b []byte) (int, error) {
	if int64(len(b)) > w.remaining {
		return 0, errors.New("backup exceeds remaining subscription storage")
	}
	n, err := w.dst.Write(b)
	w.remaining -= int64(n)
	return n, err
}

func (p *BackupProvisioner) CreateBackup(ctx context.Context, req types.CreateBackupReq) (types.CreateBackupResult, error) {
	normalized, err := normalizeBackupRequest(req, p.outputDir, p.homeRoot)
	if err != nil {
		return types.CreateBackupResult{}, err
	}
	if err := os.MkdirAll(normalized.OutputDir, 0o750); err != nil {
		return types.CreateBackupResult{}, fmt.Errorf("create backup directory: %w", err)
	}

	timestamp := p.now().UTC().Format("20060102T150405Z")
	var nonce [16]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return types.CreateBackupResult{}, fmt.Errorf("generate backup identity: %w", err)
	}
	prefix := normalized.Domain
	if len(prefix) > 180 {
		prefix = prefix[:180]
	}
	baseName := prefix + "-" + timestamp + "-" + hex.EncodeToString(nonce[:]) + ".tar.gz"
	archivePath := filepath.Join(normalized.OutputDir, baseName)
	tmp, err := os.CreateTemp(normalized.OutputDir, ".nakpanel-backup-*.tar.gz")
	if err != nil {
		return types.CreateBackupResult{}, fmt.Errorf("create backup temp file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	hash := sha256.New()
	var writer io.Writer = io.MultiWriter(tmp, hash)
	if normalized.MaxArchiveBytes > 0 {
		writer = &archiveBudget{writer, normalized.MaxArchiveBytes}
	}
	gzipWriter := gzip.NewWriter(writer)
	tarWriter := tar.NewWriter(gzipWriter)
	if err := p.writeBackupArchive(ctx, tarWriter, normalized); err != nil {
		_ = tarWriter.Close()
		_ = gzipWriter.Close()
		_ = tmp.Close()
		return types.CreateBackupResult{}, err
	}
	if err := tarWriter.Close(); err != nil {
		_ = gzipWriter.Close()
		_ = tmp.Close()
		return types.CreateBackupResult{}, fmt.Errorf("close backup tar: %w", err)
	}
	if err := gzipWriter.Close(); err != nil {
		_ = tmp.Close()
		return types.CreateBackupResult{}, fmt.Errorf("close backup gzip: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return types.CreateBackupResult{}, fmt.Errorf("sync backup archive: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return types.CreateBackupResult{}, fmt.Errorf("close backup archive: %w", err)
	}
	// Publish without replacing an existing recovery point, even on collision.
	if err := os.Link(tmpName, archivePath); err != nil {
		return types.CreateBackupResult{}, fmt.Errorf("publish backup archive: %w", err)
	}
	if err := os.Remove(tmpName); err == nil {
		cleanup = false
	}
	if err := syncDir(normalized.OutputDir); err != nil {
		return types.CreateBackupResult{}, fmt.Errorf("sync backup directory: %w", err)
	}
	info, err := os.Stat(archivePath)
	if err != nil {
		return types.CreateBackupResult{}, fmt.Errorf("stat backup archive: %w", err)
	}
	return types.CreateBackupResult{
		ArchivePath: archivePath,
		SizeBytes:   info.Size(),
		SHA256:      hex.EncodeToString(hash.Sum(nil)),
	}, nil
}

func (p *BackupProvisioner) writeBackupArchive(ctx context.Context, writer *tar.Writer, req types.CreateBackupReq) error {
	manifest := map[string]any{
		"domain":             req.Domain,
		"username":           req.Username,
		"databases":          req.Databases,
		"hosting_postgresql": req.HostingPG,
	}
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("encode backup manifest: %w", err)
	}
	if err := writeTarFile(writer, "manifest.json", manifestBytes, 0o644); err != nil {
		return err
	}

	if err := writeWebsiteTree(ctx, writer, p.homeRoot, req.Docroot); err != nil {
		return fmt.Errorf("archive docroot: %w", err)
	}

	pg, err := pgBindings(req.Databases, req.HostingPG)
	if err != nil {
		return err
	}
	for _, database := range req.Databases {
		if target, ok := pg[database]; ok {
			var buf bytes.Buffer
			if err := hostpg.Dump(ctx, target, &buf); err != nil {
				return err
			}
			if err := writeTarFile(writer, "databases/"+database+".pgdump", buf.Bytes(), 0600); err != nil {
				return err
			}
			continue
		}
		if p.dumper == nil {
			return errors.New("database dumper is not configured")
		}
		dump, err := p.dumper.DumpDatabase(ctx, database)
		if err != nil {
			return fmt.Errorf("dump database %q: %w", database, err)
		}
		if err := writeTarFile(writer, "databases/"+database+".sql", dump, 0o600); err != nil {
			return err
		}
	}
	return nil
}

type CommandDatabaseDumper struct {
	Runner CommandRunner
}

func (d CommandDatabaseDumper) DumpDatabase(ctx context.Context, name string) ([]byte, error) {
	normalized := strings.ToLower(strings.TrimSpace(name))
	if !phase6DBIdentifierRE.MatchString(normalized) {
		return nil, errors.New("database name must start with a lowercase letter and contain only lowercase letters, digits, and underscores")
	}
	runner := d.Runner
	if runner == nil {
		runner = ExecRunner{}
	}
	out, err := runner.Run(ctx, "mariadb-dump", "--single-transaction", "--databases", normalized)
	if err != nil {
		return nil, fmt.Errorf("mariadb-dump: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return out, nil
}

type CommandDatabaseRestorer struct{}

func (r CommandDatabaseRestorer) RestoreDatabase(ctx context.Context, name string, dump []byte) error {
	normalized := strings.ToLower(strings.TrimSpace(name))
	if !phase6DBIdentifierRE.MatchString(normalized) {
		return errors.New("database name must start with a lowercase letter and contain only lowercase letters, digits, and underscores")
	}
	cmd := exec.CommandContext(ctx, "mariadb", normalized)
	cmd.Stdin = bytes.NewReader(dump)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("mariadb restore: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

type RestoreProvisionerOptions struct {
	BackupRoot       string
	DatabaseRestorer DatabaseRestorer
	OwnershipManager OwnershipManager
	HomeRoot         string
	Now              func() time.Time
}

type RestoreProvisioner struct {
	backupRoot string
	restorer   DatabaseRestorer
	ownership  OwnershipManager
	homeRoot   string
	now        func() time.Time
}

func NewRestoreProvisioner(opts RestoreProvisionerOptions) *RestoreProvisioner {
	homeRoot := opts.HomeRoot
	if homeRoot == "" {
		homeRoot = "/home"
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &RestoreProvisioner{restorer: opts.DatabaseRestorer, ownership: opts.OwnershipManager, homeRoot: homeRoot, now: now, backupRoot: defaultPath(opts.BackupRoot, "/var/lib/nakpanel/backups")}
}

func (p *RestoreProvisioner) RestoreBackup(ctx context.Context, req types.RestoreBackupReq) (types.RestoreBackupResult, error) {
	normalized, err := normalizeRestoreRequest(req, p.homeRoot)
	if err != nil {
		return types.RestoreBackupResult{}, err
	}
	if normalized.SiteID > 0 && !site.PathWithinDir(p.backupRoot, normalized.ArchivePath) {
		return types.RestoreBackupResult{}, errors.New("restore archive is outside the managed backup root")
	}
	if normalized.SHA256 != "" {
		if err := verifyRestoreChecksum(ctx, normalized.ArchivePath, normalized.SHA256); err != nil {
			return types.RestoreBackupResult{}, err
		}
	}

	parent := filepath.Dir(normalized.Docroot)
	stamp := p.now().UTC().Format("20060102T150405Z")
	tempDocroot, err := os.MkdirTemp(parent, ".nakpanel-restore-"+stamp+"-")
	if err != nil {
		return types.RestoreBackupResult{}, fmt.Errorf("create restore temp docroot: %w", err)
	}
	previousDocroot := filepath.Join(parent, strings.Replace(filepath.Base(tempDocroot), ".nakpanel-restore-", ".nakpanel-before-restore-", 1))
	cleanupTemp := true
	defer func() {
		if cleanupTemp {
			_ = os.RemoveAll(tempDocroot)
		}
	}()

	pg, err := pgBindings(normalized.Databases, normalized.HostingPG)
	if err != nil {
		return types.RestoreBackupResult{}, err
	}
	fileCount, dumps, err := extractRestoreArchive(normalized.ArchivePath, tempDocroot, normalized.Databases, pg)
	if err != nil {
		return types.RestoreBackupResult{}, err
	}

	for _, database := range normalized.Databases {
		if _, ok := dumps[database]; !ok {
			return types.RestoreBackupResult{}, fmt.Errorf("backup archive is missing requested database dump %q", database)
		}
	}
	for _, target := range pg {
		if err = hostpg.Verify(ctx, target); err != nil {
			return types.RestoreBackupResult{}, err
		}
	}
	if len(dumps) > len(pg) && p.restorer == nil {
		return types.RestoreBackupResult{}, errors.New("database restorer is not configured")
	}
	if p.ownership != nil {
		if err := p.ownership.ChownRecursive(ctx, tempDocroot, normalized.Username); err != nil {
			return types.RestoreBackupResult{}, fmt.Errorf("chown restored docroot: %w", err)
		}
	}
	if err := secureHostedDocumentTree(tempDocroot); err != nil {
		return types.RestoreBackupResult{}, fmt.Errorf("secure restored docroot: %w", err)
	}
	if os.Geteuid() != 0 {
		if err := os.Chmod(tempDocroot, 0o750); err != nil {
			return types.RestoreBackupResult{}, fmt.Errorf("chmod restored docroot: %w", err)
		}
	}

	// SQL imports can partially commit. Never replace live files on an import
	// failure, and explicitly report that the database may require recovery.
	restoredDatabases := make([]string, 0, len(dumps))
	for _, database := range sortedMapKeys(dumps) {
		if target, ok := pg[database]; ok {
			if err := hostpg.Restore(ctx, target, bytes.NewReader(dumps[database])); err != nil {
				return types.RestoreBackupResult{}, fmt.Errorf("restore PostgreSQL database %q (original files retained): %w", database, err)
			}
			restoredDatabases = append(restoredDatabases, database)
			continue
		}
		if err := p.restorer.RestoreDatabase(ctx, database, dumps[database]); err != nil {
			return types.RestoreBackupResult{}, fmt.Errorf("restore database %q (original files retained; database imports may have partially committed): %w", database, err)
		}
		restoredDatabases = append(restoredDatabases, database)
	}

	movedOriginal := false
	if _, err := os.Lstat(normalized.Docroot); err == nil {
		if err := os.Rename(normalized.Docroot, previousDocroot); err != nil {
			return types.RestoreBackupResult{}, fmt.Errorf("move existing docroot aside (database imports already completed): %w", err)
		}
		movedOriginal = true
	} else if !os.IsNotExist(err) {
		return types.RestoreBackupResult{}, fmt.Errorf("stat existing docroot (database imports already completed): %w", err)
	}
	if err := os.Rename(tempDocroot, normalized.Docroot); err != nil {
		if movedOriginal {
			if rollbackErr := os.Rename(previousDocroot, normalized.Docroot); rollbackErr != nil {
				return types.RestoreBackupResult{}, fmt.Errorf("publish restored docroot (database imports already completed; original files retained at %q): %w", previousDocroot, errors.Join(err, rollbackErr))
			}
		}
		return types.RestoreBackupResult{}, fmt.Errorf("publish restored docroot (original files retained; database imports already completed): %w", err)
	}
	cleanupTemp = false

	return types.RestoreBackupResult{
		Domain:            normalized.Domain,
		RestoredFiles:     fileCount,
		RestoredDatabases: restoredDatabases,
		PreviousDocroot:   previousDocroot,
	}, nil
}

func normalizeRestoreRequest(req types.RestoreBackupReq, homeRoot string) (types.RestoreBackupReq, error) {
	req.Domain = site.NormalizeDomain(req.Domain)
	req.Username = strings.ToLower(strings.TrimSpace(req.Username))
	if req.Docroot == "" && req.Username != "" {
		req.Docroot = filepath.Join(homeRoot, req.Username, "public_html")
	}
	if err := site.ValidateDomain(req.Domain); err != nil {
		return types.RestoreBackupReq{}, err
	}
	if err := site.ValidateUsername(req.Username); err != nil {
		return types.RestoreBackupReq{}, err
	}
	if strings.TrimSpace(req.ArchivePath) == "" {
		return types.RestoreBackupReq{}, errors.New("archive path is required")
	}
	archivePath, err := filepath.Abs(req.ArchivePath)
	if err != nil {
		return types.RestoreBackupReq{}, fmt.Errorf("resolve archive path: %w", err)
	}
	docroot, err := filepath.Abs(req.Docroot)
	if err != nil {
		return types.RestoreBackupReq{}, fmt.Errorf("resolve docroot: %w", err)
	}
	// The restore publishes by renaming the target docroot aside and moving
	// the extracted tree into its place. A client-supplied docroot must never
	// escape the tenant home, or a restore could overwrite /etc, another
	// tenant's tree, etc.
	if !site.PathWithinDir(filepath.Join(homeRoot, req.Username), docroot) {
		return types.RestoreBackupReq{}, fmt.Errorf("restore docroot %q is outside the tenant home", docroot)
	}
	sharedRoot := filepath.Join(homeRoot, req.Username, "domains", req.Domain, "public_html")
	legacyRoot := filepath.Join(homeRoot, req.Username, "public_html")
	if docroot != sharedRoot && (req.SiteID > 0 || docroot != legacyRoot) {
		return types.RestoreBackupReq{}, errors.New("restore document root does not match the selected website")
	}
	req.ArchivePath = archivePath
	req.Docroot = docroot
	for i, database := range req.Databases {
		normalized := strings.ToLower(strings.TrimSpace(database))
		if !phase6DBIdentifierRE.MatchString(normalized) {
			return types.RestoreBackupReq{}, errors.New("database name must start with a lowercase letter and contain only lowercase letters, digits, and underscores")
		}
		req.Databases[i] = normalized
	}
	sort.Strings(req.Databases)
	return req, nil
}

func extractRestoreArchive(archivePath string, docroot string, requestedDatabases []string, pg map[string]hostpg.Target) (int, map[string][]byte, error) {
	file, err := os.Open(archivePath)
	if err != nil {
		return 0, nil, fmt.Errorf("open backup archive: %w", err)
	}
	defer file.Close()
	gzipReader, err := gzip.NewReader(file)
	if err != nil {
		return 0, nil, fmt.Errorf("open backup gzip: %w", err)
	}
	defer gzipReader.Close()

	requested := make(map[string]struct{}, len(requestedDatabases))
	for _, name := range requestedDatabases {
		requested[name] = struct{}{}
	}
	restoreAllDatabases := len(requested) == 0
	checkedPG := false
	dumps := make(map[string][]byte)
	fileCount := 0
	var links []websiteLink
	reader := tar.NewReader(gzipReader)
	for {
		header, err := reader.Next()
		if err != nil {
			if err == io.EOF {
				break
			}
			return 0, nil, fmt.Errorf("read backup tar: %w", err)
		}
		if header.Typeflag == tar.TypeSymlink {
			rel, ok := strings.CutPrefix(header.Name, "files/")
			if !ok || !safeWebsiteLink(rel, header.Linkname) {
				return 0, nil, errors.New("invalid website link in backup")
			}
			links = append(links, websiteLink{rel, header.Linkname})
			continue
		}
		if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeDir {
			continue
		}
		cleanName := path.Clean(header.Name)
		switch {
		case cleanName == "manifest.json" && len(pg) > 0:
			if checkedPG || header.Typeflag != tar.TypeReg || header.Size > 1<<20 {
				return 0, nil, errors.New("invalid hosted database manifest")
			}
			var manifest struct {
				Databases []string        `json:"databases"`
				Targets   []hostpg.Target `json:"hosting_postgresql"`
			}
			b, err := io.ReadAll(reader)
			if err != nil || json.Unmarshal(b, &manifest) != nil {
				return 0, nil, errors.New("invalid hosted database manifest")
			}
			bindings, err := pgBindings(manifest.Databases, manifest.Targets)
			if err != nil {
				return 0, nil, err
			}
			for name, target := range pg {
				if bindings[name] != target {
					return 0, nil, errors.New("PostgreSQL identity differs from the recovery point")
				}
			}
			checkedPG = true
		case strings.HasPrefix(cleanName, "files/"):
			rel := strings.TrimPrefix(cleanName, "files/")
			target, err := safeRestorePath(docroot, rel)
			if err != nil {
				return 0, nil, err
			}
			if header.Typeflag == tar.TypeDir {
				mode := os.FileMode(header.Mode).Perm()
				if mode == 0 {
					mode = 0o755
				}
				if err := os.MkdirAll(target, mode); err != nil {
					return 0, nil, fmt.Errorf("create restore directory %q: %w", target, err)
				}
				continue
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return 0, nil, fmt.Errorf("create restore file directory: %w", err)
			}
			mode := os.FileMode(header.Mode).Perm()
			if mode == 0 {
				mode = 0o644
			}
			out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
			if err != nil {
				return 0, nil, fmt.Errorf("create restore file %q: %w", target, err)
			}
			if _, err := io.Copy(out, reader); err != nil {
				_ = out.Close()
				return 0, nil, fmt.Errorf("write restore file %q: %w", target, err)
			}
			if err := out.Close(); err != nil {
				return 0, nil, fmt.Errorf("close restore file %q: %w", target, err)
			}
			fileCount++
		case header.Typeflag == tar.TypeReg && strings.HasPrefix(cleanName, "databases/") && (strings.HasSuffix(cleanName, ".sql") || strings.HasSuffix(cleanName, ".pgdump")):
			ext := filepath.Ext(cleanName)
			name := strings.TrimSuffix(strings.TrimPrefix(cleanName, "databases/"), ext)
			if !phase6DBIdentifierRE.MatchString(name) {
				return 0, nil, fmt.Errorf("invalid database dump name %q", name)
			}
			if _, ok := requested[name]; !restoreAllDatabases && !ok {
				continue
			}
			if _, duplicate := dumps[name]; duplicate {
				return 0, nil, errors.New("duplicate database archive entry")
			}
			if _, postgres := pg[name]; postgres != (ext == ".pgdump") {
				return 0, nil, errors.New("database engine differs from the recovery point")
			}
			dump, err := io.ReadAll(reader)
			if err != nil {
				return 0, nil, fmt.Errorf("read database dump %q: %w", name, err)
			}
			if ext == ".pgdump" && (!checkedPG || !bytes.HasPrefix(dump, []byte("PGDMP"))) {
				return 0, nil, errors.New("invalid PostgreSQL recovery point")
			}
			dumps[name] = dump
		}
	}
	// Materialize links last so archive entries can never write through them.
	for _, link := range links {
		if err := os.Symlink(link.target, filepath.Join(docroot, link.name)); err != nil {
			return 0, nil, err
		}
	}
	return fileCount, dumps, nil
}

func safeRestorePath(root string, rel string) (string, error) {
	if rel == "" || rel == "." {
		return "", errors.New("invalid empty restore path")
	}
	cleanRel := filepath.Clean(filepath.FromSlash(rel))
	if filepath.IsAbs(cleanRel) || cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("invalid restore path %q", rel)
	}
	return filepath.Join(root, cleanRel), nil
}

func sortedMapKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func writeTarFile(writer *tar.Writer, name string, data []byte, mode os.FileMode) error {
	header := &tar.Header{
		Name:    name,
		Mode:    int64(mode),
		Size:    int64(len(data)),
		ModTime: time.Unix(0, 0).UTC(),
	}
	if err := writer.WriteHeader(header); err != nil {
		return fmt.Errorf("write tar header %q: %w", name, err)
	}
	if _, err := io.Copy(writer, bytes.NewReader(data)); err != nil {
		return fmt.Errorf("write tar file %q: %w", name, err)
	}
	return nil
}

func normalizeBackupRequest(req types.CreateBackupReq, defaultOutputDir, homeRoot string) (types.CreateBackupReq, error) {
	req.Domain = site.NormalizeDomain(req.Domain)
	req.Username = strings.ToLower(strings.TrimSpace(req.Username))
	if req.OutputDir == "" {
		req.OutputDir = defaultOutputDir
	}
	if req.Docroot == "" && req.Username != "" {
		req.Docroot = filepath.Join(homeRoot, req.Username, "public_html")
	}
	if err := site.ValidateDomain(req.Domain); err != nil {
		return types.CreateBackupReq{}, err
	}
	if err := site.ValidateUsername(req.Username); err != nil {
		return types.CreateBackupReq{}, err
	}
	cleanDocroot, err := filepath.Abs(req.Docroot)
	if err != nil {
		return types.CreateBackupReq{}, fmt.Errorf("resolve docroot: %w", err)
	}
	// Only the tenant's own tree may be archived, and only into the backup
	// root — otherwise a caller could archive /etc and read it back through
	// the transfer/download path.
	if !site.PathWithinDir(filepath.Join(homeRoot, req.Username), cleanDocroot) {
		return types.CreateBackupReq{}, fmt.Errorf("backup docroot %q is outside the tenant home", cleanDocroot)
	}
	cleanOutputDir, err := filepath.Abs(req.OutputDir)
	if err != nil {
		return types.CreateBackupReq{}, fmt.Errorf("resolve output dir: %w", err)
	}
	if !site.PathWithinDir(defaultOutputDir, cleanOutputDir) {
		return types.CreateBackupReq{}, fmt.Errorf("backup output dir %q is outside the backup root", cleanOutputDir)
	}
	req.Docroot = cleanDocroot
	req.OutputDir = cleanOutputDir
	for i, database := range req.Databases {
		normalized := strings.ToLower(strings.TrimSpace(database))
		if !phase6DBIdentifierRE.MatchString(normalized) {
			return types.CreateBackupReq{}, errors.New("database name must start with a lowercase letter and contain only lowercase letters, digits, and underscores")
		}
		req.Databases[i] = normalized
	}
	sort.Strings(req.Databases)
	return req, nil
}

type WebmailProvisionerOptions struct {
	PHPFPMVersion       string
	RuntimeResolver     PHPRuntimeResolver
	NginxAvailableDir   string
	NginxEnabledDir     string
	RoundcubeRoot       string
	RoundcubeConfigPath string
	DESKeyPath          string
	PHPGroup            string
	Reloader            SiteServiceReloader
	MailTLSHostname     string
	TLSHostname         string
	TLSCertPath         string
	TLSKeyPath          string
}

type WebmailProvisioner struct {
	phpFPMVersion       string
	runtimeResolver     PHPRuntimeResolver
	availableDir        string
	enabledDir          string
	roundcubeRoot       string
	roundcubeConfigPath string
	desKeyPath          string
	phpGroup            string
	reloader            SiteServiceReloader
	mailTLSHostname     string
	autoTLS             bool
	tlsHostname         string
	tlsCertPath         string
	tlsKeyPath          string
}

func NewWebmailProvisioner(opts WebmailProvisionerOptions) *WebmailProvisioner {
	availableDir := opts.NginxAvailableDir
	if availableDir == "" {
		availableDir = "/etc/nginx/sites-available"
	}
	enabledDir := opts.NginxEnabledDir
	if enabledDir == "" {
		enabledDir = "/etc/nginx/sites-enabled"
	}
	root := opts.RoundcubeRoot
	if root == "" {
		root = "/usr/share/roundcube"
	}
	roundcubeConfigPath := opts.RoundcubeConfigPath
	if roundcubeConfigPath == "" {
		roundcubeConfigPath = "/etc/roundcube/config.inc.php"
	}
	desKeyPath := opts.DESKeyPath
	if desKeyPath == "" {
		desKeyPath = "/var/lib/nakpanel/roundcube-des-key"
	}
	phpGroup := opts.PHPGroup
	if phpGroup == "" {
		phpGroup = "www-data"
	}
	return &WebmailProvisioner{
		phpFPMVersion: opts.PHPFPMVersion, runtimeResolver: opts.RuntimeResolver,
		availableDir: availableDir, enabledDir: enabledDir, roundcubeRoot: root,
		roundcubeConfigPath: roundcubeConfigPath, desKeyPath: desKeyPath, phpGroup: phpGroup,
		reloader: opts.Reloader, mailTLSHostname: strings.TrimSpace(opts.MailTLSHostname),
		tlsHostname: site.NormalizeDomain(opts.TLSHostname), tlsCertPath: opts.TLSCertPath, tlsKeyPath: opts.TLSKeyPath,
	}
}

func (p *WebmailProvisioner) ConfigureWebmail(ctx context.Context, req types.ConfigureWebmailReq) (types.ConfigureWebmailResult, error) {
	if _, err := p.internalRuntime(); err != nil {
		return types.ConfigureWebmailResult{}, err
	}
	if p.mailTLSHostname != "" && site.ValidateDomain(p.mailTLSHostname) != nil {
		return types.ConfigureWebmailResult{}, errors.New("invalid mail TLS hostname")
	}
	normalized, err := normalizeWebmailRequest(req, p.roundcubeRoot)
	if err != nil {
		return types.ConfigureWebmailResult{}, err
	}
	if p.autoTLS {
		if normalized.Hostname == p.mailTLSHostname {
			return types.ConfigureWebmailResult{}, errors.New("hostname is reserved for the mail server")
		}
		if normalized.Hostname == p.tlsHostname {
			// The shared endpoint belongs to the operator and has no tenant-controlled paths.
			route := serviceTLSRoute(normalized.Hostname)
			return types.ConfigureWebmailResult{Hostname: normalized.Hostname, ConfigPath: route, EnabledPath: route}, nil
		}
	}
	rendered, err := p.renderWebmailConfig(normalized, false, "", "")
	if err != nil {
		return types.ConfigureWebmailResult{}, err
	}
	if p.tlsHostname != "" {
		if site.ValidateDomain(p.tlsHostname) != nil {
			return types.ConfigureWebmailResult{}, errors.New("invalid webmail TLS hostname")
		}
		if p.mailTLSHostname == "" {
			return types.ConfigureWebmailResult{}, errors.New("shared webmail requires a mail TLS hostname")
		}
		if normalized.Hostname == p.tlsHostname {
			for _, path := range []string{p.tlsCertPath, p.tlsKeyPath} {
				if !filepath.IsAbs(path) || strings.ContainsAny(path, "\x00\r\n\t ;{}") {
					return types.ConfigureWebmailResult{}, errors.New("invalid webmail TLS certificate path")
				}
			}
			cert, err := os.ReadFile(p.tlsCertPath)
			if err != nil {
				return types.ConfigureWebmailResult{}, errors.New("webmail TLS certificate is unavailable")
			}
			key, err := os.ReadFile(p.tlsKeyPath)
			if err != nil {
				return types.ConfigureWebmailResult{}, errors.New("webmail TLS key is unavailable")
			}
			defer clear(key)
			if _, err = (certificates.Validator{}).ValidateFullChain(normalized.Hostname, cert, key); err != nil {
				return types.ConfigureWebmailResult{}, fmt.Errorf("validate webmail TLS: %w", err)
			}
			rendered, err = p.renderWebmailConfig(normalized, true, p.tlsCertPath, p.tlsKeyPath)
			if err != nil {
				return types.ConfigureWebmailResult{}, err
			}
		}
	}
	configPath := filepath.Join(p.availableDir, normalized.Hostname+".conf")
	enabledPath := filepath.Join(p.enabledDir, normalized.Hostname+".conf")
	siteConfigMutationMu.Lock()
	defer siteConfigMutationMu.Unlock()
	snapshots, err := snapshotFiles([]string{configPath, enabledPath})
	if err != nil {
		return types.ConfigureWebmailResult{}, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = restoreSnapshots(snapshots)
		}
	}()
	if err := writeFileAtomic(configPath, []byte(rendered), 0o644); err != nil {
		return types.ConfigureWebmailResult{}, fmt.Errorf("write webmail nginx config: %w", err)
	}
	if err := ensureSymlink(configPath, enabledPath); err != nil {
		return types.ConfigureWebmailResult{}, fmt.Errorf("enable webmail nginx config: %w", err)
	}
	if p.mailTLSHostname != "" {
		if err := p.writeRoundcubeConfig(); err != nil {
			return types.ConfigureWebmailResult{}, err
		}
	}
	if p.reloader != nil {
		if err := p.reloader.ReloadService(ctx, "nginx"); err != nil {
			return types.ConfigureWebmailResult{}, err
		}
	}
	committed = true
	return types.ConfigureWebmailResult{Hostname: normalized.Hostname, ConfigPath: configPath, EnabledPath: enabledPath}, nil
}

// writeRoundcubeConfig points Roundcube at the local Stalwart IMAP/SMTP
// listeners so webmail authenticates against provisioned mailboxes. The DES
// session key is generated once and reused; the rendered file is readable by
// the PHP pool group only.
func (p *WebmailProvisioner) writeRoundcubeConfig() error {
	if site.ValidateDomain(p.mailTLSHostname) != nil {
		return errors.New("invalid mail TLS hostname")
	}
	desKey, err := p.ensureDESKey()
	if err != nil {
		return err
	}
	rendered := RenderRoundcubeConfig(desKey, p.mailTLSHostname)
	if current, readErr := os.ReadFile(p.roundcubeConfigPath); readErr == nil && string(current) == rendered {
		return nil
	}
	if err := writeFileAtomic(p.roundcubeConfigPath, []byte(rendered), 0o640); err != nil {
		return fmt.Errorf("write roundcube config: %w", err)
	}
	if group, lookupErr := user.LookupGroup(p.phpGroup); lookupErr == nil {
		if gid, parseErr := strconv.Atoi(group.Gid); parseErr == nil {
			if err := os.Chown(p.roundcubeConfigPath, 0, gid); err != nil {
				return fmt.Errorf("chown roundcube config: %w", err)
			}
		}
	}
	return nil
}

func (p *WebmailProvisioner) ensureDESKey() (string, error) {
	data, err := os.ReadFile(p.desKeyPath)
	if err == nil && len(strings.TrimSpace(string(data))) == 24 {
		return strings.TrimSpace(string(data)), nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	raw := make([]byte, 18)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	key := base64.RawStdEncoding.EncodeToString(raw)[:24]
	if err := writeFileAtomic(p.desKeyPath, []byte(key), 0o600); err != nil {
		return "", fmt.Errorf("write roundcube des key: %w", err)
	}
	return key, nil
}

func RenderRoundcubeConfig(desKey, tlsHostname string) string {
	if site.ValidateDomain(tlsHostname) != nil {
		return ""
	}
	sslOptions := fmt.Sprintf("['ssl' => ['verify_peer' => true, 'verify_peer_name' => true, 'allow_self_signed' => false, 'peer_name' => '%s']]", tlsHostname)
	return fmt.Sprintf(`<?php
// Managed by nakpanel (configure_webmail). Do not edit: regenerated from panel intent.
include_once("/etc/roundcube/debian-db-roundcube.php");
$config['force_https'] = true;
$config['session_secure'] = true;
$config['imap_host'] = 'ssl://127.0.0.1:993';
$config['smtp_host'] = 'tls://127.0.0.1:587';
$config['smtp_user'] = '%%u';
$config['smtp_pass'] = '%%p';
$config['des_key'] = '%s';
$config['product_name'] = 'Nakpanel Webmail';
$config['plugins'] = [];
$config['support_url'] = '';
$config['imap_conn_options'] = %s;
$config['smtp_conn_options'] = %s;
`, desKey, sslOptions, sslOptions)
}

func renderWebmailNginxConfig(req types.ConfigureWebmailReq, shared string) string {
	action := "503"
	if site.ValidateDomain(shared) == nil {
		action = "302 https://" + shared + "/"
	}
	return fmt.Sprintf(`server {
    listen 80;
    listen [::]:80;
    server_name %s;
    return %s;
}
`, req.Hostname, action)
}

func renderWebmailTLSNginxConfig(req types.ConfigureWebmailReq, certPath, keyPath string) string {
	return renderWebmailTLSNginxConfigWithSocket(req, certPath, keyPath, distroPHPRuntime("8.5").ManagedSocket, "")
}
func renderWebmailTLSNginxConfigWithSocket(req types.ConfigureWebmailReq, certPath, keyPath, socket, challenge string) string {
	return fmt.Sprintf(`server {
    listen 80;
    listen [::]:80;
    server_name %[1]s;
%[6]s    location / { return 301 https://%[1]s$request_uri; }
}
server {
    listen 443 ssl;
    listen [::]:443 ssl;
    server_name %[1]s;
    ssl_certificate %[3]s;
    ssl_certificate_key %[4]s;
    ssl_protocols TLSv1.2 TLSv1.3;
    add_header X-Nakpanel-Webmail roundcube always;
    add_header Strict-Transport-Security "max-age=31536000" always;
    location ~* ^/(config|temp|logs|installer|bin|SQL|vendor)(/|$) { deny all; }
    root %[2]s;
    index index.php index.html;
    location / {
        try_files $uri $uri/ /index.php?$query_string;
    }
    location ~ \.php$ {
        include snippets/fastcgi-php.conf;
        fastcgi_pass unix:%[5]s;
    }
}
`, req.Hostname, req.RoundcubeRoot, certPath, keyPath, socket, challenge)
}

func (p *WebmailProvisioner) internalRuntime() (PHPRuntimeDescriptor, error) {
	version := p.phpFPMVersion
	if version == "" {
		version = "8.5"
	}
	if version != "8.5" {
		return PHPRuntimeDescriptor{}, errors.New("internal PHP version must be 8.5")
	}
	return resolvePHPRuntime(p.runtimeResolver, version)
}
func (p *WebmailProvisioner) renderWebmailConfig(req types.ConfigureWebmailReq, tls bool, cert, key string) (string, error) {
	runtime, err := p.internalRuntime()
	if err != nil {
		return "", err
	}
	if tls {
		return renderWebmailTLSNginxConfigWithSocket(req, cert, key, runtime.ManagedSocket, ""), nil
	}
	return renderWebmailNginxConfig(req, p.tlsHostname), nil
}

func normalizeWebmailRequest(req types.ConfigureWebmailReq, defaultRoot string) (types.ConfigureWebmailReq, error) {
	req.Domain = site.NormalizeDomain(req.Domain)
	if req.Hostname == "" && req.Domain != "" {
		req.Hostname = "webmail." + req.Domain
	}
	req.Hostname = site.NormalizeDomain(req.Hostname)
	if req.RoundcubeRoot == "" {
		req.RoundcubeRoot = defaultRoot
	}
	if err := site.ValidateDomain(req.Domain); err != nil {
		return types.ConfigureWebmailReq{}, err
	}
	if err := site.ValidateDomain(req.Hostname); err != nil {
		return types.ConfigureWebmailReq{}, err
	}
	if !strings.HasSuffix(req.Hostname, "."+req.Domain) && req.Hostname != "webmail."+req.Domain {
		return types.ConfigureWebmailReq{}, fmt.Errorf("webmail hostname %q is outside domain %q", req.Hostname, req.Domain)
	}
	return req, nil
}

type DNSProvisionerOptions struct {
	ZoneDir         string
	IncludeDir      string
	AggregatePath   string
	ValidatorRunner CommandRunner
	Reloader        SiteServiceReloader
}

type DNSProvisioner struct {
	zoneDir         string
	includeDir      string
	aggregatePath   string
	validatorRunner CommandRunner
	reloader        SiteServiceReloader
}

func (p *DNSProvisioner) DNSZoneDrift(req types.ConfigureDNSZoneReq) (bool, error) {
	normalized, err := normalizeDNSZoneRequest(req, p.zoneDir)
	if err != nil {
		return false, err
	}
	zonePath := dnsMasterPath(normalized)
	includePath := filepath.Join(p.includeDir, normalized.Domain+".conf")
	if normalized.Mode == "disabled" {
		for _, path := range []string{zonePath, includePath} {
			if _, statErr := os.Lstat(path); statErr == nil {
				return true, nil
			} else if !os.IsNotExist(statErr) {
				return false, statErr
			}
		}
		return false, nil
	}
	checks := []struct {
		path string
		want []byte
	}{{includePath, []byte(RenderDNSZoneIncludeRequest(normalized, zonePath))}}
	if normalized.Mode == "primary" {
		checks = append(checks, struct {
			path string
			want []byte
		}{zonePath, []byte(RenderDNSZone(normalized))})
	}
	for _, check := range checks {
		got, readErr := os.ReadFile(check.path)
		if os.IsNotExist(readErr) {
			return true, nil
		}
		if readErr != nil {
			return false, readErr
		}
		if !bytes.Equal(got, check.want) {
			return true, nil
		}
	}
	entries, err := os.ReadDir(p.includeDir)
	if err != nil {
		return false, err
	}
	var paths []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".conf") {
			paths = append(paths, filepath.Join(p.includeDir, entry.Name()))
		}
	}
	sort.Strings(paths)
	got, err := os.ReadFile(p.aggregatePath)
	if os.IsNotExist(err) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return !bytes.Equal(got, []byte(RenderDNSAggregateInclude(paths))), nil
}

func NewDNSProvisioner(opts DNSProvisionerOptions) *DNSProvisioner {
	zoneDir := opts.ZoneDir
	if zoneDir == "" {
		zoneDir = "/etc/bind/nakpanel/zones"
	}
	includeDir := opts.IncludeDir
	if includeDir == "" {
		includeDir = "/etc/bind/nakpanel/zones.d"
	}
	aggregatePath := opts.AggregatePath
	if aggregatePath == "" {
		aggregatePath = "/etc/bind/nakpanel/named.conf"
	}
	validator := opts.ValidatorRunner
	if validator == nil {
		validator = ExecRunner{}
	}
	return &DNSProvisioner{
		zoneDir:         zoneDir,
		includeDir:      includeDir,
		aggregatePath:   aggregatePath,
		validatorRunner: validator,
		reloader:        opts.Reloader,
	}
}

func (p *DNSProvisioner) ConfigureDNSZone(ctx context.Context, req types.ConfigureDNSZoneReq) (_ types.ConfigureDNSZoneResult, err error) {
	dnsConfigMutationMu.Lock()
	defer dnsConfigMutationMu.Unlock()
	normalized, err := normalizeDNSZoneRequest(req, p.zoneDir)
	if err != nil {
		return types.ConfigureDNSZoneResult{}, err
	}
	zonePath := dnsMasterPath(normalized)
	includePath := filepath.Join(p.includeDir, normalized.Domain+".conf")
	revisionPath := filepath.Join(p.includeDir, normalized.Domain+".nakpanel-revision.json")
	var revision dnsAppliedRevision
	tracked := normalized.SiteID > 0 && normalized.ZoneID > 0 && normalized.DesiredRevision > 0
	if tracked {
		revision, err = dnsRevisionForRequest(normalized)
		if err != nil {
			return types.ConfigureDNSZoneResult{}, err
		}
		if err = checkDNSAppliedRevision(revisionPath, revision); err != nil {
			return types.ConfigureDNSZoneResult{}, err
		}
	}
	if normalized.DNSSEC {
		if err := prepareDNSKeys(normalized.ZoneID); err != nil {
			return types.ConfigureDNSZoneResult{}, err
		}
	}
	snapshots, err := snapshotFiles([]string{zonePath, includePath, p.aggregatePath, revisionPath})
	if err != nil {
		return types.ConfigureDNSZoneResult{}, err
	}
	reloadAttempted := false
	defer func() {
		if err == nil {
			return
		}
		_ = restoreSnapshots(snapshots)
		if reloadAttempted && p.reloader != nil {
			_ = p.reloader.ReloadService(context.Background(), "named.service")
		}
	}()
	switch normalized.Mode {
	case "disabled":
		for _, path := range []string{zonePath, includePath} {
			if removeErr := os.Remove(path); removeErr != nil && !os.IsNotExist(removeErr) {
				return types.ConfigureDNSZoneResult{}, fmt.Errorf("disable DNS zone: %w", removeErr)
			}
		}
	case "secondary":
		if removeErr := os.Remove(zonePath); removeErr != nil && !os.IsNotExist(removeErr) {
			return types.ConfigureDNSZoneResult{}, fmt.Errorf("remove primary DNS zone file: %w", removeErr)
		}
		if err := writeFileAtomic(includePath, []byte(RenderDNSZoneIncludeRequest(normalized, zonePath)), 0o644); err != nil {
			return types.ConfigureDNSZoneResult{}, fmt.Errorf("write secondary DNS include: %w", err)
		}
	default:
		if normalized.DNSSEC {
			if err := resetInactiveSigner(zonePath, includePath); err != nil {
				return types.ConfigureDNSZoneResult{}, err
			}
		}
		if err := writeFileAtomic(zonePath, []byte(RenderDNSZone(normalized)), 0o644); err != nil {
			return types.ConfigureDNSZoneResult{}, fmt.Errorf("write dns zone: %w", err)
		}
		if err := writeFileAtomic(includePath, []byte(RenderDNSZoneIncludeRequest(normalized, zonePath)), 0o644); err != nil {
			return types.ConfigureDNSZoneResult{}, fmt.Errorf("write dns include: %w", err)
		}
	}
	if err := p.writeAggregateDNSIncludes(); err != nil {
		return types.ConfigureDNSZoneResult{}, err
	}
	if normalized.Mode == "primary" {
		if err := p.validateDNSZone(ctx, normalized.Domain, zonePath); err != nil {
			return types.ConfigureDNSZoneResult{}, err
		}
	}
	if err := p.validateDNSConfig(ctx); err != nil {
		return types.ConfigureDNSZoneResult{}, err
	}
	if p.reloader != nil {
		reloadAttempted = true
		if err := p.reloader.ReloadService(ctx, "named.service"); err != nil {
			return types.ConfigureDNSZoneResult{}, err
		}
	}
	if normalized.Mode == "disabled" {
		if err := os.Remove(revisionPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return types.ConfigureDNSZoneResult{}, errors.New("DNS revision marker could not be removed")
		}
		zonePath, includePath = "", ""
	} else if tracked {
		data, err := json.Marshal(revision)
		if err != nil {
			return types.ConfigureDNSZoneResult{}, err
		}
		if err := writeFileAtomic(revisionPath, data, 0600); err != nil {
			return types.ConfigureDNSZoneResult{}, errors.New("DNS revision marker could not be persisted")
		}
	}
	return types.ConfigureDNSZoneResult{
		Domain: normalized.Domain, ZonePath: zonePath, IncludePath: includePath,
		Serial: normalized.Serial, DesiredRevision: normalized.DesiredRevision, Mode: normalized.Mode,
	}, nil
}

func RenderDNSZone(req types.ConfigureDNSZoneReq) string {
	header := fmt.Sprintf(`$ORIGIN %[1]s.
$TTL %[4]d
@ IN SOA %[2]s. %[3]s. (
    %[5]d
    %[6]d
    %[7]d
    %[8]d
    %[9]d
)
`, req.Domain, strings.TrimSuffix(req.SOA.PrimaryNameserver, "."),
		strings.TrimSuffix(req.SOA.ResponsibleMailbox, "."), req.SOA.DefaultTTL,
		req.Serial, req.SOA.RefreshSeconds, req.SOA.RetrySeconds,
		req.SOA.ExpireSeconds, req.SOA.MinimumTTL)
	var builder strings.Builder
	builder.WriteString(header)
	for _, record := range req.Records {
		host := strings.TrimSpace(record.Host)
		if host == "" {
			host = "@"
		}
		value := strings.TrimSpace(record.Value)
		switch record.Type {
		case "CNAME", "MX", "NS", "SRV":
			if !strings.HasSuffix(value, ".") {
				value += "."
			}
		case "TXT":
			value = renderTXTValue(value)
		}
		switch record.Type {
		case "MX":
			fmt.Fprintf(&builder, "%s %d IN MX %d %s\n", host, record.TTL, record.Priority, value)
		case "SRV":
			fmt.Fprintf(&builder, "%s %d IN SRV %d %d %d %s\n", host, record.TTL, record.Priority, record.Weight, record.Port, value)
		default:
			fmt.Fprintf(&builder, "%s %d IN %s %s\n", host, record.TTL, record.Type, value)
		}
	}
	return builder.String()
}

// renderTXTValue splits long TXT data into quoted 255-octet character-strings
// as RFC 1035 requires — DKIM public keys routinely exceed one string.
func renderTXTValue(value string) string {
	escaped := strings.ReplaceAll(value, `"`, `\"`)
	if len(escaped) <= 255 {
		return `"` + escaped + `"`
	}
	var chunks []string
	for len(escaped) > 0 {
		size := min(255, len(escaped))
		// Never split immediately after a backslash: it would break the escape.
		for size > 1 && escaped[size-1] == '\\' {
			size--
		}
		chunks = append(chunks, `"`+escaped[:size]+`"`)
		escaped = escaped[size:]
	}
	return strings.Join(chunks, " ")
}

func RenderDNSZoneInclude(domain string, zonePath string) string {
	return RenderDNSZoneIncludeRequest(types.ConfigureDNSZoneReq{Domain: domain, Mode: "primary"}, zonePath)
}

func RenderDNSZoneIncludeRequest(req types.ConfigureDNSZoneReq, zonePath string) string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "zone %q {\n", req.Domain)
	if req.Mode == "secondary" {
		fmt.Fprintf(&builder, "    type slave;\n    file %q;\n    allow-transfer { none; };\n    masters {\n", "/var/cache/bind/nakpanel-secondary-"+req.Domain)
		for _, primary := range req.UpstreamPrimaries {
			fmt.Fprintf(&builder, "        %s;\n", primary)
		}
		builder.WriteString("    };\n")
	} else {
		fmt.Fprintf(&builder, "    type master;\n    file %q;\n", zonePath)
		if req.DNSSEC {
			fmt.Fprintf(&builder, "    inline-signing yes;\n    dnssec-policy default;\n    key-directory %q;\n", filepath.Dir(zonePath))
		}
		if len(req.TransferCIDRs) == 0 {
			builder.WriteString("    allow-transfer { none; };\n")
		} else {
			var peers []string
			for _, cidr := range req.TransferCIDRs {
				ip, network, err := net.ParseCIDR(cidr)
				if err == nil {
					if ones, bits := network.Mask.Size(); ones == bits {
						peers = append(peers, ip.String())
					}
				}
			}
			if len(peers) > 0 {
				fmt.Fprintf(&builder, "    notify yes;\n    also-notify { %s; };\n", strings.Join(peers, "; "))
			}
			builder.WriteString("    allow-transfer {\n")
			for _, cidr := range req.TransferCIDRs {
				fmt.Fprintf(&builder, "        %s;\n", cidr)
			}
			builder.WriteString("    };\n")
		}
	}
	builder.WriteString("};\n")
	return builder.String()
}

func RenderDNSAggregateInclude(paths []string) string {
	var builder strings.Builder
	builder.WriteString("// Generated by nakpanel. Include this file from /etc/bind/named.conf.local.\n")
	for _, includePath := range paths {
		builder.WriteString(fmt.Sprintf("include \"%s\";\n", includePath))
	}
	return builder.String()
}

func (p *DNSProvisioner) writeAggregateDNSIncludes() error {
	entries, err := os.ReadDir(p.includeDir)
	if err != nil {
		return fmt.Errorf("read dns include directory: %w", err)
	}
	paths := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".conf") {
			continue
		}
		paths = append(paths, filepath.Join(p.includeDir, entry.Name()))
	}
	sort.Strings(paths)
	if err := writeFileAtomic(p.aggregatePath, []byte(RenderDNSAggregateInclude(paths)), 0o644); err != nil {
		return fmt.Errorf("write dns aggregate include: %w", err)
	}
	return nil
}

func (p *DNSProvisioner) validateDNSZone(ctx context.Context, domain string, zonePath string) error {
	out, err := p.validatorRunner.Run(ctx, "named-checkzone", domain, zonePath)
	if err != nil {
		return fmt.Errorf("named-checkzone %q: %w: %s", domain, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (p *DNSProvisioner) validateDNSConfig(ctx context.Context) error {
	out, err := p.validatorRunner.Run(ctx, "named-checkconf", p.aggregatePath)
	if err != nil {
		return fmt.Errorf("named-checkconf: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func normalizeDNSZoneRequest(req types.ConfigureDNSZoneReq, defaultZoneDir string) (types.ConfigureDNSZoneReq, error) {
	req.Domain = site.NormalizeDomain(req.Domain)
	req.Address = strings.TrimSpace(req.Address)
	req.IPv6Address = strings.TrimSpace(req.IPv6Address)
	req.Mode = strings.ToLower(strings.TrimSpace(req.Mode))
	if req.Mode == "" {
		req.Mode = "primary"
	}
	if req.DNSSEC && (req.Mode != "primary" || req.ZoneID <= 0 || req.SiteID <= 0 || req.DesiredRevision <= 0) {
		return types.ConfigureDNSZoneReq{}, errors.New("DNSSEC requires a tracked primary zone")
	}
	if req.ZoneDir == "" {
		req.ZoneDir = defaultZoneDir
	}
	if req.Serial == 0 {
		req.Serial = time.Now().UTC().Unix()
	}
	if err := site.ValidateDomain(req.Domain); err != nil {
		return types.ConfigureDNSZoneReq{}, err
	}
	if req.Mode != "primary" && req.Mode != "secondary" && req.Mode != "disabled" {
		return types.ConfigureDNSZoneReq{}, fmt.Errorf("invalid DNS zone mode %q", req.Mode)
	}
	if req.Mode == "primary" {
		if ip := net.ParseIP(req.Address); ip == nil || ip.To4() == nil {
			return types.ConfigureDNSZoneReq{}, fmt.Errorf("invalid dns address %q", req.Address)
		}
	}
	if req.IPv6Address != "" {
		if ip := net.ParseIP(req.IPv6Address); ip == nil || ip.To4() != nil {
			return types.ConfigureDNSZoneReq{}, fmt.Errorf("invalid DNS IPv6 address %q", req.IPv6Address)
		}
	}
	if req.Mode == "secondary" && len(req.UpstreamPrimaries) == 0 {
		return types.ConfigureDNSZoneReq{}, errors.New("secondary DNS zones require an upstream primary")
	}
	for _, primary := range req.UpstreamPrimaries {
		if net.ParseIP(strings.TrimSpace(primary)) == nil {
			return types.ConfigureDNSZoneReq{}, fmt.Errorf("invalid upstream primary %q", primary)
		}
	}
	for _, value := range req.TransferCIDRs {
		if _, _, err := net.ParseCIDR(strings.TrimSpace(value)); err != nil {
			return types.ConfigureDNSZoneReq{}, fmt.Errorf("invalid transfer CIDR %q", value)
		}
	}
	if req.SOA.PrimaryNameserver == "" {
		req.SOA = types.DNSSOASettings{
			PrimaryNameserver:  "ns1." + req.Domain,
			ResponsibleMailbox: "hostmaster." + req.Domain,
			SerialFormat:       "unix", DefaultTTL: 3600, RefreshSeconds: 3600,
			RetrySeconds: 900, ExpireSeconds: 604800, MinimumTTL: 300,
		}
	}
	for name, value := range map[string]string{
		"primary nameserver":  req.SOA.PrimaryNameserver,
		"responsible mailbox": req.SOA.ResponsibleMailbox,
	} {
		value = strings.TrimSuffix(strings.TrimSpace(value), ".")
		if err := site.ValidateDomain(value); err != nil {
			return types.ConfigureDNSZoneReq{}, fmt.Errorf("invalid SOA %s: %w", name, err)
		}
	}
	if req.SOA.DefaultTTL < 60 || req.SOA.DefaultTTL > 86400 ||
		req.SOA.RefreshSeconds < 300 || req.SOA.RefreshSeconds > 86400 ||
		req.SOA.RetrySeconds < 60 || req.SOA.RetrySeconds > 86400 ||
		req.SOA.ExpireSeconds < 86400 || req.SOA.ExpireSeconds > 2419200 ||
		req.SOA.MinimumTTL < 60 || req.SOA.MinimumTTL > 86400 {
		return types.ConfigureDNSZoneReq{}, errors.New("invalid SOA timing values")
	}
	if req.Mode != "primary" && len(req.Records) > 0 {
		return types.ConfigureDNSZoneReq{}, errors.New("non-primary DNS zones cannot carry authoritative records")
	}
	if req.Mode == "disabled" {
		req.Records = nil
	}
	if req.Mode == "primary" && net.ParseIP(req.Address) == nil {
		return types.ConfigureDNSZoneReq{}, fmt.Errorf("invalid dns address %q", req.Address)
	}
	for i := range req.Records {
		if err := validateDNSRecordAtAgent(req.Records[i]); err != nil {
			return types.ConfigureDNSZoneReq{}, err
		}
	}
	recordsByHost := make(map[string]map[string]struct{})
	recordCountByHost := make(map[string]int)
	for _, record := range req.Records {
		host := strings.ToLower(strings.TrimSpace(record.Host))
		if host == "" {
			host = "@"
		}
		recordType := strings.ToUpper(strings.TrimSpace(record.Type))
		if recordType == "CNAME" && host == "@" {
			return types.ConfigureDNSZoneReq{}, errors.New("a CNAME record cannot be created at the zone apex")
		}
		if recordsByHost[host] == nil {
			recordsByHost[host] = map[string]struct{}{}
		}
		recordsByHost[host][recordType] = struct{}{}
		recordCountByHost[host]++
	}
	for host, recordTypes := range recordsByHost {
		if _, hasCNAME := recordTypes["CNAME"]; hasCNAME &&
			(len(recordTypes) > 1 || recordCountByHost[host] > 1) {
			return types.ConfigureDNSZoneReq{}, fmt.Errorf("CNAME record at %q cannot coexist with another record", host)
		}
	}
	return req, nil
}

var (
	// dnsHostRE permits an apex ("@") or a relative owner name. Underscore is
	// allowed because DKIM/DMARC owners are "_dmarc" / "nak1._domainkey". No
	// whitespace or control characters, so a Host can never inject an extra
	// zone line.
	dnsHostRE   = regexp.MustCompile(`^(@|[A-Za-z0-9_](?:[A-Za-z0-9._-]*[A-Za-z0-9_-])?)$`)
	dnsTargetRE = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9.-]*[A-Za-z0-9])?\.?$`)
)

// validateDNSRecordAtAgent re-validates every record field at the agent
// boundary instead of trusting the control plane. named-checkzone catches
// syntax but not intent, so a syntactically valid injected record (e.g. an
// extra NS/A from a newline in Host) would otherwise be served. This mirrors
// the control-plane normalizeDNSRecord.
func validateDNSRecordAtAgent(record types.DNSRecord) error {
	if record.TTL < 60 || record.TTL > 86400 {
		return errors.New("DNS record TTL is invalid")
	}
	host := strings.TrimSpace(record.Host)
	if host == "" {
		host = "@"
	}
	if len(host) > 253 || strings.ContainsAny(host, "\n\r\x00 \t") || !dnsHostRE.MatchString(host) {
		return fmt.Errorf("invalid DNS record host %q", record.Host)
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return errors.New("DNS record host contains an invalid label")
		}
	}
	value := strings.TrimSpace(record.Value)
	if strings.ContainsAny(value, "\n\r\x00") {
		return errors.New("DNS record value contains control characters")
	}
	switch record.Type {
	case "A":
		if ip := net.ParseIP(value); ip == nil || ip.To4() == nil {
			return errors.New("invalid A record")
		}
	case "AAAA":
		if ip := net.ParseIP(value); ip == nil || ip.To4() != nil {
			return errors.New("invalid AAAA record")
		}
	case "CNAME":
		if host == "@" {
			return errors.New("a CNAME record cannot be created at the zone apex")
		}
		if len(value) > 253 || !dnsTargetRE.MatchString(value) {
			return errors.New("CNAME requires a valid target host")
		}
	case "MX":
		if record.Priority < 0 || record.Priority > 65535 {
			return errors.New("MX priority is invalid")
		}
		if len(value) > 253 || !dnsTargetRE.MatchString(value) {
			return errors.New("MX requires a valid target host")
		}
	case "NS":
		if len(value) > 253 || !dnsTargetRE.MatchString(value) {
			return errors.New("NS requires a valid target host")
		}
	case "SRV":
		if record.Priority < 0 || record.Priority > 65535 ||
			record.Weight < 0 || record.Weight > 65535 ||
			record.Port < 1 || record.Port > 65535 {
			return errors.New("SRV priority, weight, or port is invalid")
		}
		labels := strings.Split(strings.ToLower(host), ".")
		if len(labels) < 2 || len(labels[0]) <= 1 || len(labels[1]) <= 1 ||
			!strings.HasPrefix(labels[0], "_") || !strings.HasPrefix(labels[1], "_") {
			return errors.New("SRV host must use the _service._protocol form")
		}
		if len(value) > 253 || !dnsTargetRE.MatchString(value) {
			return errors.New("SRV requires a valid target host")
		}
	case "CAA":
		match := regexp.MustCompile(`^([0-9]{1,3})\s+(issue|issuewild|iodef)\s+"[^"\r\n]+"$`).FindStringSubmatch(value)
		if len(match) != 4 {
			return errors.New("invalid CAA record")
		}
		flags, _ := strconv.Atoi(match[1])
		if flags > 255 {
			return errors.New("CAA flags are invalid")
		}
	case "DS":
		match := regexp.MustCompile(`^([0-9]{1,5})\s+([0-9]{1,3})\s+([124])\s+([A-Fa-f0-9]+)$`).FindStringSubmatch(value)
		if len(match) != 5 {
			return errors.New("invalid DS record")
		}
		keyTag, _ := strconv.Atoi(match[1])
		algorithm, _ := strconv.Atoi(match[2])
		if keyTag > 65535 || algorithm < 1 || algorithm > 255 {
			return errors.New("DS key tag or algorithm is invalid")
		}
		digestType, _ := strconv.Atoi(match[3])
		if len(match[4]) != map[int]int{1: 40, 2: 64, 4: 96}[digestType] {
			return errors.New("invalid DS digest length")
		}
	case "TXT":
		if len(value) == 0 || len(value) > 4096 {
			return errors.New("TXT value length is invalid")
		}
	default:
		return fmt.Errorf("unsupported DNS record type %q", record.Type)
	}
	return nil
}

type ReconciliationProvisioner struct {
	sites interface {
		CreateSite(context.Context, types.CreateSiteReq) error
	}
	webmail interface {
		ConfigureWebmail(context.Context, types.ConfigureWebmailReq) (types.ConfigureWebmailResult, error)
	}
	dns interface {
		ConfigureDNSZone(context.Context, types.ConfigureDNSZoneReq) (types.ConfigureDNSZoneResult, error)
	}
	dnsDrift interface {
		DNSZoneDrift(types.ConfigureDNSZoneReq) (bool, error)
	}
	runtime interface {
		ApplySiteRuntime(context.Context, types.ApplySiteRuntimeReq) error
		SiteRuntimeDrift(context.Context, types.ApplySiteRuntimeReq) (bool, error)
	}
	databases interface {
		DatabaseExists(context.Context, string) (bool, error)
	}
}

type CommandDatabaseDriftChecker struct{}

func (CommandDatabaseDriftChecker) DatabaseExists(ctx context.Context, name string) (bool, error) {
	if !phase6DBIdentifierRE.MatchString(name) {
		return false, errors.New("invalid database name")
	}
	out, err := exec.CommandContext(ctx, "mariadb", "--batch", "--skip-column-names", "-e", "SELECT COUNT(*) FROM information_schema.schemata WHERE schema_name='"+name+"'").CombinedOutput()
	if err != nil {
		return false, fmt.Errorf("inspect database: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)) == "1", nil
}

func NewReconciliationProvisioner(siteProvisioner interface {
	CreateSite(context.Context, types.CreateSiteReq) error
}, webmail interface {
	ConfigureWebmail(context.Context, types.ConfigureWebmailReq) (types.ConfigureWebmailResult, error)
}, dns interface {
	ConfigureDNSZone(context.Context, types.ConfigureDNSZoneReq) (types.ConfigureDNSZoneResult, error)
}, extras ...any) *ReconciliationProvisioner {
	p := &ReconciliationProvisioner{sites: siteProvisioner, webmail: webmail, dns: dns}
	if x, ok := dns.(interface {
		DNSZoneDrift(types.ConfigureDNSZoneReq) (bool, error)
	}); ok {
		p.dnsDrift = x
	}
	for _, extra := range extras {
		if x, ok := extra.(interface {
			ApplySiteRuntime(context.Context, types.ApplySiteRuntimeReq) error
			SiteRuntimeDrift(context.Context, types.ApplySiteRuntimeReq) (bool, error)
		}); ok {
			p.runtime = x
		}
		if x, ok := extra.(interface {
			DatabaseExists(context.Context, string) (bool, error)
		}); ok {
			p.databases = x
		}
	}
	return p
}

func (p *ReconciliationProvisioner) ReconcileSystem(ctx context.Context, req types.ReconcileSystemReq) (types.ReconcileSystemResult, error) {
	result := types.ReconcileSystemResult{SitesTotal: len(req.Sites)}
	for _, siteReq := range req.Sites {
		item := types.ReconcileResourceResult{ResourceType: "site", ResourceID: siteReq.SiteID, CustomerID: siteReq.CustomerID, SubscriptionID: siteReq.SubscriptionID, Name: siteReq.Domain, Outcome: "unchanged"}
		var itemErr error
		if siteReq.HostingMode == types.PHPHostingModeManaged {
			// Active managed runtime belongs to the PHP application reconciler.
			if siteReq.State == "suspended" {
				suspender, ok := p.sites.(interface {
					suspendExistingSiteRuntime(context.Context, types.CreateSiteReq, string, string) error
				})
				if !ok {
					itemErr = errors.New("managed PHP suspension is not configured")
				} else {
					item.Outcome = "repaired"
					itemErr = suspender.suspendExistingSiteRuntime(ctx, types.CreateSiteReq{
						SiteID: siteReq.SiteID, SubscriptionID: siteReq.SubscriptionID, Username: siteReq.Username,
						Domain: siteReq.Domain, PHPVersion: siteReq.PHPVersion, SharedAccount: siteReq.SharedAccount,
						Limits: siteReq.Limits,
					}, siteReq.TLSCertPath, siteReq.TLSKeyPath)
				}
			} else if siteReq.State != "active" && siteReq.State != "" {
				itemErr = errors.New("managed PHP reconciliation state is invalid")
			}
		} else if siteReq.State != "" && p.runtime != nil {
			desiredPHP := siteReq.DesiredPHPVersion
			if desiredPHP == "" {
				desiredPHP = siteReq.PHPVersion
			}
			runtimeReq := types.ApplySiteRuntimeReq{SiteID: siteReq.SiteID, Username: siteReq.Username, Domain: siteReq.Domain, SharedAccount: siteReq.SharedAccount, CurrentPHPVersion: siteReq.PHPVersion, DesiredPHPVersion: desiredPHP, State: siteReq.State, HTTPSRedirect: siteReq.HTTPSRedirect, TLSCertPath: siteReq.TLSCertPath, TLSKeyPath: siteReq.TLSKeyPath, Limits: siteReq.Limits}
			var drift bool
			drift, itemErr = p.runtime.SiteRuntimeDrift(ctx, runtimeReq)
			if itemErr == nil && drift {
				item.Outcome = "repaired"
				itemErr = p.runtime.ApplySiteRuntime(ctx, runtimeReq)
			}
		} else if p.sites != nil {
			itemErr = p.sites.CreateSite(ctx, types.CreateSiteReq{Username: siteReq.Username, Domain: siteReq.Domain, PHPVersion: siteReq.PHPVersion, SharedAccount: siteReq.SharedAccount, Limits: siteReq.Limits})
		}
		if itemErr != nil {
			item.Outcome = "failed"
			item.Error = itemErr.Error()
			result.Failed++
			result.Resources = append(result.Resources, item)
			continue
		}
		if siteReq.EnableWebmail && p.webmail != nil {
			if _, err := p.webmail.ConfigureWebmail(ctx, types.ConfigureWebmailReq{Domain: siteReq.Domain, Hostname: "webmail." + site.NormalizeDomain(siteReq.Domain)}); err != nil {
				item.Outcome = "failed"
				item.Error = err.Error()
			}
		}
		if item.Outcome == "failed" {
			result.Failed++
		} else {
			result.SitesOK++
		}
		result.Resources = append(result.Resources, item)
		if siteReq.EnableDNS && p.dns != nil {
			dnsItem := types.ReconcileResourceResult{ResourceType: "dns_zone", ResourceID: siteReq.DNSZoneID, CustomerID: siteReq.CustomerID, SubscriptionID: siteReq.SubscriptionID, Name: siteReq.Domain, Outcome: "unchanged"}
			dnsReq := types.ConfigureDNSZoneReq{ZoneID: siteReq.DNSZoneID, Domain: siteReq.Domain, Address: siteReq.Address, Serial: siteReq.DNSSerial, Records: siteReq.DNSRecords}
			if siteReq.DNSZone != nil {
				dnsReq = *siteReq.DNSZone
			}
			dnsItem.Name = dnsReq.Domain
			drift := true
			if p.dnsDrift != nil {
				drift, itemErr = p.dnsDrift.DNSZoneDrift(dnsReq)
			}
			if itemErr == nil && drift {
				dnsItem.Outcome = "repaired"
				_, itemErr = p.dns.ConfigureDNSZone(ctx, dnsReq)
			}
			if itemErr != nil {
				dnsItem.Outcome = "failed"
				dnsItem.Error = itemErr.Error()
				result.Failed++
			}
			result.Resources = append(result.Resources, dnsItem)
		}
	}
	for _, db := range req.Databases {
		item := types.ReconcileResourceResult{ResourceType: "database", ResourceID: db.DatabaseID, CustomerID: db.CustomerID, SubscriptionID: db.SubscriptionID, Name: db.Name, Outcome: "unchanged"}
		if db.Engine == types.EnginePgSQL {
			if err := hostpg.Verify(ctx, hostpg.Target{DatabaseID: db.DatabaseID, Name: db.Name, Principal: db.Principal}); err != nil {
				item.Outcome = "failed"
				item.Error = err.Error()
			}
		} else if p.databases == nil {
			item.Outcome = "failed"
			item.Error = "database drift checker is not configured"
		} else if exists, err := p.databases.DatabaseExists(ctx, db.Name); err != nil {
			item.Outcome = "failed"
			item.Error = err.Error()
		} else if !exists {
			item.Outcome = "detected_only"
			item.Error = "database is missing and credentials are not recoverable"
		}
		if item.Outcome == "failed" {
			result.Failed++
		} else if item.Outcome == "detected_only" {
			result.Attention++
		}
		result.Resources = append(result.Resources, item)
	}
	return result, nil
}
