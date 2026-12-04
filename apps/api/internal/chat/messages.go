package chat

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"bita.invalid/clinic/api/internal/identity"
	"bita.invalid/clinic/api/internal/media"
)

var ErrConversationClosed = errors.New("conversation_closed")

type MessageInput struct {
	ClientID      string   `json:"client_message_id"`
	Body          string   `json:"body,omitempty"`
	ReplyTo       string   `json:"reply_to,omitempty"`
	AttachmentIDs []string `json:"attachment_ids,omitempty"`
}

type Message struct {
	ID                string             `json:"id"`
	Seq               int64              `json:"seq"`
	SenderRealm       string             `json:"sender_realm"`
	SenderDisplayName string             `json:"sender_display_name,omitempty"`
	Body              string             `json:"body"`
	ReplyTo           string             `json:"reply_to,omitempty"`
	CreatedAt         time.Time          `json:"created_at"`
	Attachments       []media.Attachment `json:"attachments,omitempty"`
}

type MessageOutcome struct {
	Outcome        string `json:"outcome"`
	ConversationID string `json:"conversation_id"`
	MessageID      string `json:"message_id,omitempty"`
	Seq            int64  `json:"seq,omitempty"`
}

type MessagePage struct {
	Items      []Message `json:"items"`
	NextBefore int64     `json:"next_before,omitempty"`
	NextAfter  int64     `json:"next_after,omitempty"`
}

func (input *MessageInput) normalize() error {
	input.Body = strings.TrimSpace(input.Body)
	if !identity.ValidID(input.ClientID) || (input.Body == "" && len(input.AttachmentIDs) == 0) || utf8.RuneCountInString(input.Body) > 3000 ||
		(input.ReplyTo != "" && !identity.ValidID(input.ReplyTo)) ||
		strings.ContainsFunc(input.Body, func(r rune) bool {
			return unicode.IsControl(r) && r != '\r' && r != '\n' && r != '\t'
		}) {
		return identity.ErrInvalid
	}
	return media.ValidateAttachmentIDs(input.AttachmentIDs)
}

func (s *Service) ListMessages(ctx context.Context, realm, session, id string, before, after int64) (MessagePage, error) {
	if before < 0 || after < 0 || (before != 0 && after != 0) {
		return MessagePage{}, identity.ErrInvalid
	}
	actor, err := s.feedActor(ctx, realm, session, "conversation")
	if err != nil {
		return MessagePage{}, err
	}
	if err := s.authorizeConversation(ctx, id, actor.patientID); err != nil {
		return MessagePage{}, err
	}
	const pageSize = 40
	order := "DESC"
	if after != 0 {
		order = "ASC"
	}
	rows, err := s.db.QueryContext(ctx, `SELECT m.id,m.seq,m.sender_realm,COALESCE(a.display_name,''),m.body,COALESCE(m.reply_to::text,''),m.created_at
		FROM chat_messages m LEFT JOIN staff_accounts a ON m.sender_realm='staff' AND a.id=m.sender_id
		WHERE m.conversation_id=$1 AND ($2=0 OR m.seq<$2) AND m.seq>$3
		ORDER BY m.seq `+order+` LIMIT $4`, id, before, after, pageSize+1)
	if err != nil {
		return MessagePage{}, err
	}
	defer rows.Close()
	result := MessagePage{Items: []Message{}}
	var messageIDs []string
	for rows.Next() {
		var item Message
		if err := rows.Scan(&item.ID, &item.Seq, &item.SenderRealm, &item.SenderDisplayName, &item.Body, &item.ReplyTo, &item.CreatedAt); err != nil {
			return MessagePage{}, err
		}
		if len(result.Items) == pageSize {
			last := result.Items[len(result.Items)-1].Seq
			if after > 0 {
				result.NextAfter = last
			} else {
				result.NextBefore = last
			}
			break
		}
		result.Items = append(result.Items, item)
		messageIDs = append(messageIDs, item.ID)
	}
	if err := rows.Close(); err != nil {
		return MessagePage{}, err
	}
	if err := rows.Err(); err != nil {
		return MessagePage{}, err
	}
	files, err := media.MessageAttachments(ctx, s.db, id, messageIDs)
	if err != nil {
		return MessagePage{}, err
	}
	for i := range result.Items {
		result.Items[i].Attachments = files[result.Items[i].ID]
	}
	return result, nil
}

