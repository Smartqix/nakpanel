// Package sitehook delivers signed, operator-configured site snapshots. River jobs contain neither configuration nor customer data.
package sitehook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/workspace"
	"github.com/nakroteck/nakpanel/internal/gitremote"
	"github.com/nakroteck/nakpanel/internal/site"
	"github.com/riverqueue/river"
)

type Args struct{}

func (Args) Kind() string { return "notify_site_status" }
func (Args) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: "webhooks", MaxAttempts: 1, UniqueOpts: river.UniqueOpts{ByPeriod: time.Minute}}
}

type config struct {
	URL    string `json:"url"`
	Secret string `json:"secret_hex"`
	UserID int64  `json:"client_user_id"`
	SiteID int64  `json:"site_id"`
	Domain string `json:"domain"`
}

var (
	errConfig      = errors.New("invalid site webhook configuration")
	errDestination = errors.New("site webhook destination refused")
	errDelivery    = errors.New("site webhook delivery failed")
)

func loadConfig(path string) ([]config, error) {
	var list []config
	info, err := os.Lstat(path)
	if err != nil || !filepath.IsAbs(path) || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 8192 {
		return nil, errConfig
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errConfig
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, errConfig
	}
	dec := json.NewDecoder(io.LimitReader(f, 8193))
	dec.DisallowUnknownFields()
	if dec.Decode(&list) != nil || dec.Decode(new(any)) != io.EOF || len(list) == 0 || len(list) > 4 {
		return nil, errConfig
	}
	seen := map[int64]bool{}
	for _, c := range list {
		if seen[c.SiteID] {
			return nil, errConfig
		}
		seen[c.SiteID] = true
		key, err := hex.DecodeString(c.Secret)
		if err != nil || len(key) != 32 || c.SiteID <= 0 || c.UserID <= 0 || site.ValidateDomain(c.Domain) != nil {
			return nil, errConfig
		}
		u, err := url.Parse(c.URL)
		if err != nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" || u.Host != u.Hostname() || site.ValidateDomain(u.Hostname()) != nil || net.ParseIP(u.Hostname()) != nil || strings.ContainsAny(c.URL, "?#\\") {
			return nil, errConfig
		}
	}
	return list, nil
}

// Resolve once per connection, validate the full answer and dial the
// validated address directly. TLS still verifies the configured DNS name.
func publicAddress(ips []net.IPAddr) (string, error) {
	if len(ips) == 0 {
		return "", errDestination
	}
	for _, ip := range ips {
		if !gitremote.PublicIP(ip.IP) || ip.Zone != "" || (ip.IP.To4() == nil && ip.IP[0]&0xe0 != 0x20) {
			return "", errDestination
		}
	}
	return net.JoinHostPort(ips[0].IP.String(), "443"), nil
}

func dialPublic(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || port != "443" {
		return nil, errDestination
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, errDestination
	}
	addr, err := publicAddress(ips)
	if err != nil {
		return nil, err
	}
	return (&net.Dialer{Timeout: 4 * time.Second}).DialContext(ctx, network, addr)
}

type Worker struct {
	river.WorkerDefaults[Args]
	db        *sql.DB
	path      string
	transport http.RoundTripper
}

func New(db *sql.DB, path string) *Worker {
	return &Worker{db: db, path: path, transport: &http.Transport{
		DialContext: dialPublic, DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 16 << 10,
	}}
}

func (w *Worker) Work(ctx context.Context, _ *river.Job[Args]) error {
	if w.path == "" {
		return nil
	}
	list, err := loadConfig(w.path)
	if err != nil {
		return err
	}
	var failed error
	for _, c := range list {
		if err := w.deliver(ctx, c); err != nil {
			failed = err
		}
	}
	return failed
}

