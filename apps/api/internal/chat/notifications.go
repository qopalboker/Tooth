package chat

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"bita.invalid/clinic/api/internal/identity"
)

type StaffNotification struct {
	ID             string     `json:"id"`
	Type           string     `json:"type"`
	ConversationID string     `json:"conversation_id"`
	ReadAt         *time.Time `json:"read_at,omitempty"`
}

func (s *Service) StaffNotifications(ctx context.Context, session string) ([]StaffNotification, error) {
	actor, err := s.identity.AuthorizeStaff(ctx, session, identity.ConversationRead)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT o.stream_event_id,o.kind,c.id,n.read_at
		FROM staff_conversation_notifications n JOIN outbox_events o ON o.id=n.outbox_id
		JOIN conversations c ON c.id=(o.payload->>'conversation_id')::uuid
		WHERE n.recipient_id=$1 ORDER BY o.stream_seq DESC LIMIT 50`, actor.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []StaffNotification{}
	for rows.Next() {
		var item StaffNotification
		if err := rows.Scan(&item.ID, &item.Type, &item.ConversationID, &item.ReadAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Service) ReadStaffNotification(ctx context.Context, session, id string) (time.Time, error) {
	actor, err := s.identity.AuthorizeStaff(ctx, session, identity.ConversationRead)
	if err != nil {
		return time.Time{}, err
	}
	if !identity.ValidID(id) {
		return time.Time{}, identity.ErrNotFound
	}
	var readAt time.Time
	err = s.db.QueryRowContext(ctx, `UPDATE staff_conversation_notifications n
		SET read_at=COALESCE(n.read_at,clock_timestamp()) FROM outbox_events o
		WHERE n.outbox_id=o.id AND n.recipient_id=$1 AND o.stream_event_id=$2
		RETURNING n.read_at`, actor.ID, id).Scan(&readAt)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, identity.ErrNotFound
	}
	return readAt, err
}
