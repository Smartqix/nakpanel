// Package mailrules owns one bounded, generated Sieve script per mailbox.
// It never accepts Sieve source, shell commands, or a caller-supplied endpoint.
package mailrules

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/nakroteck/nakpanel/internal/site"
)

var (
	ErrPassword    = errors.New("check the current mailbox password")
	ErrService     = errors.New("mail rules could not be verified in Stalwart. Reopen rules and retry")
	ErrConflict    = errors.New("another mail filter is active or these rules changed. Review existing filters before continuing")
	ErrUnavailable = errors.New("this mailbox is unavailable or the subscription does not permit this change")
	ErrStale       = errors.New("mail rules changed. Reopen the mailbox to see the latest settings")
	ErrInvalid     = errors.New("check the reply, date, filter and forwarding address")
)

// Settings never contains credentials. The editor stores the intent before
// calling Stalwart, so a lost response cannot silently orphan a forwarder.
type Settings struct {
	Reply    string `json:"reply,omitempty"`
	Through  string `json:"through,omitempty"`
	Forward  string `json:"forward,omitempty"`
	JunkFrom string `json:"junk_from,omitempty"`
}

type Record struct {
	Settings
	Revision   int64 `json:"revision,omitempty"`
	Pending    bool  `json:"pending,omitempty"`
	AllowReply bool  `json:"-"`
}

func (s Settings) Empty() bool { return s == Settings{} }

var localPart = regexp.MustCompile("^[a-z0-9_+.-]{1,64}$")

func validAddress(value string) bool {
	l, d, ok := strings.Cut(value, "@")
	return ok && len(value) <= 254 && localPart.MatchString(l) && !strings.HasPrefix(l, ".") && !strings.HasSuffix(l, ".") && !strings.Contains(l, "..") && site.ValidateDomain(d) == nil
}
func (s Settings) Validate(address string, now time.Time) error {
	if s.Reply != "" {
		if len(s.Reply) > 2000 || !utf8.ValidString(s.Reply) || strings.TrimSpace(s.Reply) == "" || strings.Contains(s.Reply, "${") || strings.IndexFunc(s.Reply, func(r rune) bool { return unicode.IsControl(r) && r != '\n' }) >= 0 {
			return ErrInvalid
		}
		if s.Through != "" {
			end, e := time.Parse("2006-01-02", s.Through)
			if e != nil || !end.Add(24*time.Hour).After(now) || end.Year() > 9998 {
				return ErrInvalid
			}
		}
	} else if s.Through != "" {
		return ErrInvalid
	}
	if s.Forward != "" && (!validAddress(s.Forward) || strings.EqualFold(address, s.Forward)) {
		return ErrInvalid
	}
	if s.JunkFrom != "" && !validAddress(s.JunkFrom) {
		return ErrInvalid
	}
	return nil
}

func quoted(v string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", "\r\n").Replace(v) + `"`
}

// Preserve a local copy of every forwarded message. Never redirect automatic,
// bulk or list mail. A junk match files the message without forwarding or replying.
func (s Settings) script() string {
	var b strings.Builder
	b.WriteString("require [\"vacation\",\"date\",\"relational\",\"fileinto\",\"copy\",\"mailbox\",\"duplicate\",\"envelope\"];\r\n")
	if s.JunkFrom != "" {
		fmt.Fprintf(&b, "if address :is \"from\" %s { fileinto :create \"Junk\"; stop; }\r\n", quoted(s.JunkFrom))
	}
	if s.Reply != "" || s.Forward != "" {
		b.WriteString("if anyof(envelope :is \"from\" \"\", exists \"List-Id\", exists \"Auto-Submitted\", header :is \"Precedence\" [\"bulk\",\"list\",\"junk\"], header :is \"X-Spam-Flag\" \"YES\") { stop; }\r\n")
	}
	if s.Forward != "" {
		// Suppress bounces, a copy that returns through a loop, or a
		// message already from the forwarding destination. Keep delivery local
		// when the message lacks a stable identity.
		fmt.Fprintf(&b, "if allof(exists \"Message-ID\", not envelope :is \"from\" %s, not duplicate :seconds 86400) { redirect :copy %s; }\r\n", quoted(s.Forward), quoted(s.Forward))
	}
	if s.Reply != "" {
		if s.Through != "" {
			fmt.Fprintf(&b, "if currentdate :zone \"+0000\" :value \"le\" \"date\" %s {\r\n", quoted(s.Through))
		}
		fmt.Fprintf(&b, "vacation :days 1 %s;\r\n", quoted(s.Reply))
		if s.Through != "" {
			b.WriteString("}\r\n")
		}
	}
	return b.String()
}
