package panelhttp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/mailrules"
	"github.com/nakroteck/nakpanel/internal/control/provision"
)

type mailboxRuleManager interface {
	ReadMailboxRules(context.Context, auth.SessionUser, int64, int64, int64) (mailrules.Record, error)
	UpdateMailboxRules(context.Context, auth.SessionUser, int64, int64, int64, int64, string, mailrules.Settings) error
}

func (s *Server) handleMailboxRules(w http.ResponseWriter, r *http.Request) {
	user, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	manager, ok := s.mail.(mailboxRuleManager)
	sub, err := parsePositivePathID(r, "id")
	if !ok || err != nil || r.URL.RawQuery != "" || r.ParseForm() != nil || r.PostForm.Has("support_customer_id") {
		http.NotFound(w, r)
		return
	}
	site := parseFormInt64Default(r, "site_id", 0)
	box := parseFormInt64Default(r, "mailbox_id", 0)
	revision, err := strconv.ParseInt(r.PostForm.Get("revision"), 10, 64)
	if site <= 0 || box <= 0 || err != nil || revision < 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	target := fmt.Sprintf("/sites/%d?tab=mail&mail_view=rules&mailbox_id=%d", site, box)
	key := fmt.Sprintf("mail-rules:%d", user.ID)
	if s.reauthLimiter.allowed(key, time.Now()) > 0 {
		http.Error(w, "Too many failed attempts. Try again later.", http.StatusTooManyRequests)
		return
	}
	settings := mailrules.Settings{}
	switch r.PostForm.Get("action") {
	case "save":
		settings = mailrules.Settings{
			Reply:    strings.TrimSpace(strings.ReplaceAll(r.PostForm.Get("reply"), "\r\n", "\n")),
			Through:  r.PostForm.Get("through"),
			Forward:  strings.ToLower(strings.TrimSpace(r.PostForm.Get("forward"))),
			JunkFrom: strings.ToLower(strings.TrimSpace(r.PostForm.Get("junk_from"))),
		}
		if settings.Empty() {
			writeQuotaError(w, r, "Enter a rule or use Clear rules", mailrules.ErrInvalid)
			return
		}
		if settings.Forward != "" && r.PostForm.Get("confirm_forward") != "yes" {
			formFailure(w, r, "Confirm forwarding a copy of incoming mail to the selected address.")
			return
		}
	case "clear":
	default:
		http.Error(w, "Select a mail action.", http.StatusBadRequest)
		return
	}
	err = manager.UpdateMailboxRules(r.Context(), user, sub, site, box, revision, r.PostForm.Get("password"), settings)
	if err != nil {
		if errors.Is(err, provision.ErrForbidden) || errors.Is(err, mailrules.ErrUnavailable) {
			http.NotFound(w, r)
			return
		}
		if errors.Is(err, mailrules.ErrPassword) {
			s.reauthLimiter.failed(key, time.Now())
		}
		s.recordAudit(r.Context(), user, 0, sub, "mailbox.rules_failed", "mailbox", box, nil)
		switch err {
		case mailrules.ErrPassword, mailrules.ErrInvalid, mailrules.ErrConflict, mailrules.ErrStale:
		default:
			err = mailrules.ErrService
		}
		writeQuotaError(w, r, "Could not change mail rules", err)
		return
	}
	s.reauthLimiter.reset(key)
	s.recordAudit(r.Context(), user, 0, sub, "mailbox.rules_saved", "mailbox", box, map[string]any{"reply": settings.Reply != "", "forward": settings.Forward != "", "filter": settings.JunkFrom != ""})
	http.Redirect(w, r, target+"&notice=mail-rules-saved", http.StatusSeeOther)
}
