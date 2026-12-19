package migration

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"
)

var eaVersion = regexp.MustCompile(`^ea-php([5-9])([0-9])$`)
var badJSON = errors.New("expected a successful WHM API 1 php_get_vhost_versions JSON export")

// Reject ambiguous keys before decoding any records. No input field values
// or source errors are ever interpolated into diagnostics.
func checkJSON(d *json.Decoder, depth int) error {
	if depth > 24 {
		return badJSON
	}
	value, err := d.Token()
	if err != nil {
		return badJSON
	}
	if value != json.Delim('{') && value != json.Delim('[') {
		return nil
	}
	seen := map[string]bool{}
	for d.More() {
		if value == json.Delim('{') {
			token, e := d.Token()
			name, ok := token.(string)
			if !ok || e != nil {
				return badJSON
			}
			name = strings.ToLower(name)
			if seen[name] {
				return badJSON
			}
			seen[name] = true
		}
		if err := checkJSON(d, depth+1); err != nil {
			return err
		}
	}
	if _, err := d.Token(); err != nil {
		return badJSON
	}
	return nil
}

func (i *Inventory) cpanel(b []byte) error {
	i.Source, i.Export = "cPanel", "php_get_vhost_versions"
	d := json.NewDecoder(bytes.NewReader(b))
	if !utf8.Valid(b) || checkJSON(d, 0) != nil {
		return badJSON
	}
	if _, err := d.Token(); err != io.EOF {
		return badJSON
	}
	var packet struct {
		Metadata struct {
			Command         string
			Result, Version json.Number
		}
		Data struct {
			Versions []struct {
				Vhost, Version string
				Suspended      json.Number `json:"is_suspended"`
			}
		}
	}
	if json.Unmarshal(b, &packet) != nil || packet.Metadata.Command != i.Export || packet.Metadata.Result != "1" || packet.Metadata.Version != "1" || len(packet.Data.Versions) == 0 {
		return badJSON
	}
	for _, host := range packet.Data.Versions {
		var hold, version string
		switch host.Suspended {
		case "0":
		case "1":
			hold = "Source account suspended"
		case "":
			hold = "Source suspension status unknown"
		default:
			return badJSON
		}
		if match := eaVersion.FindStringSubmatch(host.Version); match != nil {
			version = match[1] + "." + match[2]
		}
		if err := i.add(host.Vhost, version, hold); err != nil {
			return err
		}
	}
	return nil
}
