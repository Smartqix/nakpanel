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

	"github.com/nakroteck/nakpanel/internal/certificates"
	"github.com/nakroteck/nakpanel/internal/control/serveradmin"
	"github.com/nakroteck/nakpanel/internal/site"
	"github.com/nakroteck/nakpanel/internal/types"
	"golang.org/x/net/html"
)

// Probe the operator-owned login page and the same local mail listeners used
// by Roundcube. Dashboard reads never trigger a probe or supply a URL.
func StartServiceTLSMonitor(ctx context.Context, db *sql.DB, host, peer string, automatic bool) func() types.ServiceTLSStatus {
	host, peer = site.NormalizeDomain(host), site.NormalizeDomain(peer)
	base := types.ServiceTLSStatus{Mail: peer, Webmail: host, Automatic: automatic}
	if host == "" && peer == "" {
		return func() types.ServiceTLSStatus { return base }
	}
	var last atomic.Pointer[types.ServiceTLSStatus]
	client := &http.Client{Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	go func() {
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for ctx.Err() == nil {
			status := base
			if site.ValidateDomain(peer) == nil && net.ParseIP(peer) == nil {
				for port, ready := range map[int]*bool{993: &status.IMAP, 587: &status.Submission, 465: &status.SMTPS} {
					if cert, err := certificates.ProbeLocal(ctx, peer, port); err == nil {
						*ready = true
						if status.MailExpiry.IsZero() || cert.NotAfter.Before(status.MailExpiry) {
							status.MailExpiry = cert.NotAfter
						}
					}
				}
			}
			if site.ValidateDomain(host) == nil && net.ParseIP(host) == nil {
				if cert, err := certificates.ProbeLocal(ctx, host, 443); err == nil {
					status.WebmailExpiry = cert.NotAfter
					status.Login = webmailLoginReady(ctx, client, "https://"+host+"/")
				}
			}
			status.CheckedAt = time.Now()
			last.Store(&status)
			detail := ""
			switch {
			case !status.IMAP:
				detail = "IMAP TLS verification failed on port 993."
			case !status.Submission:
				detail = "SMTP STARTTLS verification failed on port 587."
			case host != "" && !status.Login:
				detail = "Shared webmail HTTPS or Roundcube login check failed."
			case !status.SMTPS:
				detail = "SMTP TLS verification failed on port 465."
			case status.MailExpiry.Before(status.CheckedAt.Add(7*24*time.Hour)) || host != "" && status.WebmailExpiry.Before(status.CheckedAt.Add(7*24*time.Hour)):
				detail = "A mail or webmail certificate expires within seven days. Check DNS and renewal."
			}
			if err := serveradmin.SyncHealthAlert(ctx, db, "maintenance:webmail", "Mail or webmail TLS needs attention", detail); err != nil && ctx.Err() == nil {
				log.Printf("webmail monitor: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() types.ServiceTLSStatus {
		current := last.Load()
		if current == nil || verifiedWebmail(peer, current.CheckedAt.Unix(), time.Now()) == "" {
			return base
		}
		return *current
	}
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
