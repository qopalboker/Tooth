package chat

import (
	"context"
	"database/sql"
	"errors"

	"bita.invalid/clinic/api/internal/identity"
)

type Assignee struct {
	ID       string        `json:"id"`
	Username string        `json:"username"`
	Role     identity.Role `json:"role"`
}

const eligibleAssignee = "enabled AND role IN ('doctor','assistant','secretary')"

func (s *Service) Assignees(ctx context.Context, session string) ([]Assignee, error) {
	if _, err := s.identity.AuthorizeStaff(ctx, session, identity.ConversationAssign); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,username,role FROM staff_accounts WHERE `+eligibleAssignee+` ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Assignee{}
	for rows.Next() {
		var assignee Assignee
		if err := rows.Scan(&assignee.ID, &assignee.Username, &assignee.Role); err != nil {
			return nil, err
		}
		result = append(result, assignee)
	}
	return result, rows.Err()
}

func (s *Service) Assign(ctx context.Context, session, conversationID, assigneeID, key string) error {
	if !identity.ValidID(conversationID) {
		return identity.ErrNotFound
	}
	if !identity.ValidID(assigneeID) {
		return identity.ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	actor, err := s.identity.LockStaffSession(ctx, tx, session, identity.ConversationAssign)
	if err != nil {
		return err
	}
	var previous *string
	err = tx.QueryRowContext(ctx, `SELECT assignee_id FROM conversations WHERE id=$1 FOR UPDATE`, conversationID).Scan(&previous)
	if errors.Is(err, sql.ErrNoRows) {
		return identity.ErrNotFound
	}
	if err != nil {
		return err
	}
	var recorded string
	err = tx.QueryRowContext(ctx, `SELECT assignee_id FROM conversation_assignment_operations
		WHERE conversation_id=$1 AND actor_id=$2 AND request_key=$3`, conversationID, actor.ID, key).Scan(&recorded)
	if err == nil {
		if recorded != assigneeID {
			return identity.ErrConflict
		}
		return tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	err = tx.QueryRowContext(ctx, `SELECT id FROM staff_accounts WHERE id=$1 AND `+eligibleAssignee+` FOR SHARE`, assigneeID).Scan(&recorded)
	if errors.Is(err, sql.ErrNoRows) {
		return identity.ErrInvalid
	}
	if err != nil {
		return err
	}
	var operationID int64
	err = tx.QueryRowContext(ctx, `INSERT INTO conversation_assignment_operations
		(conversation_id,actor_id,actor_role,previous_assignee_id,assignee_id,request_key)
		VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`, conversationID, actor.ID, actor.Role, previous, assigneeID, key).Scan(&operationID)
	if err != nil {
		return err
	}
	if previous == nil || *previous != assigneeID {
		if _, err := tx.ExecContext(ctx, `UPDATE conversations SET assignee_id=$2 WHERE id=$1`, conversationID, assigneeID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO outbox_events (dedupe_key,kind,payload)
			VALUES ('conversation.assignment.changed:'||$2::bigint,'conversation.assignment.changed',
			jsonb_build_object('conversation_id',$1::uuid))`, conversationID, operationID); err != nil {
			return err
		}
	}
	return tx.Commit()
}
