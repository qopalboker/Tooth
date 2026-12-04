package chat

import (
	"context"
	"database/sql"
	"errors"

	"bita.invalid/clinic/api/internal/identity"
)

func (s *Service) ReadForPatient(ctx context.Context, session, id string, seq int64) (ReadOutcome, error) {
	if !identity.ValidID(id) {
		return ReadOutcome{}, identity.ErrNotFound
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ReadOutcome{}, err
	}
	defer tx.Rollback()
	actor, err := s.identity.LockPatientSession(ctx, tx, session, identity.PatientReadSelf)
	if err != nil {
		return ReadOutcome{}, err
	}
	var last int64
	var result ReadOutcome
	err = tx.QueryRowContext(ctx, `SELECT last_staff_seq,patient_read_seq FROM conversations WHERE id=$1 AND patient_id=$2`,
		id, actor.ID).Scan(&last, &result.ThroughSeq)
	if errors.Is(err, sql.ErrNoRows) {
		return ReadOutcome{}, identity.ErrNotFound
	}
	if err != nil {
		return ReadOutcome{}, err
	}
	if seq < 0 || seq > last {
		return ReadOutcome{}, identity.ErrInvalid
	}
	advanced := seq > result.ThroughSeq
	if advanced {
		if _, err := tx.ExecContext(ctx, `UPDATE conversations SET patient_read_seq=$2 WHERE id=$1`, id, seq); err != nil {
			return ReadOutcome{}, err
		}
		result.ThroughSeq = seq
	}
	err = tx.QueryRowContext(ctx, `SELECT count(*) FROM conversations WHERE patient_id=$1 AND last_staff_seq>patient_read_seq`,
		actor.ID).Scan(&result.UnreadConversations)
	if err != nil {
		return ReadOutcome{}, err
	}
	if advanced {
		if _, err := tx.ExecContext(ctx, `INSERT INTO outbox_events (dedupe_key,kind,payload)
			VALUES ('conversation.patient.read.changed:'||$1::text||':'||$3::bigint,'conversation.read.changed',
			jsonb_build_object('conversation_id',$1::uuid,'actor_realm','patient','patient_id',$2::uuid,
				'through_seq',$3::bigint,'unread_conversations',$4::integer))`,
			id, actor.ID, seq, result.UnreadConversations); err != nil {
			return ReadOutcome{}, err
		}
	}
	return result, tx.Commit()
}
