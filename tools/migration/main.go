// Command migration prepares a local, sanitized inventory for Nakpanel's
// Tools & Settings migration preview. It never accesses a source panel.
package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"regexp"
	"strings"

	"github.com/nakroteck/nakpanel/internal/site"
)

const maxInput = 4 << 20
const unknown = "review"

var runtimeValue = regexp.MustCompile(`^(static|[1-9][.][0-9]{1,2})$`)

type row struct {
	Domain   string `json:"domain"`
	PHP      string `json:"php"`
	Database string `json:"database"`
	Mail     string `json:"mail"`
	Hold     string `json:"hold,omitempty"`
	Reviewed bool   `json:"reviewed"`
}
type inventory struct {
	Source string `json:"source"`
	Export string `json:"export"`
	Rows   []row  `json:"rows"`
}

func readLocal(path string) ([]byte, error) {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxInput {
		return nil, errors.New("use a regular local file up to 4 MiB")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, errors.New("cannot open local file")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxInput+1))
	if err != nil || len(data) > maxInput {
		return nil, errors.New("cannot read input within the 4 MiB limit")
	}
	return data, nil
}
func (i *inventory) add(domain, php, hold string) error {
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
	i.Rows = append(i.Rows, row{Domain: domain, PHP: php, Database: unknown, Mail: unknown, Hold: hold})
	return nil
}

// Choices refer to an existing source row, never an arbitrary new destination.
// A held row requires inspection of its source status, not a runtime override.
func (i *inventory) applyChoices(raw []byte) error {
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
		if !runtimeValue.MatchString(rec[1]) || (rec[2] != "none" && rec[2] != "mariadb" && rec[2] != "mysql" && rec[2] != "postgres") || (rec[3] != "none" && rec[3] != "imap" && rec[3] != "external") {
			return failure
		}
		var item *row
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
func (i inventory) output(format string) ([]byte, error) {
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
func run() error {
	source := flag.String("source", "", "plesk or cpanel")
	input := flag.String("input", "", "local XML or JSON export")
	choices := flag.String("choices", "", "optional reviewed CSV rows")
	format := flag.String("format", "json", "json or csv")
	flag.Parse()
	if flag.NArg() != 0 || *input == "" {
		return errors.New("provide -source and -input, see -help")
	}
	data, err := readLocal(*input)
	if err != nil {
		return err
	}
	var report inventory
	switch strings.ToLower(*source) {
	case "plesk":
		err = report.plesk(data)
	case "cpanel":
		err = report.cpanel(data)
	default:
		return errors.New("choose plesk or cpanel")
	}
	if err != nil {
		return err
	}
	if *choices != "" {
		mapping, e := readLocal(*choices)
		if e != nil {
			return e
		}
		if err = report.applyChoices(mapping); err != nil {
			return err
		}
	}
	b, err := report.output(*format)
	if err != nil {
		return err
	}
	_, err = os.Stdout.Write(b)
	return err
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "migration:", err)
		os.Exit(1)
	}
}
