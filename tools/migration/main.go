// Command migration prepares a local, sanitized inventory for Nakpanel's
// Tools & Settings migration preview. It never accesses a source panel.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/nakroteck/nakpanel/internal/control/migration"
)

const maxInput = migration.MaxInput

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
	report, err := migration.Parse(*source, data)
	if err != nil {
		return err
	}
	if *choices != "" {
		mapping, e := readLocal(*choices)
		if e != nil {
			return e
		}
		if err = report.ApplyChoices(mapping); err != nil {
			return err
		}
	}
	b, err := report.Output(*format)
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
