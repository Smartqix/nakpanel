package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// RunRestore rebuilds a server from a backup archive. It expects a fresh
// installation (binaries, packages, and services present — the unified
// installer's --fresh path) and must run as root. All system interaction goes
// through the standard CLI tools so the engine works before the panel is up.

type RestoreOptions struct {
	RoundcubeMySQLRuntimeCheck RoundcubeMySQLRuntimeCheck
	SourceProvenanceReview     func() (io.ReadCloser, error)
	Mode                       RestoreMode
	TargetPlatform             *PlatformProvenance
	// ReadyPHPVersions must use the trusted profile, full extension checks and isolated FPM readiness.
	ReadyPHPVersions ReadyPHPCollector
	// RegenerateTargetConfiguration must synchronously regenerate and validate native configuration.
	// Forward migration is unavailable without this capability.
	RegenerateTargetConfiguration func(context.Context) error
	// OpenArchive returns a fresh reader over the archive from the beginning.
	// It is reopened for manifest, full integrity preflight and extraction.
	OpenArchive func() (io.ReadCloser, error)
	Key         []byte
	// PostgresDSN for pg_restore, run as the nakpanel role.
	PostgresDSN string
	// AllowSchemaMismatch proceeds when the archive's migration version is
	// older than the installed one (the operator must run goose up after).
	AllowSchemaMismatch bool
	Log                 func(format string, args ...any)
	// AfterDatabasesRestored runs as root after authenticated archive extraction
	// and SQL imports, before any panel or agent service is started.
	AfterDatabasesRestored func(context.Context, []string) error
}

type RestoreSummary struct {
	NativePending    map[int64]int64 `json:"-"`
	Manifest         Manifest        `json:"manifest"`
	ExtractedEntries int             `json:"extracted_entries"`
	MariaDBRestored  []string        `json:"mariadb_restored,omitempty"`
	UsersCreated     []string        `json:"users_created,omitempty"`
	ServicesStarted  []string        `json:"services_started,omitempty"`
	SchemaMismatch   bool            `json:"schema_mismatch"`
	DurationMS       int64           `json:"duration_ms"`
	Identity         *SystemIdentity `json:"-"`
}

func (o *RestoreOptions) log(format string, args ...any) {
	if o.Log != nil {
		o.Log(format, args...)
	}
}

// restoreStopServices is stopped before touching state; postgres and mariadb
// stay up because the engine restores through them.
var restoreStopServices = []string{
	"nakpanel.service",
	"nakpanel-agent.service",
	"stalwart-mail.service",
	"nginx.service",
	"named.service",
	"nakpanel-proftpd.service",
}

var restoreUnitStartOrder = []string{
	"nakpanel-agent.service",
	"nakpanel.service",
	"nginx.service",
	"named.service",
	"stalwart-mail.service",
	"nakpanel-proftpd.service",
}

var restoreEffectiveUID = os.Geteuid

