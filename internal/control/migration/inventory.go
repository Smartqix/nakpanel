// Package migration extracts a bounded, read-only inventory from reviewed
// hosting metadata. It never contacts a source server or extracts archives.
package migration

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"strings"

	"github.com/nakroteck/nakpanel/internal/site"
)

const MaxInput = 4 << 20
const unknown = "review"

var runtimeValue = regexp.MustCompile(`^(static|[1-9][.][0-9]{1,2})$`)

type Row struct {
	Domain   string `json:"domain"`
	PHP      string `json:"php"`
	Database string `json:"database"`
	Mail     string `json:"mail"`
	Hold     string `json:"hold,omitempty"`
	Reviewed bool   `json:"reviewed"`
}
type Inventory struct {
	Source string `json:"source"`
	Export string `json:"export"`
	Rows   []Row  `json:"rows"`
}

func (i *Inventory) add(domain, php, hold string) error {
	domain = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(domain)), ".")
	if len(i.Rows) >= 100 {
		return errors.New("split the source export into batches of up to 100 sites")
	}
	if site.ValidateDomain(domain) != nil || net.ParseIP(domain) != nil {
		return fmt.Errorf("site %d needs a valid ASCII domain", len(i.Rows)+1)
	}
	for _, r := range i.Rows {
		if domain == r.Domain {
			return fmt.Errorf("duplicate domain at site %d", len(i.Rows)+1)
		}
	}
	if php == "" {
		php = unknown
	}
	i.Rows = append(i.Rows, Row{Domain: domain, PHP: php, Database: unknown, Mail: unknown, Hold: hold})
	return nil
}

// ValidSettings only admits recognized inventory labels. A draft can
// contain explicit unknowns, while an operator decision cannot.
func ValidSettings(php, database, mail string, draft bool) bool {
	return (runtimeValue.MatchString(php) || draft && php == unknown) &&
		(database == "none" || database == "mariadb" || database == "mysql" || database == "postgres" || draft && database == unknown) &&
		(mail == "none" || mail == "imap" || mail == "external" || draft && mail == unknown)
}

// Choices refer to an existing source row, never an arbitrary new destination.
// A held row requires inspection of its source status, not a runtime override.
func (i *Inventory) ApplyChoices(raw []byte) error {
	reader := csv.NewReader(bytes.NewReader(raw))
	reader.FieldsPerRecord = 4
	for n := 1; ; n++ {
		rec, err := reader.Read()
		if errors.Is(err, io.EOF) {
			return nil
		}
		failure := fmt.Errorf("invalid or duplicate review row %d, check domain, status and choices", n)
		if err != nil {
			return failure
		}
		for j := range rec {
			rec[j] = strings.ToLower(strings.TrimSpace(rec[j]))
		}
		if !ValidSettings(rec[1], rec[2], rec[3], false) {
			return failure
		}
		var item *Row
		for j := range i.Rows {
			if rec[0] == i.Rows[j].Domain {
				item = &i.Rows[j]
				break
			}
		}
		if item == nil || item.Reviewed || item.Hold != "" {
			return failure
		}
		item.PHP, item.Database, item.Mail, item.Reviewed = rec[1], rec[2], rec[3], true
	}
}
func (i Inventory) Output(format string) ([]byte, error) {
	if len(i.Rows) == 0 {
		return nil, errors.New("the export contains no sites")
	}
	if format == "json" {
		b, err := json.MarshalIndent(i, "", "  ")
		return append(b, '\n'), err
	}
	if format != "csv" {
		return nil, errors.New("choose json or csv output")
	}
	var out bytes.Buffer
	w := csv.NewWriter(&out)
	for _, item := range i.Rows {
		if item.Hold != "" {
			item.PHP = unknown
		}
		if err := w.Write([]string{item.Domain, item.PHP, item.Database, item.Mail}); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return out.Bytes(), w.Error()
}

func Parse(source string, data []byte) (Inventory, error) {
	var report Inventory
	if len(data) == 0 || len(data) > MaxInput {
		return Inventory{}, errors.New("choose a non-empty metadata file up to 4 MiB")
	}
	var err error
	switch strings.ToLower(source) {
	case "plesk":
		err = report.plesk(data)
	case "cpanel":
		err = report.cpanel(data)
	default:
		return Inventory{}, errors.New("choose Plesk or cPanel")
	}
	if err != nil {
		return Inventory{}, err
	}
	return report, nil
}
