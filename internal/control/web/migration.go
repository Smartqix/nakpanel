package web

import (
	"encoding/csv"
	"errors"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/site"
)

// MigrationPreview only consumes an operator's sanitized inventory. Parsing the
// whole batch before displaying actions prevents partial imports on malformed CSV.
type MigrationPreview struct {
	Source, Error string
	Rows          []MigrationRow
}
type MigrationRow struct {
	Domain, PHP, Database, Mail, Reason, URL string
	Existing                                 bool
}

func PreviewMigration(source, input string, d dashboard.Data) MigrationPreview {
	out := MigrationPreview{Source: source}
	reject := func(msg string) MigrationPreview { return MigrationPreview{Error: msg} }
	if source != "Plesk" && source != "cPanel" {
		return reject("Select Plesk or cPanel.")
	}
	if len(input) > 65536 {
		return reject("Split this inventory into batches of up to 64 KiB.")
	}
	domains := map[string]int64{}
	for _, s := range d.Sites {
		domains[strings.ToLower(s.Domain)] = s.ID
	}
	seen := map[string]bool{}
	runtimes := map[string]bool{}
	for _, rt := range d.Capabilities.PHPRuntimes {
		runtimes[rt.Version] = rt.Ready
	}
	reader := csv.NewReader(strings.NewReader(input))
	reader.FieldsPerRecord = 4
	for {
		rec, e := reader.Read()
		if errors.Is(e, io.EOF) {
			break
		}
		if e != nil || len(out.Rows) >= 100 {
			return reject("Use up to 100 rows with four comma-separated fields each.")
		}
		for i := range rec {
			rec[i] = strings.TrimSpace(strings.ToLower(rec[i]))
		}
		r := MigrationRow{Domain: rec[0], PHP: rec[1], Database: rec[2], Mail: rec[3]}
		if site.ValidateDomain(r.Domain) != nil || net.ParseIP(r.Domain) != nil || seen[r.Domain] || len(r.PHP) > 12 || len(r.Database) > 30 || len(r.Mail) > 20 {
			return reject("Check row " + strconv.Itoa(len(out.Rows)+1) + ". Use a unique domain and short values without URLs or credentials.")
		}
		seen[r.Domain] = true
		switch {
		case domains[r.Domain] > 0:
			r.Existing = true
			r.Reason = "Already hosted. Review the target and its backups before copying any data."
			r.URL = "/sites/" + strconv.FormatInt(domains[r.Domain], 10)
		case r.PHP != "static" && !runtimes[r.PHP]:
			r.Reason = "PHP version unavailable. Review the runtime and application requirements."
		case r.Database != "none" && r.Database != "mariadb":
			r.Reason = "Review database compatibility and test a MariaDB import first."
		case r.Mail != "none" && r.Mail != "external" && r.Mail != "imap":
			r.Reason = "Review the source mail service. Use imap, external or none."
		default:
			q := url.Values{"migration_domain": {r.Domain}, "type": {"php"}, "migration_php": {r.PHP}}
			if r.PHP == "static" {
				q.Set("type", "static")
				q.Del("migration_php")
			}
			r.URL = "/sites/new?" + q.Encode()
			r.Reason = "Review the destination subscription and its limits."
		}
		out.Rows = append(out.Rows, r)
	}
	if len(out.Rows) == 0 {
		return reject("Enter at least one inventory row.")
	}
	return out
}
