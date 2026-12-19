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
	"github.com/nakroteck/nakpanel/internal/control/migration"
	"github.com/nakroteck/nakpanel/internal/site"
)

// MigrationPreview only consumes an operator's sanitized inventory. Parsing the
// whole batch before displaying actions prevents partial imports on malformed CSV.
type MigrationPreview struct {
	Source, Error, Draft string
	Imported             bool
	Held                 []migration.Row
	Rows                 []MigrationRow
}
type MigrationRow struct {
	Domain, PHP, Database, Mail, Reason, URL string
	Existing                                 bool
}

func PreviewMigration(source, input string, d dashboard.Data) MigrationPreview {
	out := MigrationPreview{Source: source}
	reject := func(msg string) MigrationPreview { return MigrationPreview{Source: out.Source, Error: msg} }
	if source != "Plesk" && source != "cPanel" {
		return MigrationPreview{Error: "Select Plesk or cPanel."}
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
	var draft strings.Builder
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
		if site.ValidateDomain(r.Domain) != nil || net.ParseIP(r.Domain) != nil || seen[r.Domain] || !migration.ValidSettings(r.PHP, r.Database, r.Mail, true) {
			return reject("Check row " + strconv.Itoa(len(out.Rows)+1) + ". Use a unique domain and short values without URLs or credentials.")
		}
		draft.WriteString(strings.Join(rec, ",") + "\n")
		seen[r.Domain] = true
		switch {
		case r.PHP == "review" || r.Database == "review" || r.Mail == "review":
			r.Reason = "Replace each review value with a confirmed source setting and check again."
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
	out.Draft = draft.String()
	return out
}

// File exports do not establish database and mail choices. Present a safe
// draft for operator review and keep suspended or non-hosted sites separate.
func PreviewMigrationMetadata(source string, data []byte, d dashboard.Data) MigrationPreview {
	report, err := migration.Parse(source, data)
	if err != nil {
		return MigrationPreview{Source: source, Error: "Cannot read the export. " + err.Error() + "."}
	}
	var held []migration.Row
	review := migration.Inventory{Source: report.Source}
	for _, row := range report.Rows {
		if row.Hold != "" {
			held = append(held, row)
			continue
		}
		review.Rows = append(review.Rows, row)
	}
	out := MigrationPreview{Source: report.Source}
	if len(review.Rows) > 0 {
		csv, err := review.Output("csv")
		if err != nil {
			return MigrationPreview{Source: report.Source, Error: "Could not prepare inventory."}
		}
		out = PreviewMigration(report.Source, string(csv), d)
		if out.Error != "" {
			return out
		}
	}
	out.Held = held
	out.Imported = true
	return out
}
