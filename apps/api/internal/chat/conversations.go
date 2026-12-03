package chat

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"bita.invalid/clinic/api/internal/identity"
)

type Conversation struct {
	PatientID      string    `json:"patient_id,omitempty"`
	LastPatientSeq int64     `json:"last_patient_seq,omitempty"`
	Unread         bool      `json:"unread,omitempty"`
	ID             string    `json:"id"`
	IssueType      string    `json:"issue_type"`
	Title          string    `json:"title"`
	Status         string    `json:"status"`
	Version        int64     `json:"version"`
	UpdatedAt      time.Time `json:"updated_at"`
	ToothSelection string    `json:"tooth_selection,omitempty"`
	ToothIDs       *[]int    `json:"tooth_ids,omitempty"`
	Description    string    `json:"description,omitempty"`
	AssigneeID     string    `json:"assignee_id,omitempty"`
	AssigneeName   string    `json:"assignee_name,omitempty"`
	CanSend        bool      `json:"can_send,omitempty"`
	LastStaffSeq   int64     `json:"last_staff_seq,omitempty"`
	PatientReadSeq int64     `json:"patient_read_seq,omitempty"`
}

type Conversations struct {
	Items      []Conversation `json:"items"`
	NextCursor string         `json:"next_cursor,omitempty"`
}

type PatientConversationSummary struct {
	Latest    *Conversation `json:"latest"`
	HasUnread bool          `json:"has_unread"`
}

func (s *Service) PatientConversationSummary(ctx context.Context, session string) (PatientConversationSummary, error) {
	patient, err := s.identity.PatientSession(ctx, session)
	if err != nil {
		return PatientConversationSummary{}, err
	}
	var result PatientConversationSummary
	var latest Conversation
	err = s.db.QueryRowContext(ctx, `SELECT c.id,c.issue_type,c.title,c.status,c.updated_at,
		EXISTS(SELECT 1 FROM conversations u WHERE u.patient_id=$1 AND u.last_staff_seq>u.patient_read_seq)
		FROM conversations c WHERE c.patient_id=$1
		ORDER BY c.updated_at DESC,c.id DESC LIMIT 1`, patient.ID).
		Scan(&latest.ID, &latest.IssueType, &latest.Title, &latest.Status, &latest.UpdatedAt, &result.HasUnread)
	if errors.Is(err, sql.ErrNoRows) {
		return result, nil
	}
	if err == nil {
		result.Latest = &latest
	}
	return result, err
}

const conversationPageSize = 25

func (s *Service) PatientConversations(ctx context.Context, session, status, cursor string) (Conversations, error) {
	patient, err := s.identity.PatientSession(ctx, session)
	if err != nil {
		return Conversations{}, err
	}
	if (status != "" && status != "active" && status != "closed") || (cursor != "" && !identity.ValidID(cursor)) {
		return Conversations{}, identity.ErrInvalid
	}
	rows, err := s.db.QueryContext(ctx, `SELECT c.id,c.issue_type,c.title,c.status,c.version,c.updated_at
		FROM conversations c WHERE c.patient_id=$1 AND ($2='' OR c.status=$2)
		AND ($3='' OR (c.created_at,c.id)<(SELECT created_at,id FROM conversations
			WHERE patient_id=$1 AND id=NULLIF($3,'')::uuid))
		ORDER BY c.created_at DESC,c.id DESC LIMIT $4`, patient.ID, status, cursor, conversationPageSize+1)
	if err != nil {
		return Conversations{}, err
	}
	defer rows.Close()
	result := Conversations{Items: []Conversation{}}
	for rows.Next() {
		var item Conversation
		if err := rows.Scan(&item.ID, &item.IssueType, &item.Title, &item.Status, &item.Version, &item.UpdatedAt); err != nil {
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

func (s *Service) PatientConversation(ctx context.Context, session, id string) (Conversation, error) {
	patient, err := s.identity.PatientSession(ctx, session)
	if err != nil {
		return Conversation{}, err
	}
	if !identity.ValidID(id) {
		return Conversation{}, identity.ErrNotFound
	}
	var result Conversation
	// Read-only projection excludes consent evidence and all internal records.
	var teeth []byte
	err = s.db.QueryRowContext(ctx, `SELECT c.id,c.issue_type,c.title,c.status,c.version,c.updated_at,c.tooth_selection,
		array_to_json(c.tooth_ids),c.description,last_staff_seq,patient_read_seq,
		NOT p.blocked AND (c.status='active' OR c.reopen_on_patient_message)
		FROM conversations c JOIN patients p ON p.id=c.patient_id WHERE c.patient_id=$1 AND c.id=$2`, patient.ID, id).
		Scan(&result.ID, &result.IssueType, &result.Title, &result.Status, &result.Version,
			&result.UpdatedAt, &result.ToothSelection, &teeth, &result.Description, &result.LastStaffSeq,
			&result.PatientReadSeq, &result.CanSend)
	if errors.Is(err, sql.ErrNoRows) {
		return Conversation{}, identity.ErrNotFound
	}
	if err != nil {
		return Conversation{}, err
	}
	err = json.Unmarshal(teeth, &result.ToothIDs)
	return result, err
}
