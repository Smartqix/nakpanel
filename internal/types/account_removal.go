package types

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

type UpdateCustomerReq struct {
	CustomerID  int64  `json:"customer_id"`
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
	Company     string `json:"company"`
	Notes       string `json:"notes"`
}

// SubscriptionContents is everything that goes when a subscription is deleted.
type SubscriptionContents struct {
	SubscriptionID int64    `json:"subscription_id"`
	Websites       []string `json:"websites"`
	Databases      []string `json:"databases"`
	Mailboxes      []string `json:"mailboxes"`
	Backups        int      `json:"backups"`
	BackupBytes    int64    `json:"backup_bytes"`
	Logins         int      `json:"logins"`
	Tasks          int      `json:"tasks"`
	// Managed is true when a billing system owns this subscription.
	Managed bool `json:"managed"`
	// Ended is true when the billing system already removed the contents. The
	// record stays for its reports.
	Ended bool `json:"-"`
	// Blocked lists what has to be done before this can be deleted.
	Blocked []string `json:"-"`
	// Deleting is true once a deletion was confirmed, and Stopped when it ran out
	// of attempts and waits for someone to continue it.
	Deleting bool `json:"-"`
	Stopped  bool `json:"-"`
}

// Fingerprint proves that the person confirmed the list they were shown.
func (c SubscriptionContents) Fingerprint() string {
	raw, _ := json.Marshal(c)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

type DeleteSubscriptionReq struct {
	SubscriptionID int64
	Fingerprint    string
	Confirmation   string
}
