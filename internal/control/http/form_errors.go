package panelhttp

import (
	"context"
	"errors"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/nakroteck/nakpanel/internal/control/display"
	"github.com/nakroteck/nakpanel/internal/control/provision"
	"github.com/nakroteck/nakpanel/internal/types"
)

// formError answers a refused form in words the person can act on, and names
// the field to correct when there is one. Internal causes are logged, never shown.
func formError(w http.ResponseWriter, r *http.Request, prefix string, err error) {
	if refusedAccess(err) {
		http.NotFound(w, r)
		return
	}
	field, message := explainFormError(prefix, err)
	fieldFailure(w, r, http.StatusBadRequest, field, message)
}

// refusedAccess separates "not yours" from a mistake the person can correct,
// such as a domain name that is already taken.
func refusedAccess(err error) bool {
	var input *types.InputError
	return errors.Is(err, provision.ErrForbidden) && !errors.As(err, &input)
}

func writeSPAFormError(w http.ResponseWriter, prefix string, err error) {
	field, message := explainFormError(prefix, err)
	writeSPAJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": message, "field": field})
}

func explainFormError(prefix string, err error) (string, string) {
	var input *types.InputError
	if errors.As(err, &input) {
		return input.Field, input.Message
	}
	raw := err.Error()
	if message := limitMessage(raw); message != "" {
		return "", message
	}
	var state interface{ SQLState() string }
	if errors.As(err, &state) || strings.Contains(raw, "SQLSTATE") {
		log.Printf("%s: %v", prefix, err)
		if strings.Contains(raw, "users_email") || strings.Contains(raw, "customers_email") || strings.Contains(raw, "accounts_email") {
			return "email", "Another account already uses this email address. Enter a different one."
		}
		return "", prefix + ". Nothing was saved. Try again, and check Activity if it keeps happening."
	}
	for _, known := range formErrorFields {
		if strings.Contains(raw, known.contains) {
			return known.field, known.message
		}
	}
	message := prefix + ": " + raw
	_, friendly := userFacingErrorCopy(http.StatusBadRequest, message)
	return userFacingErrorField(message), friendly
}

// formErrorFields gives validation shared with the agent, which must stay
// technical, its form field and plain words.
var formErrorFields = []struct{ contains, field, message string }{
	{"domain length is invalid", "domain", "Enter a domain name, such as example.com."},
	{"domain must be a fully qualified name", "domain", "Enter the full domain name, such as example.com."},
	{"domain label", "domain", "Use only letters, numbers and hyphens in each part of the domain name."},
	{"database name must start", "db_name", "Start with a letter. Use only lowercase letters, numbers and underscores."},
	{"database user must start", "db_user", "Start with a letter. Use only lowercase letters, numbers and underscores."},
	{"database name or user is reserved", "db_name", "This name is reserved by the server. Choose another."},
	{"database password must be", "password", "Use 12 to 256 characters: letters, numbers, and . _ ~ -"},
	{"invalid mailbox address", "local_part", "Use letters, numbers, dots, hyphens or underscores before the @."},
	{"mailbox password must be at least", "password", "Use at least 12 characters."},
	{"a password is required for a new mailbox", "password", "Enter a password for this mailbox."},
	{"customer email is required", "email", "Enter the customer's email address."},
	{"customer login password is required", "password", "Enter a password so this customer can sign in."},
}

var limitPattern = regexp.MustCompile(`quota exceeded: ([a-zA-Z_ ]+?) (\d+) / (\d+)( bytes)?`)

var limitNames = map[string][2]string{
	"domains": {"website", "websites"}, "subdomains": {"subdomain", "subdomains"},
	"databases": {"database", "databases"}, "backups": {"backup", "backups"},
	"domain aliases": {"domain alias", "domain aliases"}, "mailboxes": {"mailbox", "mailboxes"},
	"mail_aliases": {"email alias", "email aliases"}, "ftp_accounts": {"FTP account", "FTP accounts"},
	"scheduled_tasks": {"scheduled task", "scheduled tasks"}, "PHP worker processes": {"PHP worker", "PHP workers"},
}

// limitMessage says which limit stopped the action, what it is, and what to do.
func limitMessage(message string) string {
	if !strings.Contains(message, "quota exceeded") {
		return ""
	}
	match := limitPattern.FindStringSubmatch(message)
	if match == nil {
		if reason := strings.TrimSpace(message[strings.Index(message, "quota exceeded")+len("quota exceeded"):]); strings.HasPrefix(reason, ": ") {
			reason = strings.TrimPrefix(reason, ": ")
			return strings.ToUpper(reason[:1]) + reason[1:] + ". Change the subscription's plan or limits to continue."
		}
		return "This subscription has reached its limit for this item. Remove one you no longer need, or move to a larger plan."
	}
	limit, _ := strconv.ParseInt(match[3], 10, 64)
	if match[4] != "" {
		used, _ := strconv.ParseInt(match[2], 10, 64)
		return "Backup storage is full: " + display.Bytes(used) + " of " + display.Bytes(limit) + " is used. Delete a backup you no longer need, or move to a larger plan."
	}
	names, ok := limitNames[match[1]]
	if !ok {
		names = [2]string{match[1], match[1]}
	}
	switch limit {
	case 0:
		return "This plan does not include " + names[1] + ". Move to a plan that does to continue."
	case 1:
		return "This plan allows 1 " + names[0] + " and it is already in use. Remove it, or move to a larger plan."
	default:
		return "This plan allows " + match[3] + " " + names[1] + " and " + match[2] + " are in use. Remove one you no longer need, or move to a larger plan."
	}
}

const databaseNameTaken = "This database name is already in use. Choose another."

type domainAvailabilityChecker interface {
	DomainAvailable(context.Context, string) error
}
