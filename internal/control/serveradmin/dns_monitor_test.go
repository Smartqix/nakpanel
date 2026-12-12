package serveradmin

import (
	"context"
	"golang.org/x/net/dns/dnsmessage"
	"net"
	"strings"
	"testing"
	"time"
)

func localSOA(t *testing.T, serial uint32, mode string) string {
	t.Helper()
	server, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Close() })
	go func() {
		buf := make([]byte, 4096)
		for {
			n, addr, err := server.ReadFrom(buf)
			if err != nil {
				return
			}
			var m dnsmessage.Message
			if err = m.Unpack(buf[:n]); err != nil || m.RecursionDesired || len(m.Questions) != 1 || m.Questions[0].Type != dnsmessage.TypeSOA {
				continue
			}
			m.Response = true
			m.Authoritative = mode != "recursive"
			m.Truncated = mode == "truncated"
			if mode == "id" {
				m.ID++
			}
			if mode == "failure" {
				m.RCode = dnsmessage.RCodeServerFailure
			}
			name := m.Questions[0].Name
			if mode == "wrong-zone" {
				name = dnsmessage.MustNewName("other.test.")
			}
			m.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: name, Class: dnsmessage.ClassINET, Type: dnsmessage.TypeSOA}, Body: &dnsmessage.SOAResource{NS: name, MBox: name, Serial: serial}}}
			if msg, err := m.Pack(); err == nil {
				_, _ = server.WriteTo(msg, addr)
			}
		}
	}()
	return server.LocalAddr().String()
}

func TestAuthoritativeFailoverAndDrift(t *testing.T) {
	ctx := context.Background()
	p, s := localSOA(t, 42, ""), localSOA(t, 42, "")
	for _, tc := range []struct {
		p, s  string
		want  int64
		label string
		ok    bool
	}{
		{p, s, 42, "agree on serial 42", true},
		{p, s, 44, "Expected 44", false},
		{p, localSOA(t, 41, ""), 42, "Serial mismatch", false},
		{localSOA(t, 42, "failure"), s, 42, "Secondary answered with serial 42", false},
		{p, localSOA(t, 42, "recursive"), 42, "Secondary unavailable", false},
	} {
		o := probeZone(ctx, "example.test", [2]string{tc.p, tc.s})
		msg, ok := o.describe(tc.want, time.Now())
		if ok != tc.ok || !strings.Contains(msg, tc.label) {
			t.Errorf("%s %v", msg, ok)
		}
		if _, ok = o.describe(42, time.Now().Add(11*time.Minute)); ok {
			t.Error("stale check")
		}
	}
	for _, mode := range []string{"truncated", "id", "wrong-zone", "recursive", "failure"} {
		if _, err := authoritativeSerial(ctx, localSOA(t, 42, mode), "example.test"); err == nil {
			t.Errorf("accepted %s", mode)
		}
	}
	if msg, ok := StartDNSMonitor(ctx, nil, "192.0.2.1", "192.0.2.1")("example.test", 42); ok || !strings.Contains(msg, "monitoring is off") {
		t.Fatal(msg)
	}
}
