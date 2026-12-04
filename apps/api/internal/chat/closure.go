package chat

import (
	"context"
	"database/sql"
	"errors"

	"bita.invalid/clinic/api/internal/identity"
)

type CloseOutcome struct {
	Status  string `json:"status"`
	Version int64  `json:"version"`
}

func (s *Service) Close(ctx context.Context, session, realm, id, key string, version int64) (CloseOutcome, error) {
	if !identity.ValidID(id) {
		return CloseOutcome{}, identity.ErrNotFound
	}
	if version < 1 {
		return CloseOutcome{}, identity.ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return CloseOutcome{}, err
	}
	defer tx.Rollback()

	var actorID, patientID string
	var staff identity.Staff
	switch realm {
	case "patient":
		patient, err := s.identity.LockPatientSession(ctx, tx, session, identity.MessageSend)
		if err != nil {
			return CloseOutcome{}, err
		}
		actorID, patientID = patient.ID, patient.ID
	case "staff":
		staff, err = s.identity.LockStaffSession(ctx, tx, session, identity.ConversationClose)
		if err != nil {
			return CloseOutcome{}, err
		}
		actorID = staff.ID
		err = tx.QueryRowContext(ctx, `SELECT p.id FROM patients p JOIN conversations c ON c.patient_id=p.id
			WHERE c.id=$1 FOR UPDATE OF p`, id).Scan(&patientID)
		if errors.Is(err, sql.ErrNoRows) {
			return CloseOutcome{}, identity.ErrNotFound
		}
		if err != nil {
			return CloseOutcome{}, err
		}
	default:
		return CloseOutcome{}, identity.ErrForbidden
	}

	var current CloseOutcome
	err = tx.QueryRowContext(ctx, `SELECT status,version FROM conversations WHERE patient_id=$1 AND id=$2`, patientID, id).
		Scan(&current.Status, &current.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return CloseOutcome{}, identity.ErrNotFound
	}
	if err != nil {
		return CloseOutcome{}, err
	}
	var target string
	var previousVersion, resultingVersion int64
	err = tx.QueryRowContext(ctx, `SELECT conversation_id,expected_version,resulting_version FROM conversation_closures
		WHERE actor_realm=$1 AND actor_id=$2 AND request_key=$3`, realm, actorID, key).
		Scan(&target, &previousVersion, &resultingVersion)
	if err == nil {
		if target != id || previousVersion != version {
			return CloseOutcome{}, identity.ErrConflict
		}
		return CloseOutcome{"closed", resultingVersion}, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return CloseOutcome{}, err
	}
	if current.Version != version {
		return CloseOutcome{}, identity.ErrStaleVersion
	}
	if current.Status == "active" {
		if err := tx.QueryRowContext(ctx, `UPDATE conversations SET status='closed',closed_reason=$2,
			version=version+1,updated_at=clock_timestamp() WHERE id=$1 RETURNING status,version`, id, realm).
			Scan(&current.Status, &current.Version); err != nil {
			return CloseOutcome{}, err
		}
		if err := publishChanged(ctx, tx, id, current.Version); err != nil {
			return CloseOutcome{}, err
		}
		if realm == "staff" {
			if _, err := tx.ExecContext(ctx, `INSERT INTO patient_staff_activity (patient_id,actor_id,actor_role,section,action)
				VALUES ($1,$2,$3,'conversation','conversation_closed')`, patientID, actorID, staff.Role); err != nil {
				return CloseOutcome{}, err
			}
		}
	}
	insert, err := tx.ExecContext(ctx, `INSERT INTO conversation_closures
		(conversation_id,actor_realm,actor_id,request_key,expected_version,resulting_version)
		VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, id, realm, actorID, key, version, current.Version)
	if err != nil {
		return CloseOutcome{}, err
	}
	if rows, err := insert.RowsAffected(); err != nil {
		return CloseOutcome{}, err
	} else if rows == 0 {
		// An actor may have reused a key concurrently on a different patient.
		return CloseOutcome{}, identity.ErrConflict
	}
	return current, tx.Commit()
}

func publishChanged(ctx context.Context, tx *sql.Tx, id string, version int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO outbox_events (dedupe_key,kind,payload)
		VALUES ('conversation.changed:'||$1::text||':'||$2::bigint,'conversation.changed',
		jsonb_build_object('conversation_id',$1::uuid,'version',$2::bigint))`, id, version)
	return err
}

func (s *Service) CloseForBlock(ctx context.Context, tx *sql.Tx, patientID string) error {
	// Acquire all conversation rows before the durable stream sequence lock.
	if _, err := tx.ExecContext(ctx, `SELECT id FROM conversations WHERE patient_id=$1 FOR UPDATE`, patientID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE conversations SET reopen_on_patient_message=true
		WHERE patient_id=$1 AND status='closed' AND NOT reopen_on_patient_message`, patientID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `WITH closed AS (
		UPDATE conversations SET status='closed',closed_reason='blocked',version=version+1,updated_at=clock_timestamp(),
			reopen_on_patient_message=true
		WHERE patient_id=$1 AND status='active' RETURNING id,version
	)
	INSERT INTO outbox_events (dedupe_key,kind,payload)
	SELECT 'conversation.changed:'||id::text||':'||version,'conversation.changed',
		jsonb_build_object('conversation_id',id,'version',version) FROM closed`, patientID)
	return err
}
