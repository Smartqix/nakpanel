package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

const fixture = "testdata/expected.json"

func TestCompareConfiguredAuthoritiesOnly(t *testing.T) {
	e, err := loadExpected(fixture)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"match", "serial", "serial moved", "NS", "MX", "TXT", "extra", "timeout"} {
		t.Run(mode, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			calls := map[string]int{}
			fake := func(ctx context.Context, endpoint, owner, kind, zone string, serial uint32) ([]string, error) {
				if _, ok := ctx.Deadline(); !ok {
					t.Fatal("query deadline missing")
				}
				if endpoint != "192.0.2.1:53" && endpoint != "[2001:db8::53]:53" || zone != e.Zone || serial != *e.Serial {
					t.Fatal("unexpected destination or zone")
				}
				calls[endpoint]++
				second := endpoint == "[2001:db8::53]:53"
				if kind == "SOA" {
					if second && mode == "timeout" {
						return nil, context.DeadlineExceeded
					}
					if second && (mode == "serial" || mode == "serial moved" && calls[endpoint] > 1) {
						return []string{"42"}, nil
					}
					return []string{"2026121901"}, nil
				}
				for _, r := range e.Records {
					if r.Type == kind && owner == r.owner(e.Zone) {
						if second && mode == kind {
							return []string{"unanticipated"}, nil
						}
						if second && mode == "extra" && kind == "A" {
							return append(slices.Clone(r.Values), "192.0.2.100"), nil
						}
						return slices.Clone(r.Values), nil
					}
				}
				t.Fatal("queried an unreviewed name or type")
				return nil, nil
			}
			code := run([]string{"--expect", fixture, "--server", "192.0.2.1", "--server", "2001:db8::53", "--json"}, &stdout, &stderr, fake)
			var out report
			if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			if mode == "match" && (code != 0 || !out.OK) || mode != "match" && (code != 1 || out.OK) {
				t.Fatalf("%s code=%d out=%+v", mode, code, out)
			}
			if calls["192.0.2.1:53"] != len(e.Records)+2 || mode == "timeout" && calls["[2001:db8::53]:53"] != 1 {
				t.Fatalf("calls=%v", calls)
			}
			if mode == "TXT" && (strings.Contains(stdout.String(), "verification=") || strings.Contains(stdout.String(), "unanticipated") || !strings.Contains(stdout.String(), "[redacted]")) {
				t.Fatal("TXT leaked or no redaction")
			}
		})
	}
}

func TestRejectInvalidInputsBeforeSending(t *testing.T) {
	body, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	fake := func(context.Context, string, string, string, string, uint32) ([]string, error) {
		t.Fatal("unexpected network call")
		return nil, nil
	}
	bad := func(args ...string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := run(append(args, "--json"), &stdout, &stderr, fake); code != 2 || !json.Valid(stdout.Bytes()) {
			t.Fatalf("invalid code or JSON for %v, %s", args, stdout.String())
		}
	}
	bad("--expect", fixture)
	for _, ip := range []string{"ns.example.test", "localhost", "192.0.2.1:5353", "0.0.0.0", "::1", "224.0.0.1", "fe80::1%en0", "192.0.2.0/24"} {
		bad("--expect", fixture, "--server", ip)
	}
	bad("--expect", fixture, "--server", "192.0.2.1", "--server", "::ffff:192.0.2.1")
	bad("--expect", fixture, "--server", "192.0.2.1", "--timeout", "0")
	path := filepath.Join(t.TempDir(), "invalid.json")
	for _, pair := range [][2]string{
		{"2026121901", "null"}, {"2026121901", "4294967296"}, {`"zone":`, `"zone":"other.test","zone":`},
		{`"zone":`, `"Zone":`}, {`"www"`, `"www.example.test"`}, {`"www"`, `"*.test"`}, {`"www"`, `"www.elsewhere.test."`},
		{`"CNAME"`, `"ANY"`}, {`"MX"`, `"AXFR"`}, {"10 mail.", "99999 mail."},
		{`"NS"`, `"AAAA"`}, {`"name":"www"`, `"name":"www","name":"mail"`},
		{`"values":[]`, `"values":null`}, {`"ns2.example.test."`, `"NS1.example.test"`},
		{`"ns2.example.test."`, `"192.0.2.1"`},
	} {
		if err = os.WriteFile(path, bytes.Replace(body, []byte(pair[0]), []byte(pair[1]), 1), 0600); err != nil {
			t.Fatal(err)
		}
		bad("--expect", path, "--server", "192.0.2.1")
	}
}

