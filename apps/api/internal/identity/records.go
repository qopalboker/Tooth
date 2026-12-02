package identity

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"
	_ "time/tzdata"
)

type AccountState struct {
	ID      string `json:"id"`
	Blocked bool   `json:"blocked"`
	Version int64  `json:"account_version"`
}

type BlockUpdate struct {
	Blocked *bool `json:"blocked"`
	Version int64 `json:"version"`
}

func (s *Service) PatientAccountState(ctx context.Context, session, id string) (AccountState, error) {
	if _, err := s.AuthorizeStaff(ctx, session, PatientBlock); err != nil {
		return AccountState{}, err
	}
	if !ValidID(id) {
		return AccountState{}, ErrNotFound
	}
	return readAccountState(ctx, s.db, id, false)
}

func readAccountState(ctx context.Context, db querier, id string, lock bool) (AccountState, error) {
	query := `SELECT blocked,account_version FROM patients WHERE id=$1`
	if lock {
		query += " FOR UPDATE"
	}
	state := AccountState{ID: id}
	err := db.QueryRowContext(ctx, query, id).Scan(&state.Blocked, &state.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return AccountState{}, ErrNotFound
	}
	return state, err
}

// LockStaffSession rechecks the staff session and capability in a write transaction.
func (s *Service) LockStaffSession(ctx context.Context, tx *sql.Tx, session string, capability Capability) (Staff, error) {
	if !ValidToken(session) {
		return Staff{}, ErrUnauthenticated
	}
	var account Staff
	err := tx.QueryRowContext(ctx, `SELECT a.id,a.username,a.role,a.enabled FROM staff_accounts a JOIN staff_sessions s ON a.id=s.staff_id
		WHERE s.token_hash=$1 AND s.revoked_at IS NULL AND s.expires_at>now() AND a.enabled FOR SHARE OF a,s`, sessionHash(session)).
		Scan(&account.ID, &account.Username, &account.Role, &account.Enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return Staff{}, ErrUnauthenticated
	}
	if err != nil {
		return Staff{}, err
	}
	if !account.Allows(capability) {
		return Staff{}, ErrForbidden
	}
	return account, nil
}

// PatientBlockEffect runs under the patient lock in the account state transaction.
type PatientBlockEffect func(context.Context, *sql.Tx, string) error

func (s *Service) UpdatePatientBlock(ctx context.Context, session, id, key string, input BlockUpdate, effect PatientBlockEffect) (AccountState, error) {
	if !ValidID(id) {
		return AccountState{}, ErrNotFound
	}
	if input.Blocked == nil || input.Version < 1 {
		return AccountState{}, ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return AccountState{}, err
	}
	defer tx.Rollback()
	actor, err := s.LockStaffSession(ctx, tx, session, PatientBlock)
	if err != nil {
		return AccountState{}, err
	}

	state, err := readAccountState(ctx, tx, id, true)
	if err != nil {
		return AccountState{}, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM patient_state_edits WHERE patient_id=$1 AND expires_at<=now()`, id); err != nil {
		return AccountState{}, err
	}

	blocked := *input.Blocked
	keyDigest := s.digest("patient-state-edit-key", actor.ID, key)
	payload := s.digest("patient-state-edit-payload", strconv.FormatBool(blocked), strconv.FormatInt(input.Version, 10))
	var storedDigest string
	var storedVersion int64
	err = tx.QueryRowContext(ctx, `SELECT payload_digest,resulting_version FROM patient_state_edits WHERE patient_id=$1 AND key_digest=$2`,
		id, keyDigest).Scan(&storedDigest, &storedVersion)
	if err == nil {
		if storedDigest != payload {
			return AccountState{}, ErrConflict
		}
		return AccountState{id, blocked, storedVersion}, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return AccountState{}, err
	}
	if input.Version != state.Version {
		return AccountState{}, ErrStaleVersion
	}
	if blocked != state.Blocked {
		err = tx.QueryRowContext(ctx, `UPDATE patients SET blocked=$2,account_version=account_version+1
			WHERE id=$1 RETURNING blocked,account_version`, id, blocked).Scan(&state.Blocked, &state.Version)
		if err != nil {
			return AccountState{}, err
		}
		if blocked && effect != nil {
			if err := effect(ctx, tx, id); err != nil {
				return AccountState{}, err
			}
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO patient_state_edits(patient_id,key_digest,payload_digest,resulting_version,expires_at)
		VALUES($1,$2,$3,$4,now()+interval '24 hours')`, id, keyDigest, payload, state.Version); err != nil {
		return AccountState{}, err
	}
	return state, tx.Commit()
}

type ActivityItem struct {
	ID            int64     `json:"id"`
	ActorID       string    `json:"actor_id"`
	ActorUsername string    `json:"actor_username"`
	ActorRole     Role      `json:"actor_role"`
	Action        string    `json:"action"`
	OccurredAt    time.Time `json:"occurred_at"`
}

func (s *Service) PatientTimeline(ctx context.Context, session, id string) ([]ActivityItem, error) {
	actor, err := s.AuthorizeStaff(ctx, session, PatientReadBase)
	if err != nil {
		return nil, err
	}
	if !ValidID(id) {
		return nil, ErrNotFound
	}
	if _, err := readAccountState(ctx, s.db, id, false); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT e.id,e.actor_id,a.username,e.actor_role,e.action,e.occurred_at
		FROM patient_staff_activity e JOIN staff_accounts a ON a.id=e.actor_id
		WHERE e.patient_id=$1 AND (e.section='patient' OR ($2 AND e.section='conversation'))
		ORDER BY e.occurred_at DESC,e.id DESC LIMIT 50`, id, actor.Allows(ConversationRead))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	location, err := time.LoadLocation("Asia/Tehran")
	if err != nil {
		return nil, err
	}
	items := make([]ActivityItem, 0)
	for rows.Next() {
		var item ActivityItem
		if err := rows.Scan(&item.ID, &item.ActorID, &item.ActorUsername, &item.ActorRole, &item.Action, &item.OccurredAt); err != nil {
			return nil, err
		}
		item.OccurredAt = item.OccurredAt.In(location)
		items = append(items, item)
	}
	return items, rows.Err()
}
