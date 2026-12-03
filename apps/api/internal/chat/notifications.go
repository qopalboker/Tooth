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
	ConversationID string     `json:"conversation_id,omitempty"`
	RequestID      string     `json:"request_id,omitempty"`
	RequestType    string     `json:"request_type,omitempty"`
	ReadAt         *time.Time `json:"read_at,omitempty"`
}

func (s *Service) notificationActor(ctx context.Context, session string) (identity.Staff, error) {
	actor, err := s.identity.StaffSession(ctx, session)
	if err != nil {
		return identity.Staff{}, err
	}
	if !actor.Allows(identity.ConversationRead) && !actor.Allows(identity.AppointmentManage) {
		return identity.Staff{}, identity.ErrForbidden
	}
	return actor, nil
}

const noticePermission = `(($2 AND o.kind IN ('conversation.created','conversation.reopened'))
	OR ($3 AND o.kind='appointment_request.changed'))`

func (s *Service) StaffNotifications(ctx context.Context, session string) ([]StaffNotification, error) {
	actor, err := s.notificationActor(ctx, session)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT o.stream_event_id,o.kind,
		COALESCE(o.payload->>'conversation_id',''),COALESCE(o.payload->>'request_id',''),
		COALESCE(o.payload->>'request_type',''),n.read_at
		FROM staff_conversation_notifications n JOIN outbox_events o ON o.id=n.outbox_id
		WHERE n.recipient_id=$1 AND `+noticePermission+` ORDER BY o.stream_seq DESC LIMIT 50`,
		actor.ID, actor.Allows(identity.ConversationRead), actor.Allows(identity.AppointmentManage))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []StaffNotification{}
	for rows.Next() {
		var item StaffNotification
		if err := rows.Scan(&item.ID, &item.Type, &item.ConversationID, &item.RequestID, &item.RequestType, &item.ReadAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Service) ReadStaffNotification(ctx context.Context, session, id string) (time.Time, error) {
	actor, err := s.notificationActor(ctx, session)
	if err != nil {
		return time.Time{}, err
	}
	if !identity.ValidID(id) {
		return time.Time{}, identity.ErrNotFound
	}
	var readAt time.Time
	err = s.db.QueryRowContext(ctx, `UPDATE staff_conversation_notifications n
		SET read_at=COALESCE(n.read_at,clock_timestamp()) FROM outbox_events o
		WHERE n.outbox_id=o.id AND n.recipient_id=$1 AND o.stream_event_id=$4 AND `+noticePermission+`
		RETURNING n.read_at`, actor.ID, actor.Allows(identity.ConversationRead), actor.Allows(identity.AppointmentManage), id).Scan(&readAt)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, identity.ErrNotFound
	}
	return readAt, err
}