func TestWireValidationAndTCPFallback(t *testing.T) {
	for _, mode := range []string{"txt", "fallback", "non-authoritative", "bad id", "servfail", "wrong owner", "unexpected alias", "wrong question", "truncated", "malformed", "empty", "missing proof", "wrong proof", "network"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			fake := func(_ context.Context, proto, addr string, raw []byte) ([]byte, error) {
				calls++
				var m dnsmessage.Message
				if err := m.Unpack(raw); err != nil {
					t.Fatal(err)
				}
				if m.Response || m.RecursionDesired || len(m.Questions) != 1 || len(m.Answers) != 0 || m.Questions[0].Name.String() != "example.test." || m.Questions[0].Type != dnsmessage.TypeTXT || addr != "192.0.2.1:53" || (calls == 1) != (proto == "udp") {
					t.Fatal("unexpected DNS query")
				}
				m.Response = true
				m.Authoritative = true
				header := dnsmessage.ResourceHeader{Name: m.Questions[0].Name, Class: dnsmessage.ClassINET}
				rr := dnsmessage.Resource{Header: header, Body: &dnsmessage.TXTResource{TXT: []string{"sp", "lit", " case"}}}
				m.Answers = []dnsmessage.Resource{rr}
				switch mode {
				case "fallback":
					m.Truncated = proto == "udp"
				case "non-authoritative":
					m.Authoritative = false
				case "bad id":
					m.ID++
				case "servfail":
					m.RCode = dnsmessage.RCodeServerFailure
				case "wrong owner":
					m.Answers[0].Header.Name = dnsmessage.MustNewName("outside.test.")
				case "unexpected alias":
					m.Answers[0].Body = &dnsmessage.CNAMEResource{CNAME: dnsmessage.MustNewName("outside.test.")}
				case "wrong question":
					m.Questions[0].Type = dnsmessage.TypeA
				case "truncated":
					m.Truncated = true
				case "malformed":
					return []byte{1}, nil
				case "missing proof":
					m.Answers = nil
				case "empty", "wrong proof":
					m.Answers = nil
					if mode == "wrong proof" {
						header.Name = dnsmessage.MustNewName("different.test.")
					}
					m.Authorities = []dnsmessage.Resource{{Header: header, Body: &dnsmessage.SOAResource{NS: dnsmessage.MustNewName("ns.example.test."), MBox: dnsmessage.MustNewName("hostmaster.example.test."), Serial: 1}}}
				case "network":
					return nil, errors.New("network error")
				}
				return m.Pack()
			}
			got, err := ask(context.Background(), "192.0.2.1:53", "example.test", "TXT", "example.test", 1, fake)
			switch mode {
			case "fallback", "txt":
				if err != nil || !slices.Equal(got, []string{"split case"}) || mode == "fallback" && calls != 2 {
					t.Fatalf("got=%v calls=%d err=%v", got, calls, err)
				}
			case "empty":
				if err != nil || len(got) != 0 {
					t.Fatal(err)
				}
			default:
				if err == nil {
					t.Fatal("accepted invalid response")
				}
			}
		})
	}
}