func (w *Worker) deliver(ctx context.Context, c config) error {
	settings, err := w.preferences(ctx, c)
	if err != nil {
		return errors.New("site webhook preferences unavailable")
	}
	if !settings.Enabled {
		return nil
	}
	// Resolve the client and entitlement scope anew on every attempt. A
	// transferred, renamed or inaccessible resource must never be delivered.
	current, err := workspace.NewStore(w.db).ReadSiteStatus(ctx, auth.SessionUser{ID: c.UserID, Role: auth.RoleClient}, c.SiteID)
	if errors.Is(err, workspace.ErrNotFound) {
		return nil
	}
	if err != nil {
		return errors.New("site webhook status unavailable")
	}
	if current.Domain != c.Domain {
		return nil
	}
	// Successful periodic probes are not changes to the hosting configuration.
	current.LastSuccessfulCheck = nil
	if !settings.Includes("tls") {
		current.TLS = nil
	}
	if !settings.Includes("deployment") {
		current.Deployment = nil
	}
	if !settings.Includes("backup") {
		current.Backup = nil
	}
	if !settings.Includes("mail") {
		current.Mail = nil
	}
	if !settings.Includes("scheduled_tasks") {
		current.Tasks = nil
	}
	body, err := json.Marshal(current)
	if err != nil {
		return errors.New("site webhook encoding failed")
	}
	binding := c.binding()
	digest := sha256.Sum256(body)
	var id string
	// Reserve a one-minute lease without holding a database transaction over
	// the network. Keep the ID stable on retry, coalesce superseded changes.
	err = w.db.QueryRowContext(ctx, `INSERT INTO site_webhook_delivery AS d
 (binding,site_id,user_id,digest,delivery_id,state,next_attempt_at)
 SELECT $1,$2,$3,$4,$5,'delivering',now()+interval '1 minute'
 FROM site_webhook_preferences WHERE binding=$1 AND enabled AND revision=$6 FOR SHARE
 ON CONFLICT (binding) DO UPDATE SET
 delivery_id=CASE WHEN d.digest=excluded.digest THEN d.delivery_id ELSE excluded.delivery_id END,
 failures=CASE WHEN d.digest=excluded.digest THEN d.failures ELSE 0 END,
 digest=excluded.digest,state='delivering',next_attempt_at=excluded.next_attempt_at,updated_at=now()
 WHERE (d.state<>'delivering' OR d.next_attempt_at<=now())
 AND (d.digest<>excluded.digest OR (d.state<>'sent' AND d.next_attempt_at<=now()))
 RETURNING delivery_id`, binding[:], c.SiteID, c.UserID, digest[:], rand.Text(), settings.Revision).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return errors.New("site webhook reservation failed")
	}
	sent := send(ctx, w.transport, c, id, body) == nil
	_, err = w.db.ExecContext(ctx, `UPDATE site_webhook_delivery SET
 state=CASE WHEN $3 THEN 'sent' ELSE 'failed' END,
 failures=CASE WHEN $3 THEN 0 ELSE LEAST(30,failures+1) END,
 next_attempt_at=now()+interval '1 minute' * (1 << LEAST(failures,5)),updated_at=now()
 WHERE binding=$1 AND delivery_id=$2`, binding[:], id, sent)
	if err != nil {
		return errors.New("site webhook receipt unavailable")
	}
	if !sent {
		return errDelivery
	}
	return nil
}

func send(ctx context.Context, transport http.RoundTripper, c config, id string, body []byte) error {
	key, err := hex.DecodeString(c.Secret)
	if err != nil || len(key) != 32 {
		return errConfig
	}
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(timestamp + "." + id + "."))
	mac.Write(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(body))
	if err != nil {
		return errConfig
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Nakpanel-Delivery", id)
	req.Header.Set("X-Nakpanel-Timestamp", timestamp)
	req.Header.Set("X-Nakpanel-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	client := http.Client{Transport: transport, Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(req)
	if err != nil {
		return errDelivery
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return errDelivery
	}
	return nil
}