func RunRestore(ctx context.Context, opts RestoreOptions) (RestoreSummary, error) {
	summary := RestoreSummary{}
	started := time.Now()
	if restoreEffectiveUID() != 0 {
		return summary, errors.New("restore-server must run as root")
	}
	if len(opts.Key) != KeySize {
		return summary, ErrBadKey
	}
	if opts.OpenArchive == nil {
		return summary, errors.New("archive source is required")
	}
	if opts.PostgresDSN == "" {
		opts.PostgresDSN = "postgres:///nakpanel?host=/var/run/postgresql&sslmode=disable"
	}

	// --- Preflight -------------------------------------------------------
	opts.log("step: read archive manifest")
	source, err := opts.OpenArchive()
	if err != nil {
		return summary, err
	}
	manifest, err := ReadManifest(source, opts.Key)
	source.Close()
	if err != nil {
		return summary, fmt.Errorf("read manifest: %w", err)
	}
	if opts.SourceProvenanceReview != nil {
		review, err := opts.SourceProvenanceReview()
		if err != nil {
			return summary, err
		}
		manifest, err = ApplyProvenanceReview(manifest, opts.Mode, review, opts.OpenArchive)
		review.Close()
		if err != nil {
			return summary, err
		}
	}
	summary.Manifest = manifest
	if manifest.KeyFingerprint != "" && manifest.KeyFingerprint != Fingerprint(opts.Key) {
		return summary, fmt.Errorf("archive was encrypted with a different key (archive fingerprint %s)", manifest.KeyFingerprint)
	}

	target := opts.TargetPlatform
	if target == nil {
		observed, err := CollectPlatformProvenance(ctx, opts.PostgresDSN)
		if err != nil {
			return summary, err
		}
		target = &observed
	}
	if opts.ReadyPHPVersions != nil {
		ready, err := opts.ReadyPHPVersions(ctx)
		if err != nil {
			return summary, fmt.Errorf("load trusted ready PHP inventory: %w", err)
		}
		copyTarget := *target
		copyTarget.HostingPHPVersions = ready
		target = &copyTarget
	} else if opts.Mode == RestoreForwardMigration || (manifest.Platform != nil && (len(manifest.Platform.RequiredPHPVersions) > 0 || len(manifest.Platform.ExecutionPHPVersions) > 0 || len(manifest.Platform.HostingPHPVersions) > 0)) {
		return summary, errors.New("restore requires an authoritative ready PHP inventory collector")
	}
	if err := CheckRestoreCompatibility(manifest, *target, opts.Mode); err != nil {
		return summary, err
	}
	if err := CheckRoundcubeRestoreTarget(manifest, *target, opts.Mode); err != nil {
		return summary, err
	}
	if err := CheckRoundcubeMySQLTarget(ctx, manifest, *target, opts.Mode, opts.RoundcubeMySQLRuntimeCheck); err != nil {
		return summary, err
	}
	var roundcubeFPMWasActive bool
	if manifest.RoundcubeMySQL != nil || manifest.RoundcubeSQLitePath != "" {
		roundcubeFPMWasActive, err = checkRoundcubeFPMState(ctx, target.InternalPHPVersion)
		if err != nil {
			return summary, err
		}
	}
	if opts.Mode == RestoreForwardMigration && opts.RegenerateTargetConfiguration == nil {
		return summary, errors.New("forward-migration mutation is not qualified: synchronous target-native regeneration and validation capability is unavailable")
	}
	opts.log("step: check schema versions")
	installedGoose := currentGooseVersion(ctx)
	switch {
	case manifest.GooseVersion > installedGoose && installedGoose > 0:
		return summary, fmt.Errorf("archive schema version %d is newer than the installed migrations (%d); install matching or newer nakpanel binaries first", manifest.GooseVersion, installedGoose)
	case manifest.GooseVersion < installedGoose:
		summary.SchemaMismatch = true
		if !opts.AllowSchemaMismatch {
			return summary, fmt.Errorf("archive schema version %d is older than the installed migrations (%d); rerun with --allow-schema-mismatch and run migrations afterwards", manifest.GooseVersion, installedGoose)
		}
		opts.log("warning: archive schema (%d) is older than installed migrations (%d); run goose up after the restore", manifest.GooseVersion, installedGoose)
	}

	opts.log("step: authenticate complete archive before mutation")
	verifiedSource, err := opts.OpenArchive()
	if err != nil {
		return summary, err
	}
	var dns dnsRestore
	err = checkArchiveIntegrity(verifiedSource, opts.Key, &dns)
	verifiedSource.Close()
	if err != nil {
		return summary, err
	}

	if err := CheckHostingPGTarget(ctx, manifest); err != nil {
		return summary, err
	}
	runtimeReady := nativePreflight(manifest)

	// --- Stop the world (except the database engines) --------------------
	if roundcubeFPMWasActive {
		if err := runQuiet(ctx, "systemctl", "stop", "php"+target.InternalPHPVersion+"-fpm.service"); err != nil {
			return summary, err
		}
	}
	opts.log("step: stop services")
	for _, unit := range restoreStopServices {
		_ = runQuiet(ctx, "systemctl", "stop", unit)
	}
	for _, unit := range enumerateInstanceUnits() {
		if strings.HasPrefix(unit, "nakpanel-native-") {
			if err := stopTargetNative(ctx, unit); err != nil {
				return summary, err
			}
			continue
		}
		_ = runQuiet(ctx, "systemctl", "stop", unit)
	}
	if err := quarantineNativeTarget(opts); err != nil {
		return summary, err
	}

	workDir, err := os.MkdirTemp("/var/lib/nakpanel", ".restore-")
	if err != nil {
		return summary, err
	}
	defer os.RemoveAll(workDir)

	// --- Extraction pass --------------------------------------------------
	opts.log("step: extract archive")
	source, err = opts.OpenArchive()
	if err != nil {
		return summary, err
	}
	defer source.Close()
	reader, err := NewArchiveReader(source, opts.Key)
	if err != nil {
		return summary, err
	}
	var identity SystemIdentity
	var roundcubeSnapshot, roundcubeMySQLDump string
	var pgDumpPath string
	var pg pgExtract
	var mariaDumps []string
	identityApplied := false
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return summary, fmt.Errorf("archive is corrupt: %w", err)
		}
		switch {
		case header.Name == ManifestName:
			if _, err := io.Copy(io.Discard, reader); err != nil {
				return summary, err
			}
		case header.Name == UsersEntryName:
			if err := json.NewDecoder(io.LimitReader(reader, 4<<20)).Decode(&identity); err != nil {
				return summary, fmt.Errorf("users.json is corrupt: %w", err)
			}
			created, err := applySystemIdentity(ctx, identity, opts.log)
			if err != nil {
				return summary, err
			}
			summary.UsersCreated = created
			summary.Identity = &identity
			identityApplied = true
		case header.Name == RoundcubeMySQLDumpName:
			if manifest.RoundcubeMySQL == nil || roundcubeMySQLDump != "" {
				return summary, errors.New("unexpected duplicate or unlisted Roundcube MySQL SQL payload")
			}
			roundcubeMySQLDump = filepath.Join(workDir, "roundcube-mysql.sql.gz")
			if err := writeFileFrom(reader, roundcubeMySQLDump, 0600); err != nil {
				return summary, err
			}
		case header.Name == RoundcubeSQLiteDumpName:
			if manifest.RoundcubeSQLitePath == "" || roundcubeSnapshot != "" {
				return summary, errors.New("unexpected duplicate or unlisted Roundcube SQLite snapshot")
			}
			roundcubeSnapshot = filepath.Join(workDir, "roundcube.sqlite")
			if err := writeFileFrom(reader, roundcubeSnapshot, 0600); err != nil {
				return summary, err
			}
		case header.Name == PostgresDumpName:
			pgDumpPath = filepath.Join(workDir, "nakpanel.dump")
			if err := writeFileFrom(reader, pgDumpPath, 0o600); err != nil {
				return summary, err
			}
		case strings.HasPrefix(header.Name, HostingPGPrefix):
			if err := pg.read(header, reader, manifest.HostingPG, workDir); err != nil {
				return summary, err
			}
		case strings.HasPrefix(header.Name, MariaDBPrefix):
			base := filepath.Base(header.Name)
			if !strings.HasSuffix(base, ".sql.gz") || strings.Contains(base, "..") {
				return summary, fmt.Errorf("unexpected mariadb entry %q", header.Name)
			}
			target := filepath.Join(workDir, "mariadb-"+base)
			if err := writeFileFrom(reader, target, 0o600); err != nil {
				return summary, err
			}
			mariaDumps = append(mariaDumps, target)
		case strings.HasPrefix(header.Name, TreePrefix):
			if preserveTargetNativeEntry(header.Name, opts.Mode) {
				continue
			}
			if !identityApplied && len(identity.Users) == 0 {
				// users.json is written before any tree; tolerate archives
				// without it (nothing to map).
				identityApplied = true
			}
			var content io.Reader = reader
			if opts.Mode == RestoreForwardMigration && filepath.Clean("/"+strings.TrimPrefix(header.Name, TreePrefix)) == "/etc/nakpanel/agent.env" {
				if header.Typeflag != tar.TypeReg || header.Size > 1<<20 {
					return summary, errors.New("invalid archived agent environment")
				}
				sourceEnv, err := io.ReadAll(io.LimitReader(reader, 1<<20))
				if err != nil {
					return summary, err
				}
				nativeEnv, err := forwardAgentEnvironment(sourceEnv, target.InternalPHPVersion)
				if err != nil {
					return summary, err
				}
				copyHeader := *header
				copyHeader.Size = int64(len(nativeEnv))
				header = &copyHeader
				content = bytes.NewReader(nativeEnv)
			}
			content, selection, err := prepareNativeEntry(header, content, runtimeReady)
			if err != nil {
				return summary, err
			}
			if selection != nil && selection.RecoveryPending {
				if summary.NativePending == nil {
					summary.NativePending = make(map[int64]int64)
				}
				summary.NativePending[selection.SiteID] = selection.Revision
			} else if selection != nil {
				opts.log("native site %d remains stopped. Verify host opt-in and runtime before starting", selection.SiteID)
			}
			if err := dns.prepare(header); err != nil {
				return summary, err
			}
			if err := extractTreeEntry(header, content); err != nil {
				return summary, err
			}
			summary.ExtractedEntries++
		default:
			return summary, fmt.Errorf("unexpected archive entry %q", header.Name)
		}
	}
	// archive/tar stops at its zero blocks, so a corrupt or truncated
	// encryption stream would otherwise read as a clean EOF and we would
	// "successfully" restore a damaged archive.
	if err := reader.Finish(); err != nil {
		return summary, err
	}
	if err := pg.complete(manifest.HostingPG); err != nil {
		return summary, err
	}
	if pgDumpPath == "" {
		return summary, errors.New("archive has no postgres dump")
	}

	if manifest.RoundcubeSQLitePath != "" && roundcubeSnapshot == "" {
		return summary, errors.New("archive is missing its declared Roundcube SQLite snapshot")
	}

	if manifest.RoundcubeMySQL != nil && roundcubeMySQLDump == "" {
		return summary, errors.New("archive is missing its declared Roundcube MySQL SQL payload")
	}

	// --- Postgres ---------------------------------------------------------
	opts.log("step: restore panel database")
	if err := restorePostgres(ctx, opts.PostgresDSN, pgDumpPath); err != nil {
		return summary, err
	}
	opts.log("step: cancel stale queued jobs")
	if err := riverHygiene(ctx); err != nil {
		return summary, err
	}
	// The archive contains measured totals but no nginx access logs. Continue
	// accounting from the start of the target's log, never a source inode.
	if _, err := psqlSuper(ctx, resetRestoredTrafficCursors); err != nil {
		return summary, fmt.Errorf("reset restored traffic log positions: %w", err)
	}
	// The stalwart_directory role lives in the Postgres cluster, not in the
	// dumped database: realign its password with the restored credential file
	// so the mail server's SQL directory works on the rebuilt host.
	if err := realignStalwartRole(ctx); err != nil {
		opts.log("warning: %v", err)
	}

	if err := pg.restore(ctx, manifest.HostingPG); err != nil {
		return summary, err
	}
	// --- MariaDB ----------------------------------------------------------
	for _, dump := range mariaDumps {
		base := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(dump), "mariadb-"), ".sql.gz")
		opts.log("step: restore mariadb database %s", base)
		if err := restoreMariaDB(ctx, base, dump); err != nil {
			return summary, err
		}
		summary.MariaDBRestored = append(summary.MariaDBRestored, base)
	}
	if roundcubeSnapshot != "" {
		destination, _ := RoundcubeSQLiteDestination(manifest.RoundcubeSQLitePath, opts.Mode)
		if err := restoreRoundcubeSQLite(ctx, roundcubeSnapshot, destination); err != nil {
			return summary, err
		}
	}
	if roundcubeMySQLDump != "" {
		if err := RestoreRoundcubeMySQL(ctx, *manifest.RoundcubeMySQL, roundcubeMySQLDump, "/etc/roundcube"); err != nil {
			return summary, err
		}
	}
	if roundcubeFPMWasActive {
		if err := runQuiet(ctx, "systemctl", "start", "php"+target.InternalPHPVersion+"-fpm.service"); err != nil {
			return summary, err
		}
	}
	if opts.AfterDatabasesRestored != nil {
		if err := opts.AfterDatabasesRestored(ctx, summary.MariaDBRestored); err != nil {
			return summary, fmt.Errorf("restore database ownership: %w", err)
		}
	}

	if opts.Mode == RestoreForwardMigration {
		if err := opts.RegenerateTargetConfiguration(ctx); err != nil {
			return summary, fmt.Errorf("target-native configuration: %w", err)
		}
	}

	// --- Services ---------------------------------------------------------
	opts.log("step: start services")
	if err := runQuiet(ctx, "systemctl", "daemon-reload"); err != nil {
		return summary, err
	}
	for _, unit := range restoreUnitStartOrder {
		if !unitFileExists(unit) {
			continue
		}
		if err := runQuiet(ctx, "systemctl", "start", unit); err != nil {
			opts.log("warning: start %s failed: %v", unit, err)
			continue
		}
		summary.ServicesStarted = append(summary.ServicesStarted, unit)
	}
	for _, unit := range enumerateInstanceUnits() {
		// A configured cache may be disabled or suspended. The archive
		// preserves enablement links only for subscriptions that use it.
		if strings.HasPrefix(unit, "nakpanel-valkey@") {
			enabled, err := exec.CommandContext(ctx, "systemctl", "is-enabled", unit).Output()
			if err != nil || strings.TrimSpace(string(enabled)) != "enabled" {
				continue
			}
		}
		if !shouldStartRestoredInstanceUnit(unit) {
			continue
		}
		if err := runQuiet(ctx, "systemctl", "start", unit); err != nil {
			opts.log("warning: start %s failed: %v", unit, err)
			continue
		}
		summary.ServicesStarted = append(summary.ServicesStarted, unit)
	}

	summary.DurationMS = time.Since(started).Milliseconds()
	return summary, nil
}

