// Package failure turns raw system output into a cause and a next step written
// for the person looking at it. The raw text is never thrown away: pages keep it
// one click below under "Technical details".
package failure

import (
	"slices"
	"strings"
)

// Cause says what went wrong and what to do about it. Topic is stable, so the
// browser can match it to its own guidance.
type Cause struct {
	Topic string `json:"topic"`
	Title string `json:"title"`
	Next  string `json:"next"`
}

type rule struct {
	kinds []string // Empty matches every kind.
	any   []string // One of these must appear in the lower-case text.
	cause Cause
}

var (
	certificateKinds = []string{"tls", "issue_cert", "install_custom_cert"}
	backupKinds      = []string{"backup", "create_backup", "server_backup"}
	deployKinds      = []string{"deploy_php_release", "rollback_php_release", "php_application"}
)

// rules run in order. Specific causes come before general ones.
var rules = []rule{
	{[]string{"restore_backup"}, []string{"the backup of the current site failed"}, Cause{"backup", "The safety backup failed, so nothing was changed", "Check that backups work and that there is free space. Then restore again."}},
	{[]string{"restore_backup"}, []string{"partially committed"}, Cause{"backup", "A database could not be restored", "The website files were not changed, but a database may be partly restored. Restore again, or restore the backup taken just before."}},
	{[]string{"restore_backup"}, []string{"database imports already completed"}, Cause{"backup", "The databases were restored, but the files were not", "The website still uses its old files. Restore again so files and databases match."}},
	{[]string{"restore_backup"}, []string{"checksum", "gzip", "backup archive is missing", "open backup archive", "archive is corrupt", "unexpected eof"}, Cause{"backup", "This backup file is damaged or missing", "Nothing was changed. Choose another backup."}},
	{[]string{"restore_backup"}, []string{"missing or inactive"}, Cause{"backup", "The website is no longer available", "Nothing was changed. Check that the website is active, then restore again."}},

	{[]string{"restore_backup"}, []string{"lost track", "deadline exceeded", "timed out", "context canceled", "broken pipe", "eof"}, Cause{"backup", "The restore was interrupted", "Check the website before you try again: some data may already be restored."}},

	{nil, []string{"no space left", "disk quota exceeded", "quota exceeded", "less than 64 mb"}, Cause{"storage", "There is no space left", "Free some disk space or raise the limit, then try again. Keep your backups while you clean up."}},

	{certificateKinds, []string{"ratelimited", "rate limit", "too many certificates", "too many failed"}, Cause{"dns", "The certificate authority is limiting requests for this domain", "Wait until the time shown in the technical details, then try again. Trying sooner makes the wait longer."}},
	{certificateKinds, []string{"error:caa", "prevents issuance"}, Cause{"dns", "A CAA record blocks this certificate authority", "Change the domain's CAA record in DNS to allow letsencrypt.org, then try again."}},
	{certificateKinds, []string{"nxdomain", "no valid a records", "no such host", "dns problem", "dns not ready", "has not propagated", "servfail"}, Cause{"dns", "The domain does not point to this server yet", "Check its A and AAAA records where the domain's DNS is managed. A change can take a few hours to reach everyone."}},
	{certificateKinds, []string{"not reachable on port 80", "connection refused", "timeout during connect", "timeout", "unavailable challenge address"}, Cause{"dns", "The certificate authority could not reach this website", "Check that the domain points to this server and that port 80 is open, then try again."}},
	{certificateKinds, []string{"unauthorized", "expected proof", "invalid response", "http 403", "http 404", "returned 403", "returned 404"}, Cause{"dns", "The certificate authority could not read its check file", "Make sure the domain points to this server, and that no redirect, password or firewall blocks /.well-known/acme-challenge/."}},
	{certificateKinds, []string{"pem", "private key", "does not match", "must cover every"}, Cause{"dns", "This certificate does not fit the website", "Upload a certificate and private key that match each other and cover every address of the website."}},

	{deployKinds, []string{"composer"}, Cause{"deployment", "Composer could not prepare this release", "This release did not go live. Fix the Composer problem in your code, then deploy again."}},
	{deployKinds, []string{"health"}, Cause{"deployment", "The new release did not pass its health check", "This release did not go live. Check the application error and the health path, then deploy again."}},
	{append([]string{"git"}, deployKinds...), []string{"permission denied (publickey", "authentication failed", "could not read from remote", "repository not found", "clone git repository"}, Cause{"deployment", "The Git repository could not be read", "Check the repository address and branch, and that the deploy key has access. Then try again."}},

	{nil, []string{"allowed memory size", "out of memory", "cannot allocate memory"}, Cause{"memory", "It ran out of memory", "Raise the PHP memory limit if the plan allows it, or reduce the work done at once. Then try again."}},
	{nil, []string{"connect agent", "agent connection", "agent.sock", "agent is unavailable", "connection refused", "broken pipe", "agent client is not configured"}, Cause{"hosting", "The panel lost contact with the server agent", "The work may not have started. Try again in a few minutes. If it keeps failing, the administrator of this server should check the Nakpanel agent."}},
	{nil, []string{"deadline exceeded", "timed out", "context canceled", "signal: killed"}, Cause{"task", "It took too long and was stopped", "Try again when the server is less busy. If it stops again, make the job smaller."}},
	{nil, []string{"permission denied", "access denied", "operation not permitted"}, Cause{"access", "The server refused access", "Check who owns the website files and what the database user may do. Then try again."}},
	{[]string{"dns", "configure_dns_zone"}, []string{"conflict", "cname", "invalid", "ttl"}, Cause{"dns", "A DNS record is not valid", "The zone keeps its last working version. Correct the record, then apply the changes again."}},
}

