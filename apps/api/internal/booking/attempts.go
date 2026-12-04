package booking

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"bita.invalid/clinic/api/internal/calendar"
	"bita.invalid/clinic/api/internal/identity"
)

const depositToman = 200000

type AttemptInput struct {
	EligibilityID string    `json:"eligibility_id"`
	SlotID        time.Time `json:"slot_id"`
	HasBooklet    *bool     `json:"has_booklet"`
}

type Attempt struct {
	ID            string `json:"id"`
	EligibilityID string `json:"eligibility_id"`
	Version       int64  `json:"version"`
	calendar.Slot
	HasBooklet   bool `json:"has_booklet"`
	DepositToman int  `json:"deposit_toman"`
}

const attemptColumns = "id,eligibility_id,version,starts_at,ends_at,has_booklet,deposit_toman"

func (s *Service) CreateAttempt(ctx context.Context, session, key string, input AttemptInput) (Attempt, error) {
	if input.HasBooklet == nil || input.SlotID.IsZero() {
		return Attempt{}, identity.ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Attempt{}, err
	}
	defer tx.Rollback()
	patient, err := s.identity.LockPatientSession(ctx, tx, session, identity.BookingCreate)
	if err != nil {
		return Attempt{}, err
	}
	doctor, err := s.eligibleDoctor(ctx, tx, patient.ID, input.EligibilityID)
	if err != nil {
		return Attempt{}, err
	}
	attempt, err := readAttempt(tx.QueryRowContext(ctx, "SELECT "+attemptColumns+
		" FROM booking_attempts WHERE patient_id=$1 AND request_key=$2", patient.ID, key))
	if err == nil {
		if attempt.EligibilityID != input.EligibilityID || !attempt.StartsAt.Equal(input.SlotID) || attempt.HasBooklet != *input.HasBooklet {
			return Attempt{}, identity.ErrConflict
		}
		return attempt, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Attempt{}, err
	}

	slot, err := s.calendar.Preview(ctx, tx, doctor, serviceCode, input.SlotID)
	if err != nil {
		return Attempt{}, err
	}
	amount := depositToman
	if *input.HasBooklet {
		amount = 0
	}
	attempt, err = readAttempt(tx.QueryRowContext(ctx, `INSERT INTO booking_attempts
		(patient_id,eligibility_id,starts_at,ends_at,has_booklet,deposit_toman,request_key)
		VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING `+attemptColumns,
		patient.ID, input.EligibilityID, slot.StartsAt, slot.EndsAt, *input.HasBooklet, amount, key))
	if err != nil {
		return Attempt{}, err
	}
	return attempt, tx.Commit()
}

func (s *Service) Attempt(ctx context.Context, session, id string) (Attempt, error) {
	patient, err := s.identity.PatientSession(ctx, session)
	if err != nil {
		return Attempt{}, err
	}
	if !identity.ValidID(id) {
		return Attempt{}, identity.ErrNotFound
	}
	item, err := readAttempt(s.db.QueryRowContext(ctx, "SELECT "+attemptColumns+
		" FROM booking_attempts WHERE patient_id=$1 AND id=$2", patient.ID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Attempt{}, identity.ErrNotFound
	}
	return item, err
}

func readAttempt(row *sql.Row) (Attempt, error) {
	var attempt Attempt
	err := row.Scan(&attempt.ID, &attempt.EligibilityID, &attempt.Version, &attempt.StartsAt, &attempt.EndsAt,
		&attempt.HasBooklet, &attempt.DepositToman)
	return attempt, err
}