func runQuiet(ctx context.Context, name string, args ...string) error {
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

var (
	restoreIdentityRunQuiet        = runQuiet
	restoreIdentityLookupGroupGID  = lookupGroupGID
	restoreIdentityLookupUserUID   = lookupUserUID
	restoreIdentityLookupGroupName = lookupGroupNameByGID
	restoreIdentityLookupUserName  = lookupUserNameByUID
)

func psqlSuper(ctx context.Context, query string) (string, error) {
	cmd := exec.CommandContext(ctx, "runuser", "-u", "postgres", "--", "psql", "-Atq", "-d", "nakpanel", "-c", query)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("psql: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

func currentGooseVersion(ctx context.Context) int64 {
	out, err := psqlSuper(ctx, "SELECT COALESCE(max(version_id),0) FROM goose_db_version")
	if err != nil {
		return 0
	}
	value, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
	if err != nil {
		return 0
	}
	return value
}

func restorePostgres(ctx context.Context, dsn, dumpPath string) error {
	if err := runQuiet(ctx, "runuser", "-u", "postgres", "--", "dropdb", "--force", "--if-exists", "nakpanel"); err != nil {
		return err
	}
	if err := runQuiet(ctx, "runuser", "-u", "postgres", "--", "createdb", "-O", "nakpanel", "nakpanel"); err != nil {
		return err
	}
	// pg_restore runs as the nakpanel role, so hand it ownership rather than
	// widening the mode: this directory also holds every tenant MariaDB dump
	// and the panel dump contains password hashes and sealed secrets.
	if uid, gid, err := lookupUserIDs("nakpanel"); err == nil {
		_ = os.Chown(filepath.Dir(dumpPath), uid, gid)
		_ = os.Chown(dumpPath, uid, gid)
	} else {
		// Fall back to the previous behaviour only if the account is missing.
		if err := os.Chmod(dumpPath, 0o644); err != nil {
			return err
		}
		if err := os.Chmod(filepath.Dir(dumpPath), 0o755); err != nil {
			return err
		}
	}
	return runQuiet(ctx, "runuser", "-u", "nakpanel", "--", "pg_restore", "--exit-on-error", "-d", dsn, dumpPath)
}

const resetRestoredTrafficCursors = `UPDATE site_traffic_cursors
SET device_id=0, inode=0, byte_offset=0, updated_at=now()`

func riverHygiene(ctx context.Context) error {
	// In-flight pre-disaster jobs are stale: periodic jobs re-arm when the
	// panel starts and reconciliation re-derives real work.
	if _, err := psqlSuper(ctx, `UPDATE river_job SET state='cancelled', finalized_at=now()
		WHERE state IN ('available','running','scheduled','retryable','pending')`); err != nil {
		return err
	}
	// Backups that were mid-flight when this archive was taken can never
	// complete on the restored server.
	if _, err := psqlSuper(ctx, `UPDATE server_backups SET status='failed',
		last_error='interrupted by disaster recovery restore', updated_at=now()
		WHERE status IN ('pending','running','uploading','verifying','deleting')`); err != nil {
		// An archive predating this table is expected and benign; anything
		// else (connection loss, permissions) must surface, because leaving
		// rows in a non-terminal state wedges scheduled backups silently.
		if strings.Contains(err.Error(), "server_backups") && strings.Contains(err.Error(), "does not exist") {
			return nil
		}
		return fmt.Errorf("clear interrupted server backups: %w", err)
	}
	return nil
}

// lookupUserIDs resolves a system account's numeric uid/gid.
func lookupUserIDs(name string) (int, int, error) {
	uid, err := lookupUserUID(name)
	if err != nil {
		return 0, 0, err
	}
	out, err := exec.Command("id", "-g", name).Output()
	if err != nil {
		return 0, 0, err
	}
	gid, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return 0, 0, err
	}
	return uid, gid, nil
}

func realignStalwartRole(ctx context.Context) error {
	data, err := os.ReadFile("/etc/stalwart/pg-password")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read stalwart pg-password: %w", err)
	}
	password := strings.TrimSpace(string(data))
	if password == "" {
		return nil
	}
	var exists string
	exists, err = psqlSuper(ctx, "SELECT 1 FROM pg_roles WHERE rolname='stalwart_directory'")
	if err != nil || strings.TrimSpace(exists) != "1" {
		return nil
	}
	quoted := strings.ReplaceAll(password, "'", "''")
	if _, err := psqlSuper(ctx, fmt.Sprintf("ALTER ROLE stalwart_directory WITH LOGIN PASSWORD '%s'", quoted)); err != nil {
		return fmt.Errorf("realign stalwart_directory role: %w", err)
	}
	return nil
}

func restoreMariaDB(ctx context.Context, database, dumpPath string) error {
	if !regexpDBName.MatchString(database) {
		return fmt.Errorf("invalid mariadb database name %q", database)
	}
	if err := runQuiet(ctx, "mariadb", "-e", fmt.Sprintf("DROP DATABASE IF EXISTS `%s`", database)); err != nil {
		return err
	}
	file, err := os.Open(dumpPath)
	if err != nil {
		return err
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer gz.Close()
	cmd := exec.CommandContext(ctx, "mariadb")
	cmd.Stdin = gz
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("mariadb import %s: %w: %s", database, err, strings.TrimSpace(string(out)))
	}
	return nil
}

var regexpDBName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

func writeFileFrom(r io.Reader, path string, mode os.FileMode) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(file, r); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

// extractTreeEntry writes one files/ entry back to its absolute path with
// numeric ownership. Existing files are replaced, never written through.
func extractTreeEntry(header *tar.Header, r io.Reader) error {
	rel := strings.TrimPrefix(header.Name, TreePrefix)
	if rel == "" {
		return nil
	}
	// Reject traversal by path COMPONENT, before Clean collapses it. A
	// substring test would also reject legitimate names such as
	// "config..bak" and abort the whole recovery over one tenant file.
	for _, part := range strings.Split(rel, "/") {
		if part == ".." {
			return fmt.Errorf("unsafe archive path %q", header.Name)
		}
	}
	target := filepath.Clean("/" + rel)
	if err := checkDNSDestination(target); err != nil {
		return err
	}
	if target == "/etc/nakpanel/platform.json" {
		return nil
	}
	if target == "/" {
		return fmt.Errorf("unsafe archive path %q", header.Name)
	}
	switch header.Typeflag {
	case tar.TypeDir:
		if err := os.MkdirAll(target, os.FileMode(header.Mode).Perm()); err != nil {
			return err
		}
		if err := os.Chmod(target, os.FileMode(header.Mode).Perm()); err != nil {
			return err
		}
		return os.Chown(target, header.Uid, header.Gid)
	case tar.TypeReg:
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		file, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, os.FileMode(header.Mode).Perm())
		if err != nil {
			return err
		}
		if _, err := io.Copy(file, r); err != nil {
			file.Close()
			return fmt.Errorf("extract %s: %w", target, err)
		}
		if err := file.Chmod(os.FileMode(header.Mode).Perm()); err != nil {
			file.Close()
			return err
		}
		if err := file.Chown(header.Uid, header.Gid); err != nil {
			file.Close()
			return err
		}
		if err := file.Close(); err != nil {
			return err
		}
		if !header.ModTime.IsZero() {
			_ = os.Chtimes(target, header.ModTime, header.ModTime)
		}
		return nil
	case tar.TypeSymlink:
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := os.Symlink(header.Linkname, target); err != nil {
			return err
		}
		return os.Lchown(target, header.Uid, header.Gid)
	default:
		return nil
	}
}