// byKind is used when the text matches no rule, or when there is no text.
var byKind = []struct {
	kinds []string
	cause Cause
}{
	{[]string{"restore_backup"}, Cause{"backup", "The restore did not finish", "Check the website before you try again: some data may already be restored."}},
	{certificateKinds, Cause{"dns", "The certificate could not be issued", "Check that the domain points to this server, then try again. The current certificate stays in use."}},
	{backupKinds, Cause{"backup", "The backup did not finish", "Earlier backups are safe. Check the free space, then back up again."}},
	{[]string{"dns", "configure_dns_zone"}, Cause{"dns", "The DNS changes were not applied", "The zone keeps its last working version. Check the records, then apply the changes again."}},
	{[]string{"mail", "configure_mail", "configure_webmail"}, Cause{"mail", "The mail settings were not applied", "Mail keeps its last working settings. Check them, then try again."}},
	{[]string{"mail_import"}, Cause{"mail", "The mail import did not finish", "Messages already copied are kept. Check the old mailbox's server and password, then start again."}},
	{[]string{"notification_delivery"}, Cause{"mail", "A notification email was not accepted", "Check the server's outgoing email settings, then send a test."}},
	{[]string{"wordpress", "wordpress_operation"}, Cause{"wordpress", "WordPress did not finish this change", "Refresh the WordPress details to see its current state, then try again."}},
	{deployKinds, Cause{"deployment", "The deployment did not finish", "This release did not go live. Fix the problem in the technical details, then deploy again."}},
	{[]string{"git"}, Cause{"deployment", "The Git operation did not finish", "Check the repository address, branch and access, then try again."}},
	{[]string{"create_site"}, Cause{"hosting", "The website was not set up", "Try again. If it keeps failing, read the technical details or ask your provider for help."}},
	{[]string{"hosting", "set_hosting_state", "reconcile_system"}, Cause{"hosting", "The hosting settings were not applied", "The website keeps its last working settings. Check them, then try again."}},
	{[]string{"delete_subscription"}, Cause{"hosting", "The subscription was not fully deleted", "Some of it may already be gone. Try again to remove the rest."}},
	{[]string{"create_database", "database"}, Cause{"hosting", "The database was not set up", "Check the database limit, then try again. If it keeps failing, the administrator of this server should check the database server."}},
	{[]string{"run_scheduled_task", "php_worker", "task"}, Cause{"task", "The command ended with an error", "Check the command and the folder it runs in. Make sure that running it twice is safe before you start it again."}},
	{[]string{"run_staging_operation"}, Cause{"hosting", "The copy did not finish", "Check the target website before you try again: some files may already be copied."}},
	{[]string{"system_apply_updates"}, Cause{"updates", "The system updates were not installed", "Refresh the list of updates, then try again."}},
	{[]string{"system_control_service"}, Cause{"hosting", "The service did not respond as expected", "Check its current state in Services before you try again."}},
	{[]string{"account"}, Cause{"hosting", "The hosting account was not updated", "It keeps its last working settings. Check them, then try again."}},
	{[]string{"redis"}, Cause{"hosting", "Valkey was not set up", "Check the memory limit of the plan, then try again."}},
}

var unknown = Cause{"unknown", "It did not finish", "Read the technical details, then try again. If it keeps failing, ask your provider for help."}

// Explain names the most likely cause of a failure of the given kind. raw may
// be empty when nothing was recorded.
func Explain(kind, raw string) Cause {
	text := strings.ToLower(raw)
	for _, r := range rules {
		if len(r.kinds) > 0 && !slices.Contains(r.kinds, kind) {
			continue
		}
		if slices.ContainsFunc(r.any, func(part string) bool { return strings.Contains(text, part) }) {
			return r.cause
		}
	}
	for _, group := range byKind {
		if slices.Contains(group.kinds, kind) {
			return group.cause
		}
	}
	return unknown
}
