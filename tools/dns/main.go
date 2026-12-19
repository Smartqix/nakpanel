// Command dns compares a bounded DNS cutover manifest to explicitly selected
// authoritative DNS server addresses. No resolver discovery or updates.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/netip"
	"os"
	"slices"
	"time"
)

type servers []string

func (s *servers) String() string { return fmt.Sprint([]string(*s)) }
func (s *servers) Set(raw string) error {
	ip, err := netip.ParseAddr(raw)
	if err != nil || ip.Zone() != "" || !ip.Unmap().IsGlobalUnicast() {
		return errors.New("use an explicit unicast IPv4 or IPv6 address")
	}
	value := ip.Unmap().String()
	if len(*s) >= 4 || slices.Contains(*s, value) {
		return errors.New("use up to four distinct addresses")
	}
	*s = append(*s, value)
	return nil
}

func run(args []string, stdout, stderr io.Writer, query lookup) int {
	flags := flag.NewFlagSet("dns", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: dns --expect FILE --server IP [--server IP] [--json] [--timeout 2s]")
		flags.PrintDefaults()
	}
	var ips servers
	flags.Var(&ips, "server", "authoritative IP to compare on port 53 (repeatable)")
	path := flags.String("expect", "", "reviewed zone manifest in JSON")
	asJSON := flags.Bool("json", false, "emit the result as JSON")
	timeout := flags.Duration("timeout", 2*time.Second, "deadline per query including TCP fallback")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		if *asJSON || slices.Contains(args, "--json") {
			_ = json.NewEncoder(stdout).Encode(report{Error: "invalid command line"})
		}
		return 2
	}
	var result report
	code := 0
	if *path == "" || len(ips) == 0 || flags.NArg() != 0 || *timeout < 100*time.Millisecond || *timeout > 10*time.Second {
		result.Error = "supply --expect, one to four explicit --server IPs, and a 100ms to 10s timeout"
		code = 2
	} else if e, err := loadExpected(*path); err != nil {
		result.Error = err.Error()
		code = 2
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		result = compare(ctx, e, ips, *timeout, query)
		if !result.OK {
			code = 1
		}
	}
	if *asJSON {
		if err := json.NewEncoder(stdout).Encode(result); err != nil {
			return 2
		}
	} else {
		if result.Error != "" {
			fmt.Fprintln(stderr, result.Error)
		}
		for _, c := range result.Checks {
			status := "PASS"
			if !c.Match {
				status = "FAIL"
			}
			fmt.Fprintf(stdout, "%s %s %s %s", status, c.Server, c.Name, c.Type)
			if c.Error != "" {
				fmt.Fprintf(stdout, " %s", c.Error)
			} else if !c.Match {
				fmt.Fprintf(stdout, " missing=%q unexpected=%q", c.Missing, c.Unexpected)
			}
			fmt.Fprintln(stdout)
		}
	}
	return code
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, authoritative)) }
