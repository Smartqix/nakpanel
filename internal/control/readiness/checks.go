// Package readiness separates live database observations from time-limited
// reports supplied by operators or independent monitoring systems.
package readiness

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/operations"
	"github.com/nakroteck/nakpanel/internal/types"
)

type Check struct {
	Name, Label, Tone, Detail, Link, Action string
	At                                      time.Time
}
type Report struct {
	MailByCustomer      map[int64]types.MailSendingStatus
	Checks              []Check
	Reviewed, Attention int
	At                  time.Time
}

func (r *Report) add(name, label, tone, detail, link, action string, at time.Time) {
	r.Checks = append(r.Checks, Check{name, label, tone, detail, link, action, at})
	if tone == "ok" {
		r.Reviewed++
	} else if tone == "fail" {
		r.Attention++
	}
}

type external struct {
	key, title, guidance, link, action string
	ttl                                time.Duration
}

var requirements = []external{
	{"access", "Emergency access", "Verify SSH keys, root credential rotation and provider console recovery.", "/tools-settings/security#ssh", "Review SSH", 90 * 24 * time.Hour},
	{"restore", "Independent restore", "Rebuild a separate host using the remote archive and offline key. Verify sites and mail after reboot.", "/tools-settings/backups", "Open recovery", 30 * 24 * time.Hour},
	{"secondary", "Secondary DNS", "Confirm independent authoritative answers and matching serials during a primary outage.", "/tools-settings/dns", "Review nameservers", 24 * time.Hour},
	{"renewal", "Public renewal", "Verify a renewed certificate on the public website and enabled service endpoints.", "/certificates", "Open certificates", 90 * 24 * time.Hour},
	{"monitor", "External monitoring", "Report independent HTTPS, DNS and mail probes. Alert independently on a missed heartbeat.", "/activity", "View activity", 15 * time.Minute},
	{"isolation", "Customer isolation", "Exercise concurrent traffic, backup and quota limits. Verify other tenants remain available.", "/tools-settings/capacity", "Review capacity", 30 * 24 * time.Hour},
	{"staging", "WordPress staging", "Verify key pages, sign-in, forms and recovery on a clone before updating production.", "/sites", "Open websites", 30 * 24 * time.Hour},
	{"mail", "External mail", "Verify PTR, authentication results, delivery, replies and bounce handling with approved inboxes.", "/tools-settings/mail-server", "Check delivery", 7 * 24 * time.Hour},
	{"endurance", "Endurance test", "Complete the 30–60 day run, four upgrades, reboot and final recovery drill.", "/tools-settings/updates", "View updates", 90 * 24 * time.Hour},
}
var identifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,79}$`)

func Record(ctx context.Context, db *sql.DB, key, actor, ref string, ok bool, at time.Time) error {
	var valid bool
	for _, v := range requirements {
		if v.key == key {
			valid = true
			break
		}
	}
	if !valid || !identifier.MatchString(ref) || !identifier.MatchString(actor) || at.IsZero() || at.After(time.Now()) {
		return errors.New("invalid check, actor, evidence ID or observation time")
	}
	result, err := db.ExecContext(ctx, `INSERT INTO production_checks(name,result,checked_at,reference,actor) VALUES($1,$2,$3,$4,$5)
 ON CONFLICT(name) DO UPDATE SET result=excluded.result,checked_at=excluded.checked_at,reference=excluded.reference,actor=excluded.actor,recorded_at=now()
 WHERE production_checks.checked_at<excluded.checked_at`, key, ok, at, ref, actor)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return errors.New("check superseded by an equal or newer observation")
	}
	return nil
}
func (r *Report) evidence(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, "SELECT name,result,checked_at,reference,actor FROM production_checks")
	if err != nil {
		return err
	}
	defer rows.Close()
	type observation struct {
		ok         bool
		at         time.Time
		ref, actor string
	}
	seen := map[string]observation{}
	for rows.Next() {
		var key string
		var o observation
		if err = rows.Scan(&key, &o.ok, &o.at, &o.ref, &o.actor); err != nil {
			return err
		}
		seen[key] = o
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, v := range requirements {
		o, found := seen[v.key]
		label, tone, detail := "Untested", "pend", v.guidance
		if found {
			detail = fmt.Sprintf("%s · %s · %s", o.actor, o.ref, detail)
			switch {
			case !o.ok:
				label, tone = "Failed", "fail"
			case r.At.Sub(o.at) >= v.ttl || o.at.After(r.At):
				label = "Stale"
			default:
				label, tone = "Reported pass", "ok"
			}
		}
		r.add(v.title, label, tone, detail, v.link, v.action, o.at)
	}
	return nil
}

func Inspect(ctx context.Context, db *sql.DB, inv *types.ServerInventory, fresh bool) (Report, error) {
	r := Report{At: time.Now().UTC()}
	if db == nil {
		return Report{}, errors.New("database unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	local := func(name string, ok bool, detail, link, action string) {
		label, tone := "Check needed", "fail"
		if ok {
			label, tone = "Passed", "ok"
		}
		r.add(name, label, tone, detail, link, action, r.At)
	}
	var total, enrolled, codes int
	var required bool
	err := db.QueryRowContext(ctx, `SELECT count(*),count(t.confirmed_at),count(*) FILTER(WHERE EXISTS(SELECT FROM user_recovery_codes c WHERE c.user_id=u.id AND used_at IS NULL)),(SELECT require_totp_admin FROM security_settings WHERE id) FROM users u LEFT JOIN user_totp t ON t.user_id=u.id WHERE u.role='admin' AND NOT u.login_disabled`).Scan(&total, &enrolled, &codes, &required)
	if err != nil {
		return Report{}, err
	}
	policy := "optional"
	if required {
		policy = "required"
	}
	local("Administrator security", total > 0 && enrolled == total && required && codes == total, fmt.Sprintf("Two-factor sign-in is %s. %d of %d administrators enrolled, %d with unused recovery codes.", policy, enrolled, total, codes), "/account/2fa", "Account security")
	var remote, healthy, bad int
	var latest sql.NullTime
	err = db.QueryRowContext(ctx, `WITH copies AS (
 SELECT d.last_error,d.include_mail_data,b.completed_at AS copied,b.verified_at,b.manifest
 FROM server_backup_destinations d
 LEFT JOIN LATERAL (
   SELECT completed_at,verified_at,manifest FROM server_backups
   WHERE destination_id=d.id AND status='active' AND scheduled
   ORDER BY completed_at DESC NULLS LAST,id DESC LIMIT 1
 ) b ON true
 WHERE d.enabled AND d.kind IN ('sftp','s3') AND trim(d.schedule_cron)<>''
 )
 SELECT count(*),count(*) FILTER(WHERE copied BETWEEN now()-interval '26 hours' AND now()
 AND verified_at BETWEEN now()-interval '26 hours' AND now() AND last_error=''
 AND include_mail_data AND manifest @> '{"mail_included":true}'::jsonb),
 max(copied),count(*) FILTER(WHERE last_error<>'') FROM copies`).Scan(&remote, &healthy, &latest, &bad)
	if err != nil {
		return Report{}, err
	}
	label, tone := "Not scheduled", "fail"
	switch {
	case remote == 0:
	case bad > 0:
		label = "Failed"
	case !latest.Valid:
		label, tone = "Awaiting copy", "pend"
	case remote != healthy:
		label = "Check coverage"
	default:
		label, tone = "Verified", "ok"
	}
	r.add("Remote server backups", label, tone, fmt.Sprintf("%d of %d remote schedules include mail in both the settings and the latest verified archive within 26 hours. Confirm storage independence separately.", healthy, remote), "/tools-settings/backups", "Manage backups", latest.Time)
	var zones, drift, externalCount, web, tls, critical, refused, paused int
	err = db.QueryRowContext(ctx, `SELECT count(*) FILTER(WHERE mode='primary'),count(*) FILTER(WHERE mode='primary' AND (status<>'active' OR desired_revision<>applied_revision OR template_status='failed')),count(*) FILTER(WHERE mode='secondary') FROM dns_zones`).Scan(&zones, &drift, &externalCount)
	if err != nil {
		return Report{}, err
	}
	if zones == 0 {
		r.add("Zone publication", "No primary zones", "susp", fmt.Sprintf("%d secondary zones on this host. Verify any external provider separately.", externalCount), "/tools-settings/dns", "DNS settings", r.At)
	} else {
		local("Zone publication", drift == 0, fmt.Sprintf("%d primary zones, %d out of sync. %d secondary zones on this host.", zones, drift, externalCount), "/tools-settings/dns", "DNS settings")
	}
	err = db.QueryRowContext(ctx, `SELECT count(*),count(*) FILTER(WHERE tls_status<>'active' OR tls_expires_at IS NULL OR tls_expires_at<now()+interval '14 days' OR tls_issuer='local-self-signed') FROM sites WHERE status='active' AND removal_state='none' AND web_mode NOT IN ('mail','dns')`).Scan(&web, &tls)
	if err != nil {
		return Report{}, err
	}
	if web > 0 {
		local("Website certificates", tls == 0, fmt.Sprintf("%d of %d active sites have missing, self-signed, failed or expiring certificates.", tls, web), "/certificates", "Review SSL")
	} else {
		r.add("Website certificates", "No sites", "susp", "No active website certificates to evaluate.", "/sites", "Open websites", r.At)
	}
	critical, err = operations.CurrentCriticalCount(ctx, db)
	if err != nil {
		return Report{}, err
	}
	local("Critical incidents", critical == 0, fmt.Sprintf("%d unresolved critical issues, including acknowledged issues.", critical), "/activity", "Investigate")
	rows, err := db.QueryContext(ctx, "SELECT customer_id,hourly_limit,paused,refused FROM mail_sending_status")
	if err != nil {
		return Report{}, err
	}
	r.MailByCustomer = make(map[int64]types.MailSendingStatus)
	for rows.Next() {
		var status types.MailSendingStatus
		if err := rows.Scan(&status.CustomerID, &status.Limit, &status.Paused, &status.Refused); err != nil {
			rows.Close()
			return Report{}, err
		}
		r.MailByCustomer[status.CustomerID] = status
		refused += status.Refused
		if status.Paused {
			paused++
		}
	}
	if err := rows.Err(); err != nil {
		return Report{}, err
	}
	local("Outbound mail", paused+refused == 0, fmt.Sprintf("%d paused customers and %d external recipient refusals this UTC hour.", paused, refused), "/tools-settings/mail-server#customer-sending", "Sending limits")
	r.capacity(inv, fresh)
	if err = r.wordpress(ctx, db); err != nil {
		return Report{}, err
	}
	if err = r.evidence(ctx, db); err != nil {
		return Report{}, err
	}
	return r, nil
}

func (r *Report) capacity(inv *types.ServerInventory, fresh bool) {
	var stamp time.Time
	if inv != nil {
		stamp = inv.CheckedAt
	}
	remaining := 101
	fpmLabel, fpmTone, fpmDetail := "Unavailable", "pend", "Refresh server inventory to review recent worker limits."
	if fresh && inv != nil && !stamp.IsZero() && r.At.Sub(stamp) < 5*time.Minute && !stamp.After(r.At) {
		fpmDetail = fmt.Sprintf("%d worker limit warnings in the last hour across %d of 3 PHP-FPM log tails.", inv.FPMWarnings, inv.FPMLogsRead)
		if inv.FPMWarnings > 0 {
			fpmLabel, fpmTone = "At capacity", "fail"
		} else if inv.FPMLogsRead == 3 {
			fpmLabel, fpmTone = "No warnings", "ok"
		}
		for _, f := range inv.Filesystems {
			if f.Mountpoint != "/" && f.Mountpoint != "/home" && f.Mountpoint != "/var" {
				continue
			}
			if f.TotalBytes <= 0 || f.TotalInodes <= 0 {
				remaining = 101
				break
			}
			remaining = min(remaining, int(100*float64(f.AvailableBytes)/float64(f.TotalBytes)), int(100*float64(f.AvailableInodes)/float64(f.TotalInodes)))
		}
	}
	label, tone, detail := "Unavailable", "pend", "Refresh server inventory to measure disk and inode capacity."
	if remaining <= 100 {
		label, tone = "Passed", "ok"
		if remaining <= 15 {
			label, tone = "Low space", "fail"
		}
		detail = fmt.Sprintf("%d%% minimum free space or free inodes across reported system and hosting volumes.", remaining)
	}
	r.add("Storage capacity", label, tone, detail, "/tools-settings/server", "Server overview", stamp)
	r.add("PHP workers", fpmLabel, fpmTone, fpmDetail, "/tools-settings/php", "Review PHP", stamp)
}

func (r *Report) wordpress(ctx context.Context, db *sql.DB) error {
	var feed sql.NullTime
	if err := db.QueryRowContext(ctx, "SELECT max(published) FROM production_feed WHERE id").Scan(&feed); err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, `SELECT s.id,s.domain,w.last_scanned_at,w.checksum_status,w.observed_state,
 coalesce(w.inventory->>'updates_available','0'),
 (SELECT string_agg(DISTINCT concat(a.severity,' · ',a.slug,' ',a.version,' · ',a.reference),', ' ORDER BY concat(a.severity,' · ',a.slug,' ',a.version,' · ',a.reference)) FROM production_advisories a
 JOIN LATERAL (
 SELECT 'core' kind,'wordpress' slug,w.installed_version version
 UNION ALL SELECT 'plugin',v->>'slug',v->>'version' FROM jsonb_array_elements(w.plugins) v
 UNION ALL SELECT 'theme',v->>'slug',v->>'version' FROM jsonb_array_elements(w.themes) v
 ) item ON (a.kind,a.slug,a.version)=(item.kind,item.slug,item.version))
 FROM wordpress_instances w JOIN sites s ON s.id=w.site_id WHERE w.desired_state='present' AND s.status='active' ORDER BY s.domain`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var domain, checksum, state, updates string
		var matches sql.NullString
		var last sql.NullTime
		if err = rows.Scan(&id, &domain, &last, &checksum, &state, &updates, &matches); err != nil {
			return err
		}
		label, tone, detail := "Reviewed", "ok", "No exact advisory matches in the imported list."
		switch {
		case matches.Valid:
			label, tone, detail = "Advisory", "fail", "Check affected versions before deploying. "+matches.String
		case state != "healthy" || checksum != "valid":
			label, tone, detail = "Check needed", "fail", "Verify core checksums and installation health."
		case !last.Valid || last.Time.After(r.At) || r.At.Sub(last.Time) > 24*time.Hour:
			label, tone, detail = "Stale", "pend", "Refresh WordPress inventory before updating."
		case !feed.Valid || feed.Time.After(r.At) || r.At.Sub(feed.Time) > 7*24*time.Hour:
			label, tone, detail = "Missing feed", "pend", "Import a reviewed advisory list published within seven days."
		}
		r.add(domain+" · WordPress", label, tone, updates+" updates available. "+detail, fmt.Sprintf("/sites/%d?tab=wordpress", id), "Open Toolkit", last.Time)
	}
	return rows.Err()
}
