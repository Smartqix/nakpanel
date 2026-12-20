// Package hostpg manages only the opt-in customer cluster. No credentials,
// connection strings or binary paths are accepted from operator requests.
package hostpg

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const Socket = "/run/nakpanel-hostpg"
const Port = 5447
const Data = "/var/lib/nakpanel-hostpg/data"
const Owner = "nphostpg"
const Bin = "/usr/lib/postgresql/18/bin"

type Target struct {
	DatabaseID int64  `json:"database_id"`
	Name       string `json:"name"`
	Principal  string `json:"principal"`
}

var identifier = regexp.MustCompile("^[a-z][a-z0-9_]{1,47}$")
var passwordRE = regexp.MustCompile("^[A-Za-z0-9_-]{12,256}$")
var unavailable = errors.New("isolated PostgreSQL hosting cluster is unavailable")
var mismatch = errors.New("PostgreSQL hosting database ownership could not be verified")

func (t Target) Validate() error {
	if t.DatabaseID <= 0 {
		return mismatch
	}
	for _, s := range []string{t.Name, t.Principal} {
		if !identifier.MatchString(s) || strings.HasPrefix(s, "pg_") || strings.HasPrefix(s, "nakpanel") || strings.HasPrefix(s, "nphostpg") {
			return mismatch
		}
		switch s {
		case "root", "postgres", "template0", "template1", "public", "all", "replication", "current_user", "session_user", "current_role", "none":
			return mismatch
		}
	}
	return nil
}

// PostgreSQL interprets md5-prefixed 35-character strings as legacy
// verifiers. Do not accept those as passwords for SCRAM authentication.
func ValidPassword(value string) bool {
	return passwordRE.MatchString(value) && !(len(value) == 35 && strings.HasPrefix(value, "md5"))
}

func ValidVerifier(value string) bool {
	fields := strings.Split(value, "$")
	if len(fields) != 3 || fields[0] != "SCRAM-SHA-256" || len(value) > 256 {
		return false
	}
	rounds, salt, ok := strings.Cut(fields[1], ":")
	n, err := strconv.Atoi(rounds)
	if !ok || err != nil || n < 4096 || n > 1000000 || strconv.Itoa(n) != rounds {
		return false
	}
	a, b, ok := strings.Cut(fields[2], ":")
	if !ok {
		return false
	}
	for _, part := range []struct {
		s    string
		size int
	}{{salt, 16}, {a, 32}, {b, 32}} {
		raw, err := base64.StdEncoding.DecodeString(part.s)
		if err != nil || len(raw) != part.size || base64.StdEncoding.EncodeToString(raw) != part.s {
			return false
		}
	}
	return true
}

type cluster struct {
	socket, owner, data, bin, peer string
	port                           uint16
}

var hosting = cluster{Socket, Owner, Data, Bin, "root", Port}

func Ready(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	db, err := hosting.admin(ctx)
	if err != nil {
		return false
	}
	defer db.Close(ctx)
	return true
}
func Ensure(ctx context.Context, t Target, credential string) error {
	return hosting.ensure(ctx, t, credential)
}
func Verifier(ctx context.Context, t Target) (string, error) { return hosting.verifier(ctx, t) }
func Dump(ctx context.Context, t Target, w io.Writer) error  { return hosting.archive(ctx, t, nil, w) }
func Restore(ctx context.Context, t Target, r io.Reader) error {
	return hosting.archive(ctx, t, r, nil)
}
func Verify(ctx context.Context, t Target) error { _, err := hosting.verifier(ctx, t); return err }
func Remove(ctx context.Context, t Target) error { return hosting.remove(ctx, t) }
func quote(v string) string                      { return pgx.Identifier{v}.Sanitize() }

func (c cluster) connect(ctx context.Context, name, role, password string) (*pgx.Conn, error) {
	// Explicitly override pgx/libpq environment defaults and all fallbacks.
	cfg, err := pgx.ParseConfig("host=" + c.socket + " port=" + strconv.Itoa(int(c.port)) + " user=" + role + " dbname=" + name + " sslmode=disable")
	if err != nil {
		return nil, unavailable
	}
	cfg.Fallbacks = nil
	cfg.Password = password
	cfg.ConnectTimeout = 2 * time.Second
	cfg.RuntimeParams = map[string]string{"search_path": "pg_catalog", "application_name": "nakpanel-hosting", "statement_timeout": "10s", "lock_timeout": "3s"}
	if password != "" {
		cfg.Host = "127.0.0.1"
	}
	db, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return nil, unavailable
	}
	return db, nil
}

