package chat

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"bita.invalid/clinic/api/internal/identity"
)

var ErrCursorExpired = errors.New("cursor_expired")

type FeedScope struct {
	Topic      string
	ResourceID string
}

type feedActor struct {
	id        string
	patientID string
}

type Event struct {
	ID         string          `json:"event_id"`
	Type       string          `json:"type"`
	OccurredAt time.Time       `json:"occurred_at"`
	Cursor     string          `json:"cursor"`
	Data       json.RawMessage `json:"data"`
}

type EventPage struct {
	Items     []Event `json:"items"`
	Cursor    string  `json:"cursor"`
	Watermark string  `json:"watermark"`
	More      bool    `json:"more"`
}

func (s *Service) feedActor(ctx context.Context, realm, session, topic string) (feedActor, error) {
	switch realm {
	case "patient":
		patient, err := s.identity.PatientSession(ctx, session)
		return feedActor{id: patient.ID, patientID: patient.ID}, err
	case "staff":
		staff, err := s.identity.StaffSession(ctx, session)
		if err != nil {
			return feedActor{}, err
		}
		allowed := staff.Allows(identity.ConversationRead)
		if topic == "requests" {
			allowed = staff.Allows(identity.AppointmentManage)
		} else if topic == "" {
			allowed = allowed || staff.Allows(identity.AppointmentManage)
		}
		if allowed {
			return feedActor{id: staff.ID}, nil
		}
	}
	return feedActor{}, identity.ErrForbidden
}

func (s *Service) OpenFeed(ctx context.Context, realm, session string) error {
	actor, err := s.feedActor(ctx, realm, session, "")
	if err != nil {
		return err
	}
	return s.identity.LimitChatConnections(ctx, realm, actor.id)
}

func (s *Service) authorizeConversation(ctx context.Context, id, patientID string) error {
	if !identity.ValidID(id) {
		return identity.ErrNotFound
	}
	var exists bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM conversations
		WHERE id=$1 AND ($2='' OR patient_id=NULLIF($2,'')::uuid))`, id, patientID).Scan(&exists)
	if err != nil {
		return err
	}
	if !exists {
		return identity.ErrNotFound
	}
	return nil
}

func (s *Service) Sync(ctx context.Context, realm, session string, scope FeedScope, cursor string) (EventPage, error) {
	switch scope.Topic {
	case "conversation":
		if !identity.ValidID(scope.ResourceID) {
			return EventPage{}, identity.ErrInvalid
		}
	case "inbox", "requests":
		if scope.ResourceID != "" {
			return EventPage{}, identity.ErrInvalid
		}
	default:
		return EventPage{}, identity.ErrInvalid
	}
	actor, err := s.feedActor(ctx, realm, session, scope.Topic)
	if err != nil {
		return EventPage{}, err
	}
	if scope.Topic == "conversation" {
		if err := s.authorizeConversation(ctx, scope.ResourceID, actor.patientID); err != nil {
			return EventPage{}, err
		}
	}

	key := realm + "/" + actor.id + "/" + scope.Topic + "/" + scope.ResourceID
	var watermark int64
	if err := s.db.QueryRowContext(ctx, `SELECT last_seq FROM chat_stream_clock WHERE single`).Scan(&watermark); err != nil {
		return EventPage{}, err
	}
	latest := s.identity.ChatCursor(key, watermark)
	result := EventPage{Items: []Event{}, Cursor: latest, Watermark: latest}
	if cursor == "" {
		return result, nil
	}
	after, err := s.identity.ParseChatCursor(key, cursor)
	if err != nil {
		return EventPage{}, err
	}
	if after > watermark {
		return EventPage{}, ErrCursorExpired
	}
	if after == watermark {
		return result, nil
	}

	const size = 50
	rows, err := s.db.QueryContext(ctx, `SELECT o.stream_event_id, o.kind, o.occurred_at, o.stream_seq,
		CASE o.kind
			WHEN 'message.created' THEN jsonb_build_object('conversation_id',o.payload->'conversation_id','message_id',o.payload->'message_id','seq',o.payload->'seq')
			WHEN 'conversation.read.changed' THEN jsonb_strip_nulls(jsonb_build_object('conversation_id',o.payload->'conversation_id','through_seq',o.payload->'through_seq','unread_conversations',o.payload->'unread_conversations'))
			WHEN 'appointment_request.changed' THEN jsonb_strip_nulls(jsonb_build_object('request_id',o.payload->'request_id','version',o.payload->'version',
				'status',o.payload->'status','request_type',o.payload->'request_type'))
			ELSE jsonb_strip_nulls(jsonb_build_object('conversation_id',o.payload->'conversation_id','version',o.payload->'version'))
		END
		FROM outbox_events o LEFT JOIN conversations c
			ON c.id=(CASE WHEN o.kind<>'appointment_request.changed' AND o.stream_seq IS NOT NULL
				THEN o.payload->>'conversation_id' END)::uuid
		WHERE o.stream_seq>$1 AND o.stream_seq<=$2 AND (
			($3='requests' AND o.kind='appointment_request.changed'
				AND ($4='' OR o.payload->>'patient_id'=$4))
			OR ($3<>'requests' AND c.id IS NOT NULL AND ($5='' OR c.id=NULLIF($5,'')::uuid)
				AND ($4='' OR c.patient_id=NULLIF($4,'')::uuid)
				AND (o.kind<>'conversation.assignment.changed' OR $6='staff')
				AND (o.kind<>'conversation.read.changed' OR
					($6='staff' AND o.payload->>'staff_id'=$7) OR
					($6='patient' AND o.payload->>'actor_realm'='patient' AND o.payload->>'patient_id'=$7)))
		)
		ORDER BY o.stream_seq LIMIT $8`, after, watermark, scope.Topic, actor.patientID, scope.ResourceID, realm, actor.id, size+1)
	if err != nil {
		return EventPage{}, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(result.Items) == size {
			result.More = true
			result.Cursor = result.Items[size-1].Cursor
			break
		}
		var event Event
		var seq int64
		if err := rows.Scan(&event.ID, &event.Type, &event.OccurredAt, &seq, &event.Data); err != nil {
			return EventPage{}, err
		}
		event.Cursor = s.identity.ChatCursor(key, seq)
		result.Items = append(result.Items, event)
	}
	return result, rows.Err()
}
