package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/dns/dnsmessage"
)

type record struct {
	Name   string   `json:"name"`
	Type   string   `json:"type"`
	Values []string `json:"values"`
}

type expectations struct {
	Zone    string   `json:"zone"`
	Serial  *uint32  `json:"serial"`
	Records []record `json:"records"`
}

var namedTypes = map[string]dnsmessage.Type{
	"NS": dnsmessage.TypeNS, "A": dnsmessage.TypeA, "AAAA": dnsmessage.TypeAAAA,
	"CNAME": dnsmessage.TypeCNAME, "MX": dnsmessage.TypeMX, "TXT": dnsmessage.TypeTXT,
}

var labelRE = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

func validLabels(name string, allowService bool) bool {
	if len(name) > 253 || name == "" {
		return false
	}
	for _, label := range strings.Split(name, ".") {
		if len(label) > 63 {
			return false
		}
		if allowService {
			label = strings.TrimPrefix(label, "_")
		}
		if !labelRE.MatchString(label) {
			return false
		}
	}
	return true
}

func canonicalHost(name string) (string, error) {
	host := strings.ToLower(strings.TrimSuffix(name, "."))
	_, ipErr := netip.ParseAddr(host)
	if ipErr == nil || !validLabels(host, false) || !strings.Contains(host, ".") {
		return "", errors.New("expected a fully qualified DNS name")
	}
	return host, nil
}

func canonicalValue(kind, value string) (string, error) {
	switch kind {
	case "A", "AAAA":
		ip, err := netip.ParseAddr(value)
		if err != nil || ip.Zone() != "" || ip.Is4() != (kind == "A") {
			return "", errors.New("address does not match record type")
		}
		return ip.String(), nil
	case "NS", "CNAME":
		return canonicalHost(value)
	case "MX":
		priority, host, ok := strings.Cut(value, " ")
		n, err := strconv.ParseUint(priority, 10, 16)
		if !ok || err != nil {
			return "", errors.New("expected MX preference and hostname")
		}
		if n == 0 && host == "." {
			return "0 .", nil
		}
		canonical, err := canonicalHost(host)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%d %s", n, canonical), nil
	case "TXT":
		if value == "" || len(value) > 4096 || !utf8.ValidString(value) || strings.IndexFunc(value, unicode.IsControl) >= 0 {
			return "", errors.New("unsupported TXT value")
		}
		return value, nil
	}
	return "", errors.New("unsupported DNS type")
}

func (r record) owner(zone string) string {
	if r.Name == "@" {
		return zone
	}
	return r.Name + "." + zone
}

// Reject repeated and case-folded field names. encoding/json otherwise silently
// accepts both, which makes reviewed DNS changes ambiguous.
func checkKeys(raw json.RawMessage, keys ...string) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	if start, err := d.Token(); err != nil || start != json.Delim('{') {
		return errors.New("expected JSON object")
	}
	seen := map[string]bool{}
	for d.More() {
		token, err := d.Token()
		key, ok := token.(string)
		if err != nil || !ok || !slices.Contains(keys, key) || seen[key] {
			return errors.New("unknown or duplicate JSON field")
		}
		seen[key] = true
		var ignored json.RawMessage
		if err = d.Decode(&ignored); err != nil {
			return errors.New("invalid field value")
		}
	}
	return nil
}

func loadExpected(path string) (expectations, error) {
	var e expectations
	f, err := os.Open(path)
	if err != nil {
		return e, errors.New("cannot open expectations file")
	}
	defer f.Close()
	const maxFile = 128 << 10
	body, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil || len(body) > maxFile || !utf8.Valid(body) || !json.Valid(body) {
		return e, errors.New("expected one UTF-8 JSON document up to 128 KiB")
	}
	if err = checkKeys(body, "zone", "serial", "records"); err != nil {
		return e, err
	}
	var raw struct {
		Records []json.RawMessage `json:"records"`
	}
	if json.Unmarshal(body, &raw) != nil || len(raw.Records) > 24 {
		return e, errors.New("expected at most 24 record sets")
	}
	for i, r := range raw.Records {
		if err = checkKeys(r, "name", "type", "values"); err != nil {
			return e, fmt.Errorf("record %d: %w", i+1, err)
		}
	}
	if json.Unmarshal(body, &e) != nil || e.Serial == nil {
		return e, errors.New("invalid expectations or missing unsigned 32-bit serial")
	}
	if e.Zone, err = canonicalHost(e.Zone); err != nil {
		return e, errors.New("invalid zone")
	}
	seen := map[string]bool{}
	aliases := map[string]bool{}
	web := false
	for i := range e.Records {
		r := &e.Records[i]
		r.Type = strings.ToUpper(r.Type)
		r.Name = strings.ToLower(r.Name)
		key := r.Name + " " + r.Type
		if _, ok := namedTypes[r.Type]; !ok || seen[key] || r.Values == nil || len(r.Values) > 32 || r.Name != "@" && (!validLabels(r.Name, true) || r.Name == e.Zone || strings.HasSuffix(r.Name, "."+e.Zone) || len(r.owner(e.Zone)) > 253) {
			return e, fmt.Errorf("record %d: invalid or duplicated relative name, type or values", i+1)
		}
		seen[key] = true
		if (r.Type == "NS" || r.Type == "MX") && (r.Name != "@" || len(r.Values) == 0) {
			return e, fmt.Errorf("record %d: NS and MX require apex values", i+1)
		}
		if r.Type == "CNAME" && len(r.Values) > 0 {
			if r.Name == "@" || len(r.Values) > 1 {
				return e, fmt.Errorf("record %d: expected one non-apex alias", i+1)
			}
			aliases[r.Name] = true
		}
		if len(r.Values) > 0 && (r.Name == "@" || r.Name == "www") && (r.Type == "A" || r.Type == "AAAA" || r.Type == "CNAME") {
			web = true
		}
		for j, v := range r.Values {
			canonical, err := canonicalValue(r.Type, v)
			if err != nil {
				return e, fmt.Errorf("record %d value %d: %w", i+1, j+1, err)
			}
			if r.Type == "MX" && canonical == "0 ." && len(r.Values) > 1 {
				return e, errors.New("null MX cannot be combined with other destinations")
			}
			if r.Type == "CNAME" && canonical == r.owner(e.Zone) {
				return e, errors.New("self-referencing alias")
			}
			r.Values[j] = canonical
		}
		slices.Sort(r.Values)
		if len(slices.Compact(slices.Clone(r.Values))) != len(r.Values) {
			return e, fmt.Errorf("record %d: duplicate expected value", i+1)
		}
	}
	for _, r := range e.Records {
		if aliases[r.Name] && r.Type != "CNAME" {
			return e, errors.New("alias cannot be checked as another record type")
		}
	}
	if !seen["@ NS"] || !seen["@ MX"] || !seen["@ TXT"] || !web {
		return e, errors.New("require apex NS, MX and TXT plus an apex or www web address or alias")
	}
	return e, nil
}