func (c cluster) admin(ctx context.Context) (*pgx.Conn, error) {
	db, err := c.connect(ctx, "postgres", c.owner, "")
	if err != nil {
		return nil, err
	}
	var valid bool
	err = db.QueryRow(ctx, `SELECT current_user=$1 AND current_setting('data_directory')=$2 AND current_setting('cluster_name')='nakpanel-hosting'
 AND current_setting('unix_socket_directories')=$3 AND current_setting('port')=$4 AND current_setting('listen_addresses')='127.0.0.1'
 AND current_setting('password_encryption')='scram-sha-256' AND inet_server_addr() IS NULL
 AND to_regclass('public.nakpanel_hosted_databases') IS NOT NULL
 AND EXISTS(SELECT 1 FROM pg_class WHERE oid=to_regclass('public.nakpanel_hosted_databases') AND relkind='r' AND relowner=(SELECT oid FROM pg_roles WHERE rolname=current_user))
 AND (SELECT count(*)=1 AND bool_and(error IS NULL AND map_name='nakpanel' AND sys_name=$5 AND pg_username='all') FROM pg_ident_file_mappings)
 AND (SELECT count(*)=3 AND bool_and(error IS NULL AND database=ARRAY['all'] AND CASE rule_number
 WHEN 1 THEN type='local' AND user_name=ARRAY['all'] AND auth_method='peer' AND options=ARRAY['map=nakpanel']
 WHEN 2 THEN type='host' AND user_name=ARRAY['nphostpg'] AND address='127.0.0.1' AND netmask='255.255.255.255' AND auth_method='reject'
 WHEN 3 THEN type='host' AND user_name=ARRAY['all'] AND address='127.0.0.1' AND netmask='255.255.255.255' AND auth_method='scram-sha-256'
 ELSE false END IS TRUE) FROM pg_hba_file_rules)`, c.owner, c.data, c.socket, strconv.Itoa(int(c.port)), c.peer).Scan(&valid)
	if err != nil || !valid {
		db.Close(ctx)
		return nil, unavailable
	}
	return db, nil
}

func (c cluster) locked(ctx context.Context, t Target) (*pgx.Conn, error) {
	if err := t.Validate(); err != nil {
		return nil, err
	}
	db, err := c.admin(ctx)
	if err != nil {
		return nil, err
	}
	if _, err = db.Exec(ctx, "SELECT pg_advisory_lock($1)", t.DatabaseID); err != nil {
		db.Close(ctx)
		return nil, unavailable
	}
	return db, nil
}

func verify(ctx context.Context, db *pgx.Conn, t Target) (string, error) {
	var secret string
	err := db.QueryRow(ctx, `SELECT r.rolpassword FROM public.nakpanel_hosted_databases m JOIN pg_database d ON d.datname=m.name JOIN pg_authid r ON r.rolname=m.principal
 WHERE m.database_id=$1 AND m.name=$2 AND m.principal=$3 AND m.status='active'
 AND d.datdba=(SELECT oid FROM pg_roles WHERE rolname=current_user)
 AND r.rolcanlogin AND NOT (r.rolsuper OR r.rolcreatedb OR r.rolcreaterole OR r.rolreplication OR r.rolbypassrls)
 AND NOT EXISTS (SELECT 1 FROM pg_auth_members WHERE member=r.oid)
 AND has_database_privilege(r.oid,d.oid,'CONNECT')
 AND NOT EXISTS (SELECT 1 FROM pg_database other WHERE other.oid<>d.oid AND other.datallowconn AND has_database_privilege(r.oid,other.oid,'CONNECT'))
 AND NOT EXISTS (SELECT 1 FROM pg_roles other WHERE other.oid<>r.oid AND other.rolcanlogin AND NOT other.rolsuper AND has_database_privilege(other.oid,d.oid,'CONNECT'))`, t.DatabaseID, t.Name, t.Principal).Scan(&secret)
	if err != nil || !ValidVerifier(secret) {
		return "", mismatch
	}
	return secret, nil
}

func (c cluster) verifier(ctx context.Context, t Target) (string, error) {
	db, err := c.locked(ctx, t)
	if err != nil {
		return "", err
	}
	defer db.Close(ctx)
	return verify(ctx, db, t)
}

