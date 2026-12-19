package main

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

type lookup func(context.Context, string, string, string, string, uint32) ([]string, error)

func exchange(ctx context.Context, network, endpoint string, query []byte) ([]byte, error) {
	c, err := (&net.Dialer{}).DialContext(ctx, network, endpoint)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	return sendQuery(ctx, c, network, query)
}

func sendQuery(ctx context.Context, c net.Conn, network string, query []byte) ([]byte, error) {
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	deadline, ok := ctx.Deadline()
	if !ok {
		return nil, errors.New("missing query timeout")
	}
	if err := c.SetDeadline(deadline); err != nil {
		return nil, err
	}
	if network == "tcp" {
		query = append(binary.BigEndian.AppendUint16(nil, uint16(len(query))), query...)
	}
	if n, err := c.Write(query); err != nil {
		return nil, err
	} else if n != len(query) {
		return nil, io.ErrShortWrite
	}
	if network == "udp" {
		packet := make([]byte, 65535)
		n, err := c.Read(packet)
		return packet[:n], err
	}
	var size [2]byte
	if _, err := io.ReadFull(c, size[:]); err != nil {
		return nil, err
	}
	body := make([]byte, binary.BigEndian.Uint16(size[:]))
	_, err := io.ReadFull(c, body)
	return body, err
}

type exchangeFunc func(context.Context, string, string, []byte) ([]byte, error)

func authoritative(ctx context.Context, endpoint, owner, kind, zone string, serial uint32) ([]string, error) {
	return ask(ctx, endpoint, owner, kind, zone, serial, exchange)
}

func ask(ctx context.Context, endpoint, owner, kind, zone string, serial uint32, transport exchangeFunc) ([]string, error) {
	typ, ok := namedTypes[kind]
	if kind == "SOA" {
		typ = dnsmessage.TypeSOA
	} else if !ok {
		return nil, errors.New("unsupported type")
	}
	name, err := dnsmessage.NewName(owner + ".")
	if err != nil {
		return nil, err
	}
	q := dnsmessage.Question{Name: name, Class: dnsmessage.ClassINET, Type: typ}
	var id [2]byte
	if _, err = rand.Read(id[:]); err != nil {
		return nil, err
	}
	query := dnsmessage.Message{Header: dnsmessage.Header{ID: binary.BigEndian.Uint16(id[:])}, Questions: []dnsmessage.Question{q}}
	wire, err := query.Pack()
	if err != nil {
		return nil, err
	}
	for _, proto := range []string{"udp", "tcp"} {
		body, err := transport(ctx, proto, endpoint, wire)
		if err != nil {
			return nil, fmt.Errorf("%s query failed: %w", proto, err)
		}
		var parser dnsmessage.Parser
		h, err := parser.Start(body)
		if err != nil || h.ID != query.ID || !h.Response || h.OpCode != 0 {
			return nil, errors.New("unmatched response header")
		}
		question, err := parser.Question()
		if err != nil || question != q {
			return nil, errors.New("unmatched question")
		}
		if _, err = parser.Question(); !errors.Is(err, dnsmessage.ErrSectionDone) {
			return nil, errors.New("unexpected question count")
		}
		if h.Truncated && proto == "udp" {
			continue
		}
		if h.Truncated || !h.Authoritative {
			return nil, errors.New("truncated or non-authoritative reply")
		}
		if h.RCode != dnsmessage.RCodeSuccess {
			return nil, fmt.Errorf("DNS response %s", h.RCode)
		}
		var reply dnsmessage.Message
		if err = reply.Unpack(body); err != nil || containsOPT(reply.Additionals) {
			return nil, errors.New("malformed DNS response")
		}
		if len(reply.Answers) == 0 {
			// Empty NOERROR is insufficient. Require the expected zone’s SOA
			// and serial in the authority section of a negative answer.
			if len(reply.Authorities) != 1 {
				return nil, errors.New("missing negative SOA proof")
			}
			proof := reply.Authorities[0]
			soa, ok := proof.Body.(*dnsmessage.SOAResource)
			if !ok || proof.Header.Class != q.Class || !strings.EqualFold(proof.Header.Name.String(), zone+".") || soa.Serial != serial {
				return nil, errors.New("incorrect negative SOA proof")
			}
		}
		return values(reply, q)
	}
	return nil, errors.New("no complete response")
}

