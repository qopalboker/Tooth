package chat

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"bita.invalid/clinic/api/internal/identity"
)

type StaffInboxFilter struct {
	Status    string
	Cursor    string
	PatientID string
	Query     string
	Unread    bool
	Recent    bool
}

type ReadOutcome struct {
	ThroughSeq          int64 `json:"through_seq"`
	UnreadConversations int   `json:"unread_conversations"`
}

type queryRower interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s *Service) StaffConversations(ctx context.Context, session string, filter StaffInboxFilter) (Conversations, error) {
	actor, err := s.identity.AuthorizeStaff(ctx, session, identity.ConversationRead)
	if err != nil {
		return Conversations{}, err
	}
	query := strings.TrimSpace(filter.Query)
	if (filter.Status != "" && filter.Status != "active" && filter.Status != "closed") ||
		(filter.Cursor != "" && (filter.Recent || !identity.ValidID(filter.Cursor))) ||
		(filter.PatientID != "" && !identity.ValidID(filter.PatientID)) || utf8.RuneCountInString(query) > 80 ||
		strings.ContainsRune(query, 0) {
		return Conversations{}, identity.ErrInvalid
	}
	limit := conversationPageSize + 1
	if filter.Recent {
		limit = 5
	}
	rows, err := s.db.QueryContext(ctx, `SELECT c.id,c.issue_type,c.title,c.status,c.version,c.updated_at,c.patient_id,
			c.last_patient_seq > COALESCE(r.through_seq,0) AS unread, COALESCE(a.id::text,''), COALESCE(a.username,'')
		FROM conversations c LEFT JOIN staff_conversation_reads r ON r.conversation_id=c.id AND r.staff_id=$1
		LEFT JOIN staff_accounts a ON a.id=c.assignee_id
		WHERE ($2='' OR c.status=$2) AND ($3='' OR c.patient_id=NULLIF($3,'')::uuid)
		AND ($4='' OR position(lower($4) in lower(c.title)) > 0 OR c.issue_type=$4)
		AND (NOT $5::boolean OR c.last_patient_seq > COALESCE(r.through_seq,0))
		AND ($6='' OR (c.created_at,c.id)<(SELECT created_at,id FROM conversations
			WHERE id=NULLIF($6,'')::uuid AND ($3='' OR patient_id=NULLIF($3,'')::uuid)))
		ORDER BY CASE WHEN $8 THEN c.updated_at ELSE c.created_at END DESC,c.id DESC LIMIT $7`,
		actor.ID, filter.Status, filter.PatientID, query, filter.Unread, filter.Cursor, limit, filter.Recent)
	if err != nil {
		return Conversations{}, err
	}
	defer rows.Close()
	result := Conversations{Items: []Conversation{}}
	for rows.Next() {
		var item Conversation
		if err := rows.Scan(&item.ID, &item.IssueType, &item.Title, &item.Status, &item.Version, &item.UpdatedAt,
			&item.PatientID, &item.Unread, &item.AssigneeID, &item.AssigneeName); err != nil {
			return Conversations{}, err
		}
		if len(result.Items) == conversationPageSize {
			result.NextCursor = result.Items[len(result.Items)-1].ID
			break
		}
		result.Items = append(result.Items, item)
	}
	return result, rows.Err()
}

func (s *Service) StaffConversation(ctx context.Context, session, id string) (Conversation, error) {
	actor, err := s.identity.AuthorizeStaff(ctx, session, identity.ConversationRead)
	if err != nil {
		return Conversation{}, err
	}
	if !identity.ValidID(id) {
		return Conversation{}, identity.ErrNotFound
	}
	var result Conversation
	var teeth []byte
	err = s.db.QueryRowContext(ctx, `SELECT c.id,c.issue_type,c.title,c.status,c.version,c.updated_at,c.tooth_selection,
			array_to_json(c.tooth_ids),c.description,c.patient_id,c.last_patient_seq,c.last_patient_seq > COALESCE(r.through_seq,0),
			COALESCE(a.id::text,''), COALESCE(a.username,''), c.status='active' AND NOT p.blocked
		FROM conversations c LEFT JOIN staff_conversation_reads r ON r.conversation_id=c.id AND r.staff_id=$2
		LEFT JOIN staff_accounts a ON a.id=c.assignee_id
		JOIN patients p ON p.id=c.patient_id
		WHERE c.id=$1`, id, actor.ID).
		Scan(&result.ID, &result.IssueType, &result.Title, &result.Status, &result.Version,
			&result.UpdatedAt, &result.ToothSelection, &teeth, &result.Description, &result.PatientID,
			&result.LastPatientSeq, &result.Unread, &result.AssigneeID, &result.AssigneeName, &result.CanSend)
	if errors.Is(err, sql.ErrNoRows) {
		return Conversation{}, identity.ErrNotFound
	}
	if err != nil {
		return Conversation{}, err
	}
	err = json.Unmarshal(teeth, &result.ToothIDs)
	return result, err
}

