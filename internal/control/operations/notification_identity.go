package operations

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"net/mail"
	"os"
	"strconv"
	"strings"

	"github.com/nakroteck/nakpanel/internal/site"
)

// Explicit operator approval binds a verified HTTPS origin and SMTP sender to
// a reseller. Re-read at delivery, including retries after an identity change.
func ApprovedNotificationIdentity(id int64, host, from string) bool {
	if host == "" && from == "" {
		return true
	}
	if id <= 0 || host != strings.ToLower(host) || net.ParseIP(host) != nil || site.ValidateDomain(host) != nil {
		return false
	}
	addr, err := mail.ParseAddress(from)
	if err != nil || addr.Address != from || addr.Name != "" || len(from) > 254 || from != strings.ToLower(from) || strings.ContainsAny(from, "\r\n\t ,;|") {
		return false
	}
	_, domain, ok := strings.Cut(from, "@")
	if !ok || site.ValidateDomain(domain) != nil {
		return false
	}
	entry := strconv.FormatInt(id, 10) + "|" + host + "|" + from
	for _, s := range strings.Split(os.Getenv("NAKPANEL_RESELLER_IDENTITIES"), ",") {
		if strings.TrimSpace(s) == entry {
			return true
		}
	}
	return false
}

type notificationKey struct{}

func NotificationFrom(ctx context.Context) string {
	v, _ := ctx.Value(notificationKey{}).(string)
	return v
}
func notificationIdentity(ctx context.Context, tx *sql.Tx, userID int64, role string) (string, string, error) {
	if role != "client" && role != "reseller" {
		return "", "", nil
	}
	var id int64
	var host, from string
	err := tx.QueryRowContext(ctx, `SELECT r.id,r.notification_host,r.notification_from FROM reseller_accounts r
 WHERE r.status='active' AND r.notification_host<>'' AND r.notification_from<>''
 AND EXISTS (SELECT 1 FROM reseller_subscriptions rs WHERE rs.reseller_id=r.id AND rs.status='active')
 AND (($2='reseller' AND r.login_user_id=$1) OR ($2='client' AND r.id=(SELECT MIN(c.reseller_id) FROM customers c WHERE c.login_user_id=$1 AND c.status='active' HAVING count(*)=1)))
 FOR SHARE OF r`, userID, role).Scan(&id, &host, &from)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	if !ApprovedNotificationIdentity(id, host, from) {
		return "", "", nil
	}
	return host, from, nil
}