func containsOPT(records []dnsmessage.Resource) bool {
	for _, rr := range records {
		if rr.Header.Type == dnsmessage.TypeOPT {
			return true
		}
	}
	return false
}

func values(reply dnsmessage.Message, q dnsmessage.Question) ([]string, error) {
	result := []string{}
	for _, rr := range reply.Answers {
		if rr.Header.Type != q.Type || rr.Header.Class != q.Class || !strings.EqualFold(rr.Header.Name.String(), q.Name.String()) {
			return nil, errors.New("unexpected answer owner, alias, type or class")
		}
		var v string
		switch r := rr.Body.(type) {
		case *dnsmessage.SOAResource:
			v = strconv.FormatUint(uint64(r.Serial), 10)
		case *dnsmessage.NSResource:
			v = strings.ToLower(strings.TrimSuffix(r.NS.String(), "."))
		case *dnsmessage.MXResource:
			target := r.MX.String()
			if target != "." {
				target = strings.ToLower(strings.TrimSuffix(target, "."))
			}
			v = fmt.Sprintf("%d %s", r.Pref, target)
		case *dnsmessage.AResource:
			v = netip.AddrFrom4(r.A).String()
		case *dnsmessage.AAAAResource:
			v = netip.AddrFrom16(r.AAAA).String()
		case *dnsmessage.CNAMEResource:
			v = strings.ToLower(strings.TrimSuffix(r.CNAME.String(), "."))
		case *dnsmessage.TXTResource:
			v = strings.Join(r.TXT, "")
			if _, err := canonicalValue("TXT", v); err != nil {
				return nil, err
			}
		default:
			return nil, errors.New("unsupported DNS answer")
		}
		result = append(result, v)
	}
	if q.Type == dnsmessage.TypeSOA && len(result) != 1 {
		return nil, errors.New("expected exactly one apex SOA")
	}
	if len(result) > 64 {
		return nil, errors.New("too many answers")
	}
	slices.Sort(result)
	return slices.Compact(result), nil
}

type check struct {
	Server     string   `json:"server"`
	Name       string   `json:"name"`
	Type       string   `json:"type"`
	Match      bool     `json:"match"`
	Missing    []string `json:"missing,omitempty"`
	Unexpected []string `json:"unexpected,omitempty"`
	Error      string   `json:"error,omitempty"`
}

type report struct {
	Zone   string  `json:"zone,omitempty"`
	OK     bool    `json:"ok"`
	Checks []check `json:"checks,omitempty"`
	Error  string  `json:"error,omitempty"`
}

func difference(kind string, a, b []string) []string {
	var diff []string
	for _, v := range a {
		if slices.Contains(b, v) {
			continue
		}
		if kind == "TXT" {
			v = "[redacted]"
		}
		diff = append(diff, v)
	}
	return diff
}

func compare(ctx context.Context, e expectations, servers []string, timeout time.Duration, query lookup) report {
	out := report{Zone: e.Zone, OK: len(servers) > 0}
	soa := record{Name: "@", Type: "SOA", Values: []string{strconv.FormatUint(uint64(*e.Serial), 10)}}
	records := append([]record{soa}, e.Records...)
	records = append(records, soa)
	for _, ip := range servers {
		for _, r := range records {
			c := check{Server: ip, Name: r.owner(e.Zone), Type: r.Type}
			sub, cancel := context.WithTimeout(ctx, timeout)
			observed, err := query(sub, net.JoinHostPort(ip, "53"), c.Name, c.Type, e.Zone, *e.Serial)
			cancel()
			if err != nil {
				c.Error = err.Error()
			} else {
				c.Missing = difference(r.Type, r.Values, observed)
				c.Unexpected = difference(r.Type, observed, r.Values)
				c.Match = len(c.Missing) == 0 && len(c.Unexpected) == 0
			}
			out.OK = out.OK && c.Match
			out.Checks = append(out.Checks, c)
			if ctx.Err() != nil {
				out.OK = false
				out.Error = "overall deadline exceeded"
				return out
			}
			// A server that cannot prove authority receives no further questions.
			if err != nil && r.Type == "SOA" {
				break
			}
		}
	}
	return out
}