func (s *Service) Send(ctx context.Context, realm, session, id string, input MessageInput) (MessageOutcome, error) {
	if !identity.ValidID(id) {
		return MessageOutcome{}, identity.ErrNotFound
	}
	if err := input.normalize(); err != nil {
		return MessageOutcome{}, err
	}
	encoded, err := json.Marshal(input)
	if err != nil {
		return MessageOutcome{}, err
	}
	digest := sha256.Sum256(encoded)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return MessageOutcome{}, err
	}
	defer tx.Rollback()

	actorID, patientID, err := s.lockSender(ctx, tx, realm, session, id, len(input.AttachmentIDs) > 0)
	if err != nil {
		return MessageOutcome{}, err
	}
	var status string
	var reopen bool
	err = tx.QueryRowContext(ctx, `SELECT status,reopen_on_patient_message FROM conversations
		WHERE id=$1 AND patient_id=$2 FOR UPDATE`, id, patientID).Scan(&status, &reopen)
	if errors.Is(err, sql.ErrNoRows) {
		return MessageOutcome{}, identity.ErrNotFound
	}
	if err != nil {
		return MessageOutcome{}, err
	}

	var result MessageOutcome
	var storedDigest []byte
	var original string
	err = tx.QueryRowContext(ctx, `SELECT source_conversation_id,conversation_id,payload_digest,outcome,
		COALESCE(message_id::text,''),COALESCE(seq,0) FROM chat_message_commands
		WHERE sender_realm=$1 AND sender_id=$2 AND client_message_id=$3`, realm, actorID, input.ClientID).
		Scan(&original, &result.ConversationID, &storedDigest, &result.Outcome, &result.MessageID, &result.Seq)
	if err == nil {
		if original != id || !bytes.Equal(storedDigest, digest[:]) {
			return MessageOutcome{}, identity.ErrConflict
		}
		return result, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return MessageOutcome{}, err
	}
	result = MessageOutcome{Outcome: "created", ConversationID: id}
	if status == "closed" {
		if realm != "patient" || !reopen {
			return MessageOutcome{}, ErrConversationClosed
		}
		var winner string
		err := tx.QueryRowContext(ctx, `SELECT active.id FROM conversations old JOIN conversations active
			ON active.patient_id=old.patient_id AND active.tooth_selection=old.tooth_selection
			AND active.tooth_ids=old.tooth_ids AND active.issue_type=old.issue_type AND active.status='active'
			WHERE old.id=$1`, id).Scan(&winner)
		if err == nil {
			result = MessageOutcome{Outcome: "redirected", ConversationID: winner}
		} else if errors.Is(err, sql.ErrNoRows) {
			result.Outcome = "reopened"
		} else {
			return MessageOutcome{}, err
		}
	}
	var version int64
	if result.Outcome != "redirected" {
		version, err = persistMessage(ctx, tx, realm, actorID, id, input, &result)
		if err != nil {
			return MessageOutcome{}, err
		}
		if err := media.LinkMessage(ctx, tx, patientID, id, result.MessageID, realm, actorID, input.AttachmentIDs); err != nil {
			return MessageOutcome{}, err
		}
	}
	recorded, err := tx.ExecContext(ctx, `INSERT INTO chat_message_commands (sender_realm,sender_id,client_message_id,
		source_conversation_id,conversation_id,payload_digest,outcome,message_id,seq)
		VALUES ($1,$2,$3,$4,$5,$6,$7,NULLIF($8,'')::uuid,NULLIF($9::bigint,0)) ON CONFLICT DO NOTHING`,
		realm, actorID, input.ClientID, id, result.ConversationID, digest[:], result.Outcome, result.MessageID, result.Seq)
	if err != nil {
		return MessageOutcome{}, err
	}
	if count, err := recorded.RowsAffected(); err != nil {
		return MessageOutcome{}, err
	} else if count != 1 {
		return MessageOutcome{}, identity.ErrConflict
	}
	if result.Outcome != "redirected" {
		if err := publishMessage(ctx, tx, result, version); err != nil {
			return MessageOutcome{}, err
		}
	}
	return result, tx.Commit()
}