func applySystemIdentity(ctx context.Context, identity SystemIdentity, logf func(string, ...any)) ([]string, error) {
	var created []string
	for _, g := range identity.Groups {
		if g.Name == "nphostpg" {
			return nil, errors.New("hosting cluster group cannot be restored as a tenant")
		}
	}
	for _, u := range identity.Users {
		if u.Name == "nphostpg" {
			return nil, errors.New("hosting cluster owner cannot be restored as a tenant")
		}
		for _, g := range u.Groups {
			if g == "nphostpg" {
				return nil, errors.New("hosting cluster group cannot be delegated")
			}
		}
	}
	if err := parkExistingIdentity(ctx, identity, logf); err != nil {
		return created, err
	}
	for _, group := range identity.Groups {
		if group.Name == "" || group.GID <= 0 {
			continue
		}
		if existingGID, err := restoreIdentityLookupGroupGID(group.Name); err == nil {
			if existingGID != group.GID {
				if err := restoreIdentityRunQuiet(ctx, "groupmod", "--gid", strconv.Itoa(group.GID), group.Name); err != nil {
					return created, fmt.Errorf("restore group %s to gid %d: %w", group.Name, group.GID, err)
				}
			}
			continue
		}
		if err := restoreIdentityRunQuiet(ctx, "groupadd", "--gid", strconv.Itoa(group.GID), group.Name); err != nil {
			return created, fmt.Errorf("recreate group %s: %w", group.Name, err)
		}
	}
	for _, user := range identity.Users {
		if user.Name == "" || user.UID < 0 {
			continue
		}
		existingUID, err := restoreIdentityLookupUserUID(user.Name)
		if err == nil {
			if existingUID != user.UID {
				if logf != nil {
					logf("remapping user %s from uid %d to archived uid %d", user.Name, existingUID, user.UID)
				}
				if err := restoreIdentityRunQuiet(ctx, "usermod", "--uid", strconv.Itoa(user.UID), user.Name); err != nil {
					return created, fmt.Errorf("restore user %s to uid %d: %w", user.Name, user.UID, err)
				}
			}
			if user.GID > 0 {
				if err := restoreIdentityRunQuiet(ctx, "usermod", "--gid", strconv.Itoa(user.GID), user.Name); err != nil {
					return created, fmt.Errorf("restore user %s to gid %d: %w", user.Name, user.GID, err)
				}
			}
		} else {
			args := []string{
				"--no-create-home", "--home-dir", user.Home, "--shell", user.Shell,
				"--uid", strconv.Itoa(user.UID), "--gid", strconv.Itoa(user.GID), user.Name,
			}
			if err := restoreIdentityRunQuiet(ctx, "useradd", args...); err != nil {
				return created, fmt.Errorf("recreate user %s: %w", user.Name, err)
			}
			created = append(created, user.Name)
		}
		for _, group := range user.Groups {
			if group == "" || group == user.Name {
				continue
			}
			if _, err := restoreIdentityLookupGroupGID(group); err != nil {
				continue
			}
			_ = restoreIdentityRunQuiet(ctx, "usermod", "-aG", group, user.Name)
		}
	}
	if logf != nil && len(created) > 0 {
		logf("recreated %d system accounts", len(created))
	}
	return created, nil
}

