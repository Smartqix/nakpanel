package quota

import (
	"context"

	"github.com/nakroteck/nakpanel/internal/types"
)

func (s *SQLStore) MailSending(ctx context.Context) ([]types.MailSendingStatus, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT c.id,c.email,m.paused,m.hourly_limit,m.accepted,m.refused
FROM mail_sending_status m JOIN customers c ON c.id=m.customer_id
ORDER BY m.paused DESC,m.refused DESC,m.accepted DESC,c.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []types.MailSendingStatus
	for rows.Next() {
		var item types.MailSendingStatus
		if err := rows.Scan(&item.CustomerID, &item.Customer, &item.Paused, &item.Limit, &item.Accepted, &item.Refused); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

// Commit the hold and its audit record together. Resuming does not reset usage.
func (s *SQLStore) SetMailSendingPaused(ctx context.Context, actorID, customerID int64, pause bool) error {
	var updated int64
	return s.db.QueryRowContext(ctx, `WITH changed AS (
INSERT INTO mail_sending(customer_id,paused)
SELECT customer_id,$3 FROM mail_sending_limits WHERE customer_id=$2
ON CONFLICT(customer_id) DO UPDATE SET paused=excluded.paused
RETURNING customer_id)
INSERT INTO audit_events(actor_user_id,customer_id,action,target_type,target_id,metadata)
SELECT $1,customer_id,'mail.sending_changed','customer',customer_id,jsonb_build_object('paused',$3::boolean)
FROM changed RETURNING customer_id`, actorID, customerID, pause).Scan(&updated)
}
