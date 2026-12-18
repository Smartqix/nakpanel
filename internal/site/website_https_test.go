package site

import (
	"context"
	"crypto/x509"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestWebsiteHTTPSOriginAndRedirects(t *testing.T) {
	for _, tc := range []struct {
		name, redirect   string
		status, requests int
		ok               bool
	}{
		{"page", "", 200, 1, true},
		{"empty page", "", 204, 1, true},
		{"same host login", "/login", 200, 2, true},
		{"same host default port", "https://example.com:443/login", 200, 2, true},
		{"external", "https://other.example.com/login", 200, 1, false},
		{"plaintext", "http://example.com/login", 200, 1, false},
		{"alternate port", "https://example.com:8443/login", 200, 1, false},
		{"credentials", "https://user@example.com/login", 200, 1, false},
		{"malformed redirect", "https://%zz/private-token", 200, 1, false},
		{"redirect loop", "/", 200, 4, false},
		{"missing", "", 404, 1, false},
		{"PHP gateway unavailable", "", 502, 1, false},
		{"broken target", "/login", 503, 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.Method != "GET" || (r.Host != "example.com" && r.Host != "example.com:443") || r.TLS.ServerName != "example.com" {
					t.Errorf("unexpected request: method=%s Host=%s SNI=%s", r.Method, r.Host, r.TLS.ServerName)
				}
				if tc.redirect != "" && r.URL.Path == "/" {
					http.Redirect(w, r, tc.redirect, http.StatusFound)
					return
				}
				w.WriteHeader(tc.status)
			}))
			defer server.Close()
			roots := x509.NewCertPool()
			roots.AddCert(server.Certificate())
			err := checkWebsiteHTTPS(context.Background(), "ExAmPlE.CoM.", server.Listener.Addr().String(), roots)
			if err != nil && strings.Contains(err.Error(), "private-token") {
				t.Fatal("redirect details escaped into the probe error")
			}
			if (err == nil) != tc.ok || int(requests.Load()) != tc.requests {
				t.Fatalf("probe: err=%v requests=%d", err, requests.Load())
			}
		})
	}
}

func TestWebsiteHTTPSRequiresVerifiedCertificateAndValidHostname(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("unverified request reached application") }))
	defer server.Close()
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	for _, tc := range []struct {
		domain string
		roots  *x509.CertPool
	}{
		{"example.com", x509.NewCertPool()}, {"other.invalid", roots}, {"127.0.0.1", roots}, {"example.com:443", roots}, {"localhost", roots},
	} {
		if err := checkWebsiteHTTPS(context.Background(), tc.domain, server.Listener.Addr().String(), tc.roots); err == nil {
			t.Fatalf("accepted %q", tc.domain)
		}
	}
}

func TestWebsiteHTTPSBoundsBodyAndHonorsDeadline(t *testing.T) {
	for _, size := range []int{0, 4096} {
		t.Run(map[int]string{0: "stalled body", 4096: "bounded sample"}[size], func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
				io.WriteString(w, strings.Repeat("x", size))
				w.(http.Flusher).Flush()
				<-r.Context().Done()
			}))
			defer server.Close()
			roots := x509.NewCertPool()
			roots.AddCert(server.Certificate())
			ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
			defer cancel()
			err := checkWebsiteHTTPS(ctx, "example.com", server.Listener.Addr().String(), roots)
			if size == 0 && !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("stalled probe: %v", err)
			}
			if size > 0 && err != nil {
				t.Fatalf("bounded body: %v", err)
			}
		})
	}
}

type cancelAtEOF struct{ cancel context.CancelFunc }

func (r cancelAtEOF) Read([]byte) (int, error) {
	r.cancel()
	return 0, io.EOF
}

func TestWebsiteHTTPSDoesNotAcceptCanceledEOF(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := readWebsiteSample(ctx, cancelAtEOF{cancel}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation even when the body ends cleanly, got %v", err)
	}
}