// parkExistingIdentity moves accounts already created by the fresh installer
// out of the archived numeric-ID range before exact identities are restored.
// Without this two archived accounts whose IDs shifted between installations
// can block each other even though both names are legitimate Nakpanel users.
func parkExistingIdentity(ctx context.Context, identity SystemIdentity, logf func(string, ...any)) error {
	groupTargets := make(map[int]struct{}, len(identity.Groups))
	for _, group := range identity.Groups {
		if group.GID > 0 {
			groupTargets[group.GID] = struct{}{}
		}
	}
	userTargets := make(map[int]struct{}, len(identity.Users))
	for _, user := range identity.Users {
		if user.UID >= 0 {
			userTargets[user.UID] = struct{}{}
		}
	}

	nextGroupID := 60000
	for _, group := range identity.Groups {
		current, err := restoreIdentityLookupGroupGID(group.Name)
		if err != nil || current == group.GID {
			continue
		}
		parked, err := nextRestoreParkingID(&nextGroupID, groupTargets, restoreIdentityLookupGroupName)
		if err != nil {
			return fmt.Errorf("park group %s: %w", group.Name, err)
		}
		if err := restoreIdentityRunQuiet(ctx, "groupmod", "--gid", strconv.Itoa(parked), group.Name); err != nil {
			return fmt.Errorf("park group %s at gid %d: %w", group.Name, parked, err)
		}
		if logf != nil {
			logf("temporarily parked group %s from gid %d at gid %d", group.Name, current, parked)
		}
	}

	nextUserID := 60000
	for _, user := range identity.Users {
		current, err := restoreIdentityLookupUserUID(user.Name)
		if err != nil || current == user.UID {
			continue
		}
		parked, err := nextRestoreParkingID(&nextUserID, userTargets, restoreIdentityLookupUserName)
		if err != nil {
			return fmt.Errorf("park user %s: %w", user.Name, err)
		}
		if err := restoreIdentityRunQuiet(ctx, "usermod", "--uid", strconv.Itoa(parked), user.Name); err != nil {
			return fmt.Errorf("park user %s at uid %d: %w", user.Name, parked, err)
		}
		if logf != nil {
			logf("temporarily parked user %s from uid %d at uid %d", user.Name, current, parked)
		}
	}
	return nil
}

