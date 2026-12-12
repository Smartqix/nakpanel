package provision

import (
	"context"
	"database/sql"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/serveradmin"
	"github.com/nakroteck/nakpanel/internal/site"
	"golang.org/x/net/html"
)

// Probe the operator-owned login page and the same local mail listeners used
// by Roundcube. Dashboard reads never trigger a probe or supply a URL.
func StartWebmailMonitor(ctx context.Context, db *sql.DB, host, peer string) func() string {
	host, peer = site.NormalizeDomain(host), site.NormalizeDomain(peer)
	if host == "" && peer == "" {
		return nil
	}
	var successful atomic.Int64
	client := &http.Client{Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	go func() {
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for ctx.Err() == nil {
			detail := "Check the shared webmail and mail TLS hostnames."
			switch {
			case site.ValidateDomain(host) != nil || site.ValidateDomain(peer) != nil || net.ParseIP(host) != nil || net.ParseIP(peer) != nil:
			case !webmailLoginReady(ctx, client, "https://"+host+"/"):
				detail = "Shared webmail HTTPS or Roundcube login check failed."
			case probeMailClientTLS(ctx, peer, 993) != nil:
				detail = "Webmail IMAP TLS verification failed."
			case probeMailClientTLS(ctx, peer, 587) != nil:
				detail = "Webmail SMTP STARTTLS verification failed."
			default:
				detail = ""
			}
			if detail == "" {
				successful.Store(time.Now().Unix())
			} else {
				successful.Store(0)
			}
			if err := serveradmin.SyncHealthAlert(ctx, db, "maintenance:webmail", "Webmail needs attention", detail); err != nil && ctx.Err() == nil {
				log.Printf("webmail monitor: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() string { return verifiedWebmail(host, successful.Load(), time.Now()) }
}

func verifiedWebmail(host string, last int64, now time.Time) string {
	if last <= 0 || last > now.Unix() || now.Unix()-last >= 600 {
		return ""
	}
	return host
}

func webmailLoginReady(ctx context.Context, client *http.Client, url string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil || req.URL.Scheme != "https" {
		return false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.TLS == nil || len(resp.TLS.VerifiedChains) == 0 || resp.Request.URL.String() != url || resp.StatusCode != http.StatusOK || resp.Header.Get("X-Nakpanel-Webmail") != "roundcube" {
		return false
	}
	tokens := html.NewTokenizer(io.LimitReader(resp.Body, 512<<10))
	var form, user, password bool
	for {
		switch tokens.Next() {
		case html.ErrorToken:
			return false
		case html.EndTagToken:
			if tokens.Token().Data == "form" {
				form = false
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			t := tokens.Token()
			if t.Data == "form" {
				form, user, password = true, false, false
				continue
			}
			if form && t.Data == "input" {
				var name, kind string
				for _, a := range t.Attr {
					switch a.Key {
					case "name":
						name = a.Val
					case "type":
						kind = a.Val
					}
				}
				user = user || name == "_user"
				password = password || name == "_pass" && strings.EqualFold(kind, "password")
				if user && password {
					return true
				}
			}
		}
	}
}