// Keep the database and schema owned by the provider. The customer can own
// objects in public, but cannot grant CONNECT to a second tenant or change
// database ownership. The registry is accessible only in the admin database.
func (c cluster) ensure(ctx context.Context, t Target, credential string) error {
	if !ValidPassword(credential) && !ValidVerifier(credential) {
		return mismatch
	}
	db, err := c.locked(ctx, t)
	if err != nil {
		return err
	}
	defer db.Close(ctx)
	var status string
	err = db.QueryRow(ctx, `SELECT status FROM public.nakpanel_hosted_databases WHERE database_id=$1 AND name=$2 AND principal=$3`, t.DatabaseID, t.Name, t.Principal).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		tx, err := db.Begin(ctx)
		if err != nil {
			return unavailable
		}
		defer tx.Rollback(ctx)
		// Reserve a new pair before creating the database outside a transaction.
		if _, err = tx.Exec(ctx, `INSERT INTO public.nakpanel_hosted_databases(database_id,name,principal,status) VALUES($1,$2,$3,'pending')`, t.DatabaseID, t.Name, t.Principal); err != nil {
			return mismatch
		}
		var occupied bool
		if err = tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname=$1)", t.Name).Scan(&occupied); err != nil || occupied {
			return mismatch
		}
		if _, err = tx.Exec(ctx, "CREATE ROLE "+quote(t.Principal)+" NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS CONNECTION LIMIT 12"); err != nil {
			return mismatch
		}
		if err = tx.Commit(ctx); err != nil {
			return unavailable
		}
		status = "pending"
	} else if err != nil {
		return mismatch
	}
	role, name := quote(t.Principal), quote(t.Name)
	if status == "pending" {
		var exists bool
		if err = db.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname=$1)", t.Name).Scan(&exists); err != nil {
			return unavailable
		}
		if !exists {
			if _, err = db.Exec(ctx, "CREATE DATABASE "+name+" TEMPLATE template0 ALLOW_CONNECTIONS false"); err != nil {
				return unavailable
			}
		}
		var valid bool
		if err = db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_database d,pg_authid r WHERE d.datname=$1 AND r.rolname=$2 AND NOT r.rolcanlogin AND NOT r.rolsuper AND d.datdba=(SELECT oid FROM pg_roles WHERE rolname=current_user))`, t.Name, t.Principal).Scan(&valid); err != nil || !valid {
			return mismatch
		}
		for _, stmt := range []string{"REVOKE ALL ON DATABASE " + name + " FROM PUBLIC", "GRANT CONNECT,TEMPORARY ON DATABASE " + name + " TO " + role, "ALTER DATABASE " + name + " ALLOW_CONNECTIONS true"} {
			if _, err = db.Exec(ctx, stmt); err != nil {
				return unavailable
			}
		}
		ownerDB, err := c.connect(ctx, t.Name, c.owner, "")
		if err != nil {
			return err
		}
		defer ownerDB.Close(ctx)
		if _, err = ownerDB.Exec(ctx, "REVOKE ALL ON SCHEMA public FROM PUBLIC; GRANT USAGE,CREATE ON SCHEMA public TO "+role); err != nil {
			return unavailable
		}
	} else if status == "active" {
		if _, err = verify(ctx, db, t); err != nil {
			return err
		}
	} else {
		return mismatch
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return unavailable
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "ALTER ROLE "+role+" LOGIN PASSWORD '"+credential+"'"); err != nil {
		return unavailable
	}
	if _, err = tx.Exec(ctx, `UPDATE public.nakpanel_hosted_databases SET status='active' WHERE database_id=$1`, t.DatabaseID); err != nil {
		return unavailable
	}
	if _, err = verify(ctx, db, t); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return unavailable
	}
	if !ValidVerifier(credential) {
		tenant, err := c.connect(ctx, t.Name, t.Principal, credential)
		if err != nil {
			return unavailable
		}
		tenant.Close(ctx)
	}
	return nil
}

func (c cluster) remove(ctx context.Context, t Target) error {
	db, err := c.locked(ctx, t)
	if err != nil {
		return err
	}
	defer db.Close(ctx)
	var status string
	if err = db.QueryRow(ctx, `SELECT status FROM public.nakpanel_hosted_databases WHERE database_id=$1 AND name=$2 AND principal=$3`, t.DatabaseID, t.Name, t.Principal).Scan(&status); err != nil {
		return mismatch
	}
	if status == "removed" {
		return nil
	}
	if status == "active" {
		if _, err = verify(ctx, db, t); err != nil {
			return err
		}
		if _, err = db.Exec(ctx, "UPDATE public.nakpanel_hosted_databases SET status='removing' WHERE database_id=$1", t.DatabaseID); err != nil {
			return unavailable
		}
	} else if status != "removing" {
		return mismatch
	}
	if _, err = db.Exec(ctx, "ALTER ROLE "+quote(t.Principal)+" NOLOGIN"); err != nil {
		return unavailable
	}
	if _, err = db.Exec(ctx, "DROP DATABASE IF EXISTS "+quote(t.Name)+" WITH (FORCE)"); err != nil {
		return unavailable
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return unavailable
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "DROP ROLE "+quote(t.Principal)); err != nil {
		return unavailable
	}
	if _, err = tx.Exec(ctx, "UPDATE public.nakpanel_hosted_databases SET status='removed' WHERE database_id=$1", t.DatabaseID); err != nil {
		return unavailable
	}
	return tx.Commit(ctx)
}

func (c cluster) archive(ctx context.Context, t Target, r io.Reader, w io.Writer) error {
	if (r == nil) == (w == nil) {
		return mismatch
	}
	db, err := c.locked(ctx, t)
	if err != nil {
		return err
	}
	defer db.Close(ctx)
	if _, err = verify(ctx, db, t); err != nil {
		return err
	}
	binary := "pg_dump"
	args := []string{"--host", c.socket, "--port", strconv.Itoa(int(c.port)), "--username", t.Principal, "--dbname", t.Name, "--no-password", "--no-owner", "--no-privileges"}
	if r != nil {
		binary = "pg_restore"
		args = append(args, "--clean", "--if-exists", "--single-transaction", "--exit-on-error", "--no-tablespaces")
	} else {
		args = append(args, "--format=custom", "--no-tablespaces")
	}
	cmd := exec.CommandContext(ctx, c.bin+"/"+binary, args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LC_ALL=C", "PGOPTIONS=-csearch_path=pg_catalog"}
	cmd.Dir = "/"
	cmd.Stdout = w
	cmd.Stdin = r
	if err = cmd.Run(); err != nil {
		return fmt.Errorf("hosted PostgreSQL %s failed", binary)
	}
	return nil
}

type Table struct {
	Name  string
	Bytes uint64
}
type Storage struct {
	Tables               int
	Data, Indexes, Total uint64
	Largest              []Table
}

func Inspect(ctx context.Context, t Target) (Storage, error) { return hosting.inspect(ctx, t) }
func (c cluster) inspect(ctx context.Context, t Target) (Storage, error) {
	var data Storage
	db, err := c.locked(ctx, t)
	if err != nil {
		return data, err
	}
	defer db.Close(ctx)
	if _, err = verify(ctx, db, t); err != nil {
		return data, err
	}
	// Connect as the unprivileged tenant. Never run tenant-defined SQL as the
	// cluster administrator, even during inspection or recovery.
	tenant, err := c.connect(ctx, t.Name, t.Principal, "")
	if err != nil {
		return data, err
	}
	defer tenant.Close(ctx)
	rows, err := tenant.Query(ctx, `SELECT n.nspname||'.'||c.relname,pg_table_size(c.oid),pg_indexes_size(c.oid) FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relkind IN ('r','m') ORDER BY pg_total_relation_size(c.oid) DESC,c.relname`)
	if err != nil {
		return data, unavailable
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var tables, indexes uint64
		if err = rows.Scan(&name, &tables, &indexes); err != nil {
			return data, unavailable
		}
		data.Data += tables
		data.Indexes += indexes
		data.Tables++
		if len(data.Largest) < 10 {
			data.Largest = append(data.Largest, Table{name, tables + indexes})
		}
	}
	if rows.Err() != nil {
		return data, unavailable
	}
	if err = tenant.QueryRow(ctx, "SELECT pg_database_size(current_database())").Scan(&data.Total); err != nil {
		return data, unavailable
	}
	return data, nil
}

// ConfirmRemoval also accepts an exact interrupted or completed removal.
// A completed reservation never grants access to subsequently reused names.
func ConfirmRemoval(ctx context.Context, t Target) error {
	db, err := hosting.locked(ctx, t)
	if err != nil {
		return err
	}
	defer db.Close(ctx)
	var state string
	if err = db.QueryRow(ctx, `SELECT status FROM public.nakpanel_hosted_databases WHERE database_id=$1 AND name=$2 AND principal=$3`, t.DatabaseID, t.Name, t.Principal).Scan(&state); err != nil {
		return mismatch
	}
	if state == "removed" || state == "removing" {
		return nil
	}
	_, err = verify(ctx, db, t)
	return err
}