func nextRestoreParkingID(next *int, reserved map[int]struct{}, lookup func(int) (string, error)) (int, error) {
	for *next >= 50000 {
		candidate := *next
		*next--
		if _, reserved := reserved[candidate]; reserved {
			continue
		}
		if _, err := lookup(candidate); err != nil {
			return candidate, nil
		}
	}
	return 0, errors.New("no temporary numeric identity is available")
}

func lookupUserUID(name string) (int, error) {
	out, err := exec.Command("id", "-u", name).Output()
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(out)))
}

func lookupGroupGID(name string) (int, error) {
	out, err := exec.Command("getent", "group", name).Output()
	if err != nil {
		return 0, err
	}
	fields := strings.Split(strings.TrimSpace(string(out)), ":")
	if len(fields) < 3 {
		return 0, errors.New("malformed group entry")
	}
	return strconv.Atoi(fields[2])
}

func lookupUserNameByUID(uid int) (string, error) {
	out, err := exec.Command("getent", "passwd", strconv.Itoa(uid)).Output()
	if err != nil {
		return "", err
	}
	fields := strings.Split(strings.TrimSpace(string(out)), ":")
	if len(fields) < 3 {
		return "", errors.New("malformed passwd entry")
	}
	return fields[0], nil
}

func lookupGroupNameByGID(gid int) (string, error) {
	out, err := exec.Command("getent", "group", strconv.Itoa(gid)).Output()
	if err != nil {
		return "", err
	}
	fields := strings.Split(strings.TrimSpace(string(out)), ":")
	if len(fields) < 3 {
		return "", errors.New("malformed group entry")
	}
	return fields[0], nil
}