func (s *Service) StaffUnread(ctx context.Context, session string) (int, error) {
	actor, err := s.identity.AuthorizeStaff(ctx, session, identity.ConversationRead)
	if err != nil {
		return 0, err
	}
	return countUnread(ctx, s.db, actor.ID)
}

func countUnread(ctx context.Context, db queryRower, staffID string) (int, error) {
	var count int
	err := db.QueryRowContext(ctx, `SELECT count(*) FROM conversations c
		LEFT JOIN staff_conversation_reads r ON r.conversation_id=c.id AND r.staff_id=$1
		WHERE c.last_patient_seq > COALESCE(r.through_seq,0)`, staffID).Scan(&count)
	return count, err
}

func (s *Service) ReadForStaff(ctx context.Context, session, id string, throughSeq int64) (ReadOutcome, error) {
	if !identity.ValidID(id) {
		return ReadOutcome{}, identity.ErrNotFound
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ReadOutcome{}, err
	}
	defer tx.Rollback()
	actor, err := s.identity.LockStaffSession(ctx, tx, session, identity.ConversationRead)
	if err != nil {
		return ReadOutcome{}, err
	}
	var last int64
	err = tx.QueryRowContext(ctx, `SELECT last_patient_seq FROM conversations WHERE id=$1`, id).Scan(&last)
	if errors.Is(err, sql.ErrNoRows) {
		return ReadOutcome{}, identity.ErrNotFound
	}
	if err != nil {
		return ReadOutcome{}, err
	}
	if throughSeq < 1 || throughSeq > last {
		return ReadOutcome{}, identity.ErrInvalid
	}
	update, err := tx.ExecContext(ctx, `INSERT INTO staff_conversation_reads (staff_id,conversation_id,through_seq)
		VALUES ($1,$2,$3) ON CONFLICT (staff_id,conversation_id) DO UPDATE SET through_seq=EXCLUDED.through_seq
		WHERE staff_conversation_reads.through_seq < EXCLUDED.through_seq`, actor.ID, id, throughSeq)
	if err != nil {
		return ReadOutcome{}, err
	}
	var result ReadOutcome
	if err := tx.QueryRowContext(ctx, `SELECT through_seq FROM staff_conversation_reads WHERE staff_id=$1 AND conversation_id=$2`,
		actor.ID, id).Scan(&result.ThroughSeq); err != nil {
		return ReadOutcome{}, err
	}
	result.UnreadConversations, err = countUnread(ctx, tx, actor.ID)
	if err != nil {
		return ReadOutcome{}, err
	}
	advanced, err := update.RowsAffected()
	if err != nil {
		return ReadOutcome{}, err
	}
	if advanced > 0 {
		_, err = tx.ExecContext(ctx, `INSERT INTO outbox_events (dedupe_key,kind,payload)
			VALUES ('conversation.read.changed:'||$1::text||':'||$2::text||':'||$3::bigint,
			'conversation.read.changed',jsonb_build_object('staff_id',$1::uuid,'conversation_id',$2::uuid,
			'through_seq',$3::bigint,'unread_conversations',$4::integer))`, actor.ID, id, result.ThroughSeq, result.UnreadConversations)
		if err != nil {
			return ReadOutcome{}, err
		}
	}
	return result, tx.Commit()
}
