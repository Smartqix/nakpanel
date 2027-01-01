package types

import "time"

// ServiceTLSStatus contains public endpoint observations only.
type ServiceTLSStatus struct {
	Mail, Webmail                        string
	Automatic                            bool
	CheckedAt, MailExpiry, WebmailExpiry time.Time
	IMAP, Submission, SMTPS, Login       bool
}

func (s ServiceTLSStatus) VerifiedLogin() string {
	if s.IMAP && s.Submission && s.Login {
		return s.Webmail
	}
	return ""
}