func unitFileExists(unit string) bool {
	_, err := os.Stat(filepath.Join("/etc/systemd/system", unit))
	if err == nil {
		return true
	}
	_, err = os.Stat(filepath.Join("/usr/lib/systemd/system", unit))
	if err == nil {
		return true
	}
	_, err = os.Stat(filepath.Join("/lib/systemd/system", unit))
	return err == nil
}

func enumerateInstanceUnits() []string {
	var units []string
	for _, pattern := range instanceUnitPatterns() {
		matches, _ := filepath.Glob(pattern)
		for _, match := range matches {
			units = append(units, filepath.Base(match))
		}
	}
	return units
}

func instanceUnitPatterns() []string {
	return []string{
		nativeUnitDir + "nakpanel-native-*.socket",
		nativeUnitDir + "nakpanel-native-*.service",
		"/etc/systemd/system/nakpanel-php-fpm@*.service",
		"/etc/systemd/system/nakpanel-php-worker@*.service",
		"/etc/systemd/system/nakpanel-php-app-*.slice",
		"/etc/systemd/system/nakpanel-valkey@*.service",
		"/etc/systemd/system/nakpanel-task-*.timer",
	}
}

func shouldStartRestoredInstanceUnit(unit string) bool {
	if strings.HasPrefix(unit, "nakpanel-native-") {
		return false
	}
	if strings.HasPrefix(unit, "nakpanel-php-fpm@") || strings.HasPrefix(unit, "nakpanel-php-worker@") || strings.HasPrefix(unit, "nakpanel-php-app-") {
		// The application reconciliation sweep restores only desired-active PHP
		// runtimes and workers after the control plane has recovered its intent.
		return false
	}
	return true
}