func (s *Service) lockSender(ctx context.Context, tx *sql.Tx, realm, session, id string, attaching bool) (string, string, error) {
	if realm == "patient" {
		patient, err := s.identity.LockPatientSession(ctx, tx, session, identity.MessageSend)
		return patient.ID, patient.ID, err
	}
	if realm != "staff" {
		return "", "", identity.ErrForbidden
	}
	staff, err := s.identity.LockStaffSession(ctx, tx, session, identity.MessageSend)
	if err != nil {
		return "", "", err
	}
	if !staff.Allows(identity.ConversationRead) || (attaching && !staff.Allows(identity.AttachmentUpload)) {
		return "", "", identity.ErrForbidden
	}
	var patientID string
	var blocked bool
	err = tx.QueryRowContext(ctx, `SELECT p.id,p.blocked FROM patients p JOIN conversations c ON c.patient_id=p.id
		WHERE c.id=$1 FOR UPDATE OF p`, id).Scan(&patientID, &blocked)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", identity.ErrNotFound
	}
	if err != nil {
		return "", "", err
	}
	if blocked {
		return "", "", identity.ErrAccountBlocked
	}
	return staff.ID, patientID, nil
}

func persistMessage(ctx context.Context, tx *sql.Tx, realm, actorID, id string, input MessageInput, result *MessageOutcome) (int64, error) {
	if input.ReplyTo != "" {
		var valid bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM chat_messages WHERE conversation_id=$1 AND id=$2)`,
			id, input.ReplyTo).Scan(&valid)
		if err != nil {
			return 0, err
		}
		if !valid {
			return 0, identity.ErrInvalid
		}
	}
	var version int64
	err := tx.QueryRowContext(ctx, `UPDATE conversations SET last_message_seq=last_message_seq+1,
		last_patient_seq=CASE WHEN $2='patient' THEN last_message_seq+1 ELSE last_patient_seq END,
		last_staff_seq=CASE WHEN $2='staff' THEN last_message_seq+1 ELSE last_staff_seq END,
		status='active', closed_reason=NULL, reopen_on_patient_message=false,
		version=version+CASE WHEN $3::boolean THEN 1 ELSE 0 END, updated_at=clock_timestamp()
		WHERE id=$1 RETURNING version,last_message_seq`, id, realm, result.Outcome == "reopened").Scan(&version, &result.Seq)
	if err != nil {
		return 0, err
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO chat_messages (conversation_id,seq,sender_realm,sender_id,body,reply_to)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')::uuid) RETURNING id`, id, result.Seq, realm, actorID,
		input.Body, input.ReplyTo).Scan(&result.MessageID)
	return version, err
}

func publishMessage(ctx context.Context, tx *sql.Tx, result MessageOutcome, version int64) error {
	if result.Outcome == "reopened" {
		_, err := tx.ExecContext(ctx, `INSERT INTO outbox_events (dedupe_key,kind,payload)
			VALUES ('conversation.reopened:'||$1::text||':'||$2::bigint,'conversation.reopened',
			jsonb_build_object('conversation_id',$1::uuid,'version',$2::bigint))`, result.ConversationID, version)
		if err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO outbox_events (dedupe_key,kind,payload)
		VALUES ('message.created:'||$2::text,'message.created',
		jsonb_build_object('conversation_id',$1::uuid,'message_id',$2::uuid,'seq',$3::bigint))`,
		result.ConversationID, result.MessageID, result.Seq)
	return err
}
