package sitehook

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/workspace"
)

var ErrConflict = errors.New("webhook settings changed")
var ErrInvalid = errors.New("invalid webhook preferences")

type Preferences struct {
	Enabled  bool     `json:"enabled"`
	Topics   []string `json:"topics"`
	Revision int64    `json:"revision"`
	Binding  string   `json:"binding"`
}

func (p Preferences) Includes(name string) bool { return slices.Contains(p.Topics, name) }

type Settings struct {
	Preferences
	Receiver string     `json:"receiver_host"`
	State    string     `json:"state"`
	Failures int        `json:"failures"`
	Updated  *time.Time `json:"last_attempt_at,omitempty"`
	Retry    *time.Time `json:"next_attempt_at,omitempty"`
}

func (c config) binding() [32]byte {
	return sha256.Sum256([]byte(fmt.Sprintf("%d:%d:%s:%s", c.UserID, c.SiteID, c.Domain, c.URL)))
}

func (w *Worker) preferences(ctx context.Context, c config) (Settings, error) {
	b := c.binding()
	u, _ := url.Parse(c.URL)
	s := Settings{Receiver: u.Hostname(), State: "paused"}
	s.Binding = hex.EncodeToString(b[:])
	s.Topics = []string{}
	var raw []byte
	err := w.db.QueryRowContext(ctx, `SELECT p.enabled,p.topics,p.revision,COALESCE(d.state,'pending'),COALESCE(d.failures,0),
	d.updated_at, CASE WHEN d.state='failed' THEN d.next_attempt_at END FROM site_webhook_preferences p
	LEFT JOIN site_webhook_delivery d ON d.binding=p.binding WHERE p.binding=$1`, b[:]).Scan(&s.Enabled, &raw, &s.Revision, &s.State, &s.Failures, &s.Updated, &s.Retry)
	if errors.Is(err, sql.ErrNoRows) {
		return s, nil
	}
	if err != nil {
		return Settings{}, err
	}
	if !s.Enabled {
		s.State = "paused"
	}
	return s, json.Unmarshal(raw, &s.Topics)
}

func (w *Worker) lookup(ctx context.Context, actor auth.SessionUser, id int64) (config, error) {
	if actor.Role != auth.RoleAdmin || actor.ID <= 0 || w == nil || w.path == "" {
		return config{}, workspace.ErrNotFound
	}
	configs, err := loadConfig(w.path)
	if err != nil {
		return config{}, err
	}
	for _, c := range configs {
		if c.SiteID != id {
			continue
		}
		store := workspace.NewStore(w.db)
		if _, err = store.ReadSiteStatus(ctx, actor, id); err != nil {
			return config{}, err
		}
		current, err := store.ReadSiteStatus(ctx, auth.SessionUser{ID: c.UserID, Role: auth.RoleClient}, id)
		if err != nil {
			return config{}, err
		}
		if current.Domain == c.Domain {
			return c, nil
		}
	}
	return config{}, workspace.ErrNotFound
}

func (w *Worker) Settings(ctx context.Context, actor auth.SessionUser, id int64) (Settings, error) {
	c, err := w.lookup(ctx, actor, id)
	if err != nil {
		return Settings{}, err
	}
	return w.preferences(ctx, c)
}

// Save binds the decision to the exact approved receiver and version seen by
// the administrator. An enabled save requests a new snapshot on the next tick.
func (w *Worker) Save(ctx context.Context, actor auth.SessionUser, id int64, p Preferences) error {
	c, err := w.lookup(ctx, actor, id)
	if err != nil {
		return err
	}
	b := c.binding()
	if p.Binding != hex.EncodeToString(b[:]) || p.Revision < 0 {
		return ErrConflict
	}
	if p.Topics == nil {
		return ErrInvalid
	}
	for i, name := range p.Topics {
		switch name {
		case "tls", "deployment", "mail", "backup", "scheduled_tasks":
		default:
			return ErrInvalid
		}
		if slices.Contains(p.Topics[:i], name) {
			return ErrInvalid
		}
	}
	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	topics, _ := json.Marshal(p.Topics)
	var revision int64
	err = tx.QueryRowContext(ctx, `INSERT INTO site_webhook_preferences AS p(binding,site_id,user_id,revision,enabled,topics)
	SELECT $1,$2,$3,1,$4,$5 WHERE $6::bigint=0 OR EXISTS(SELECT 1 FROM site_webhook_preferences WHERE binding=$1 AND revision=$6)
	ON CONFLICT(binding) DO UPDATE SET revision=p.revision+1,enabled=excluded.enabled,topics=excluded.topics
	WHERE p.revision=$6 RETURNING revision`, b[:], id, c.UserID, p.Enabled, topics, p.Revision).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM site_webhook_delivery WHERE binding=$1", b[:]); err != nil {
		return err
	}
	var auditID int64
	err = tx.QueryRowContext(ctx, `INSERT INTO audit_events(actor_user_id,customer_id,subscription_id,action,target_type,target_id,metadata)
	SELECT viewer.id,s.customer_id,s.subscription_id,'site.webhook_saved','site',s.id,
	jsonb_build_object('enabled',$3::boolean,'topics',$4::jsonb,'revision',$5::bigint)
	FROM sites s JOIN customers cust ON cust.id=s.customer_id AND cust.login_user_id=$6
	JOIN users viewer ON viewer.id=$1 AND viewer.role='admin' AND NOT viewer.login_disabled
	WHERE s.id=$2 AND s.domain=$7 RETURNING id`, actor.ID, id, p.Enabled, topics, revision, c.UserID, c.Domain).Scan(&auditID)
	if errors.Is(err, sql.ErrNoRows) {
		return workspace.ErrNotFound
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}