// Database manager installation creates the bridge key and its matching
// private runtime together. Never transfer either half to another machine.
var databaseManagerLocalPaths = [...]string{
	"/etc/nakpanel/database-manager.key",
	"/etc/systemd/system/multi-user.target.wants/nakpanel-database-manager.service",
	"/etc/systemd/system/multi-user.target.wants/nakpanel-database-manager-http.service",
}

func DatabaseManagerLocalPaths() []string {
	return append([]string(nil), databaseManagerLocalPaths[:]...)
}

func IsDatabaseManagerLocalPath(path string) bool {
	for _, local := range databaseManagerLocalPaths {
		if path == local {
			return true
		}
	}
	return false
}

// Native package/application configuration is regenerated from restored intent.
// The installer-owned platform identity is never restored, including legacy mode.
func preserveTargetNativeEntry(name string, mode RestoreMode) bool {
	path := filepath.Clean("/" + strings.TrimPrefix(name, TreePrefix))
	if nativeTargetOnly(path) || path == "/etc/nakpanel/platform.json" || IsDatabaseManagerLocalPath(path) {
		return true
	}
	if mode != RestoreForwardMigration {
		return false
	}
	for _, prefix := range []string{"/etc/roundcube", "/etc/nginx/sites-available", "/etc/nginx/sites-enabled"} {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	return path == "/etc/systemd/system/nakpanel-proftpd.service" || path == "/etc/systemd/system/multi-user.target.wants/nakpanel-proftpd.service"
}

// Restore source settings/secrets while retaining the observed native tool
// selector. Treat the file strictly as data; never source its assignments.
func forwardAgentEnvironment(source []byte, nativePHP string) ([]byte, error) {
	if matched, _ := regexp.MatchString(`^[0-9]+\.[0-9]+$`, nativePHP); !matched {
		return nil, errors.New("invalid target internal PHP version")
	}
	var lines []string
	for _, line := range strings.Split(string(source), "\n") {
		key, _, assignment := strings.Cut(strings.TrimSpace(line), "=")
		if assignment && strings.TrimSpace(key) == "NAKPANEL_INTERNAL_PHP_VERSION" {
			continue
		}
		lines = append(lines, line)
	}
	return []byte(strings.TrimRight(strings.Join(lines, "\n"), "\n") + "\nNAKPANEL_INTERNAL_PHP_VERSION=" + nativePHP + "\n"), nil
}