func TestWireRecordTypes(t *testing.T) {
	n := dnsmessage.MustNewName("example.test.")
	target := dnsmessage.MustNewName("Mx.Example.TEST.")
	for _, tc := range []struct {
		typ  dnsmessage.Type
		body dnsmessage.ResourceBody
		want string
	}{
		{dnsmessage.TypeSOA, &dnsmessage.SOAResource{Serial: 4294967295}, "4294967295"},
		{dnsmessage.TypeMX, &dnsmessage.MXResource{Pref: 10, MX: target}, "10 mx.example.test"},
		{dnsmessage.TypeMX, &dnsmessage.MXResource{MX: dnsmessage.MustNewName(".")}, "0 ."},
		{dnsmessage.TypeNS, &dnsmessage.NSResource{NS: target}, "mx.example.test"},
		{dnsmessage.TypeCNAME, &dnsmessage.CNAMEResource{CNAME: target}, "mx.example.test"},
		{dnsmessage.TypeA, &dnsmessage.AResource{A: [4]byte{192, 0, 2, 2}}, "192.0.2.2"},
		{dnsmessage.TypeAAAA, &dnsmessage.AAAAResource{AAAA: [16]byte{0x20, 1, 0xd, 0xb8}}, "2001:db8::"},
	} {
		q := dnsmessage.Question{Name: n, Class: dnsmessage.ClassINET, Type: tc.typ}
		got, err := values(dnsmessage.Message{Answers: []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: n, Class: q.Class, Type: q.Type}, Body: tc.body}}}, q)
		if err != nil || !slices.Equal(got, []string{tc.want}) {
			t.Fatalf("type=%v got=%v err=%v", tc.typ, got, err)
		}
	}
}

func TestOverallTimeoutFailsClosed(t *testing.T) {
	e, err := loadExpected(fixture)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	out := compare(ctx, e, []string{"192.0.2.10"}, time.Second, func(context.Context, string, string, string, string, uint32) ([]string, error) {
		return []string{"2026121901"}, nil
	})
	if out.OK || out.Error == "" {
		t.Fatal("accepted unfinished check")
	}
}

func TestTransportFramesOverMemoryPipe(t *testing.T) {
	for _, mode := range []string{"tcp", "udp", "short TCP", "timeout"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			client, peer := net.Pipe()
			defer client.Close()
			defer peer.Close()
			network := "tcp"
			query := []byte{1, 2, 3}
			want := []byte{0, 3, 1, 2, 3}
			if mode == "udp" {
				network = "udp"
				want = query
			}
			done := make(chan error, 1)
			go func() {
				defer peer.Close()
				received := make([]byte, len(want))
				if _, err := io.ReadFull(peer, received); err != nil || !bytes.Equal(received, want) {
					done <- errors.New("incorrect query framing")
					return
				}
				var err error
				switch mode {
				case "tcp":
					if _, err = peer.Write([]byte{0, 3, 4}); err == nil {
						_, err = peer.Write([]byte{5, 6})
					}
				case "short TCP":
					_, err = peer.Write([]byte{0, 9, 4})
				case "udp":
					_, err = peer.Write([]byte{4, 5, 6})
				case "timeout":
					cancel()
				}
				done <- err
			}()
			body, err := sendQuery(ctx, client, network, query)
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if mode == "udp" || mode == "tcp" {
				if err != nil || !bytes.Equal(body, []byte{4, 5, 6}) {
					t.Fatalf("response=%v err=%v", body, err)
				}
			} else if err == nil {
				t.Fatal("accepted incomplete response")
			}
		})
	}
}

func TestCanonicalValuesAndNegativeContracts(t *testing.T) {
	for _, tc := range []struct{ kind, raw, want string }{
		{"MX", "0 .", "0 ."}, {"MX", "010 Mail.Example.test.", "10 mail.example.test"},
		{"MX", "10 .", ""}, {"A", "2001:db8::1", ""}, {"AAAA", "192.0.2.1", ""},
		{"TXT", "Case Matters", "Case Matters"}, {"TXT", "line\nbreak", ""},
		{"TXT", strings.Repeat("a", 4097), ""}, {"CNAME", "name.test..", ""},
		{"NS", "ns1.test.", "ns1.test"}, {"ANY", "*", ""},
	} {
		v, err := canonicalValue(tc.kind, tc.raw)
		if (err != nil) != (tc.want == "") || v != tc.want {
			t.Errorf("kind=%s value=%q err=%v", tc.kind, v, err)
		}
	}
}
