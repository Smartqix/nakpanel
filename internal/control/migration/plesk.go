package migration

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"
)

var badXML = errors.New("expected successful Plesk site/get or webspace/get XML with gen_info")
var handlerID = regexp.MustCompile(`^plesk-php([5-9])([0-9])-(?:fpm|fpm-dedicated|fastcgi|cgi)$`)

type pleskResult struct {
	Status []string `xml:"status"`
	Data   []struct {
		Info []struct {
			ASCII  []string `xml:"ascii-name"`
			Name   []string `xml:"name"`
			Type   []string `xml:"htype"`
			Status []string `xml:"status"`
		} `xml:"gen_info"`
		Properties []struct {
			Name  []string `xml:"name"`
			Value []string `xml:"value"`
		} `xml:"hosting>vrt_hst>property"`
	} `xml:"data"`
}

func (i *Inventory) result(r pleskResult) error {
	if len(r.Status) != 1 || r.Status[0] != "ok" || len(r.Data) != 1 || len(r.Data[0].Info) != 1 {
		return badXML
	}
	info := r.Data[0].Info[0]
	if len(info.Name) != 1 || len(info.ASCII) > 1 || len(info.Type) != 1 || len(info.Status) != 1 {
		return badXML
	}
	domain := info.Name[0]
	if len(info.ASCII) == 1 {
		if len(domain) == utf8.RuneCountInString(domain) && !strings.EqualFold(domain, info.ASCII[0]) {
			return badXML
		}
		domain = info.ASCII[0]
	}
	var hold, version string
	if info.Type[0] != "vrt_hst" {
		hold = "Review forwarding or non-web hosting"
	}
	if info.Status[0] != "0" {
		hold = "Source site inactive or status unknown"
	}
	seen := map[string]bool{}
	for _, prop := range r.Data[0].Properties {
		if len(prop.Name) != 1 || len(prop.Value) != 1 {
			return badXML
		}
		key := prop.Name[0]
		if key != "php" && key != "php_handler_id" {
			return errors.New("remove unrelated Plesk hosting properties before import")
		}
		if seen[key] {
			return badXML
		}
		seen[key] = true
		v := prop.Value[0]
		if key == "php" && v != "true" && v != "1" && v != "on" {
			hold = "Check application type and disabled PHP"
		}
		if key == "php_handler_id" {
			if match := handlerID.FindStringSubmatch(v); match != nil {
				version = match[1] + "." + match[2]
			}
		}
	}
	return i.add(domain, version, hold)
}

// Go's XML decoder has no external entity resolver. Forbid all declarations,
// processing instructions other than the XML header, and namespaced tags.
func (i *Inventory) plesk(b []byte) error {
	i.Source = "Plesk"
	d := xml.NewDecoder(bytes.NewReader(b))
	var stack []string
	done := false
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return badXML
		}
		switch t := tok.(type) {
		case xml.Directive:
			return badXML
		case xml.ProcInst:
			if t.Target != "xml" || len(stack) > 0 || done {
				return badXML
			}
		case xml.CharData:
			if len(stack) < 4 && strings.TrimSpace(string(t)) != "" {
				return badXML
			}
		case xml.StartElement:
			if done || t.Name.Space != "" || len(stack) >= 24 {
				return badXML
			}
			if len(stack) > 0 {
				switch stack[len(stack)-1] {
				case "name", "ascii-name", "status", "htype", "value":
					return badXML
				}
			}
			n := t.Name.Local
			switch len(stack) {
			case 0:
				if n != "packet" {
					return badXML
				}
			case 1:
				if (n != "site" && n != "webspace") || i.Export != "" {
					return badXML
				}
				i.Export = n + "/get"
			case 2:
				if n != "get" {
					return badXML
				}
			case 3:
				if n != "result" {
					return badXML
				}
			}
			stack = append(stack, n)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
			done = len(stack) == 0
		}
	}
	if !done {
		return badXML
	}
	var packet struct {
		Site     []pleskResult `xml:"site>get>result"`
		Webspace []pleskResult `xml:"webspace>get>result"`
	}
	if xml.Unmarshal(b, &packet) != nil {
		return badXML
	}
	results := append(packet.Site, packet.Webspace...)
	if len(results) == 0 {
		return badXML
	}
	for _, r := range results {
		if err := i.result(r); err != nil {
			return err
		}
	}
	return nil
}
