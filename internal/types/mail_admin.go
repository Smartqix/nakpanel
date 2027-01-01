package types

import (
	"errors"
	"time"
)

const (
	ErrorMailQueueUnavailable = "mail_queue_unavailable"
	ErrorMailQueueOversize    = "mail_queue_oversize"
	ErrorMailQueueTimeout     = "mail_queue_timeout"
	ErrorQueuedMailMissing    = "queued_mail_missing"
)

var (
	ErrMailQueueOversize    = errors.New("mail queue metadata exceeds inspection limit")
	ErrMailQueueUnavailable = errors.New("mail queue temporarily unavailable")
	ErrQueuedMailMissing    = errors.New("queued message no longer available")
)

const (
	OpQueryMailQueue       = "query_mail_queue"
	OpInspectQueuedMail    = "inspect_queued_mail"
	MailQueueStateQueued   = "queued"
	MailQueueStateDeferred = "deferred"
)

// MailQueueQueryReq is deliberately metadata-only. Message bodies and
// arbitrary Stalwart query expressions are never accepted from the panel.
type MailQueueQueryReq struct {
	State           string `json:"state,omitempty"`
	SenderDomain    string `json:"sender_domain,omitempty"`
	RecipientDomain string `json:"recipient_domain,omitempty"`
	OlderThanMins   int    `json:"older_than_minutes,omitempty"`
	Limit           int    `json:"limit"`
}

type InspectQueuedMailReq struct {
	MessageID string `json:"message_id"`
}

type MailQueueMessage struct {
	ID         string            `json:"id"`
	ReturnPath string            `json:"return_path"`
	State      string            `json:"state"`
	Domains    []MailQueueDomain `json:"domains,omitempty"`
	CreatedAt  time.Time         `json:"created_at"`
	SizeBytes  int64             `json:"size_bytes"`
}

type MailQueueDomain struct {
	Name       string               `json:"name"`
	Status     string               `json:"status"`
	Recipients []MailQueueRecipient `json:"recipients,omitempty"`
	RetryCount int                  `json:"retry_count"`
	NextRetry  *time.Time           `json:"next_retry,omitempty"`
	ExpiresAt  *time.Time           `json:"expires_at,omitempty"`
}

type MailQueueRecipient struct {
	Address string `json:"address"`
	Status  string `json:"status"`
}

type MailQueueQueryResult struct {
	Messages  []MailQueueMessage `json:"messages"`
	Total     int                `json:"total"`
	Truncated bool               `json:"truncated"`
	CheckedAt time.Time          `json:"checked_at"`
}

// MailSendingStatus contains aggregate SMTP recipient counts only.
type MailSendingStatus struct {
	CustomerID               int64
	Customer                 string
	Paused                   bool
	Limit, Accepted, Refused int
}
