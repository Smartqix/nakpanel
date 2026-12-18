package site

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// CheckWebsiteHTTPS requests the website through the local nginx listener using
// its real hostname and the system trust store. Up to three redirects within
// that HTTPS origin may lead to a successful 2xx response.
func CheckWebsiteHTTPS(ctx context.Context, domain string) error {
	return checkWebsiteHTTPS(ctx, domain, "127.0.0.1:443", nil)
}

func checkWebsiteHTTPS(ctx context.Context, domain, address string, roots *x509.CertPool) error {
	domain = NormalizeDomain(domain)
	if ValidateDomain(domain) != nil || net.ParseIP(domain) != nil {
		return errors.New("invalid website hostname")
	}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", address)
		},
		TLSClientConfig:        &tls.Config{ServerName: domain, RootCAs: roots, MinVersion: tls.VersionTLS12},
		DisableCompression:     true,
		MaxResponseHeaderBytes: 32 << 10,
	}
	defer transport.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 3 || req.URL.Scheme != "https" || req.URL.User != nil ||
				!strings.EqualFold(req.URL.Hostname(), domain) || (req.URL.Port() != "" && req.URL.Port() != "443") {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+domain+"/", nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		if cause := ctx.Err(); cause != nil {
			return cause
		}
		// A malformed Location can include private application data in a client error.
		var certErr *tls.CertificateVerificationError
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			return context.DeadlineExceeded
		case errors.Is(err, context.Canceled):
			return context.Canceled
		case errors.As(err, &certErr):
			return errors.New("website HTTPS certificate verification failed")
		default:
			return errors.New("website HTTPS request failed")
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("website returned HTTP %d", resp.StatusCode)
	}
	return readWebsiteSample(ctx, resp.Body)
}

func readWebsiteSample(ctx context.Context, body io.Reader) error {
	_, err := io.Copy(io.Discard, io.LimitReader(body, 4096))
	// Cancellation can close a stalled connection with a clean EOF. io.Copy
	// treats EOF as success, so check the request deadline before accepting it.
	if cause := ctx.Err(); cause != nil {
		return cause
	}
	return err
}
