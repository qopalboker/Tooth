package calendar

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"bita.invalid/clinic/api/internal/identity"
	"github.com/jackc/pgx/v5/pgconn"
)

type ClaimStatus string

const (
	PaymentHold   ClaimStatus = "payment_hold"
	PendingReview ClaimStatus = "pending_review"
	Confirmed     ClaimStatus = "confirmed"
	Rejected      ClaimStatus = "rejected"
	Cancelled     ClaimStatus = "cancelled"
	Expired       ClaimStatus = "expired"
	NoShow        ClaimStatus = "no_show"
)

// Allocate must run in the same transaction as creation of the owning request,
// appointment or payment attempt. That module owns request-key replay.
func (s *Service) Allocate(ctx context.Context, tx *sql.Tx, id, doctorID, serviceCode string, startsAt time.Time, status ClaimStatus, expiresAt *time.Time) (Slot, error) {
	if status != PaymentHold && status != PendingReview && status != Confirmed ||
		status == PaymentHold && expiresAt == nil || status == Confirmed && expiresAt != nil {
		return Slot{}, identity.ErrInvalid
	}
	now, err := s.lockDoctor(ctx, tx, doctorID, true)
	if err != nil {
		return Slot{}, err
	}
	slot, err := s.checkSlot(ctx, tx, serviceCode, startsAt, now)
	if err != nil {
		return Slot{}, err
	}
	if !validExpiry(expiresAt, now, slot.StartsAt) {
		return Slot{}, identity.ErrInvalid
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO calendar_claims(id,doctor_id,service_code,starts_at,ends_at,status,expires_at)
		VALUES($1,$2,$3,$4,$5,$6,$7)`, id, doctorID, serviceCode, slot.StartsAt, slot.EndsAt, status, expiresAt)
	return slot, claimError(err)
}

// Move preserves the existing claim identity. A failed UPDATE leaves the
// existing interval reserved when the outer transaction rolls back.
func (s *Service) Move(ctx context.Context, tx *sql.Tx, id, doctorID string, startsAt time.Time, expiresAt *time.Time) (Slot, error) {
	now, err := s.lockDoctor(ctx, tx, doctorID, true)
	if err != nil {
		return Slot{}, err
	}
	var serviceCode string
	err = tx.QueryRowContext(ctx, `SELECT service_code FROM calendar_claims
		WHERE id=$1 AND doctor_id=$2 AND status IN ('pending_review','confirmed')`, id, doctorID).Scan(&serviceCode)
	if errors.Is(err, sql.ErrNoRows) {
		return Slot{}, identity.ErrConflict
	}
	if err != nil {
		return Slot{}, err
	}
	slot, err := s.checkSlot(ctx, tx, serviceCode, startsAt, now)
	if err != nil {
		return Slot{}, err
	}
	if !validExpiry(expiresAt, now, slot.StartsAt) {
		return Slot{}, identity.ErrInvalid
	}
	_, err = tx.ExecContext(ctx, `UPDATE calendar_claims SET starts_at=$3,ends_at=$4,status='pending_review',expires_at=$5
		WHERE id=$1 AND doctor_id=$2`, id, doctorID, slot.StartsAt, slot.EndsAt, expiresAt)
	return slot, claimError(err)
}

// Transition only promotes a payment hold when the caller has verified the
// payment. Expired and released claims are terminal.
func (s *Service) Transition(ctx context.Context, tx *sql.Tx, id, doctorID string, from, to ClaimStatus) error {
	valid := false
	switch from {
	case PaymentHold:
		valid = to == PendingReview || to == Cancelled
	case PendingReview:
		valid = to == Confirmed || to == Rejected || to == Cancelled
	case Confirmed:
		valid = to == Cancelled || to == NoShow
	}
	if !valid {
		return identity.ErrInvalid
	}
	now, err := s.lockDoctor(ctx, tx, doctorID, to == PendingReview || to == Confirmed)
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE calendar_claims SET status=$4, expires_at=NULL
		WHERE id=$1 AND doctor_id=$2 AND status=$3
		  AND ($4 NOT IN ('confirmed','pending_review') OR starts_at>$5)
		  AND ($4<>'no_show' OR starts_at<=$5)`, id, doctorID, from, to, now)
	if err != nil {
		return err
	}
	updated, err := result.RowsAffected()
	if err == nil && updated != 1 {
		return identity.ErrConflict
	}
	return err
}

func (s *Service) lockDoctor(ctx context.Context, tx *sql.Tx, doctorID string, requireEnabled bool) (time.Time, error) {
	if !identity.ValidID(doctorID) {
		return time.Time{}, identity.ErrInvalid
	}
	// Serialize expiration and capacity changes without upgrading the shared
	// staff-session lock a doctor may already hold in the calling transaction.
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('calendar-doctor:' || $1::uuid::text, 0))`, doctorID); err != nil {
		return time.Time{}, err
	}
	var doctor bool
	err := tx.QueryRowContext(ctx, `SELECT role='doctor' AND enabled FROM staff_accounts
		WHERE id=$1 FOR SHARE`, doctorID).Scan(&doctor)
	if errors.Is(err, sql.ErrNoRows) || err == nil && requireEnabled && !doctor {
		return time.Time{}, identity.ErrNotFound
	}
	if err != nil {
		return time.Time{}, err
	}
	var now time.Time
	if err := tx.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
		return time.Time{}, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE calendar_claims SET status='expired'
		WHERE doctor_id=$1 AND status IN ('payment_hold','pending_review') AND expires_at<=$2`, doctorID, now)
	return now, err
}

func (s *Service) checkSlot(ctx context.Context, tx *sql.Tx, serviceCode string, startsAt, now time.Time) (Slot, error) {
	var version int
	if err := tx.QueryRowContext(ctx, `SELECT version FROM clinic_schedule_revisions WHERE version=1 FOR SHARE`).Scan(&version); err != nil {
		return Slot{}, err
	}
	schedule, err := s.current(ctx, tx)
	if err != nil {
		return Slot{}, err
	}
	duration, err := s.duration(ctx, tx, serviceCode, schedule)
	if err != nil {
		return Slot{}, err
	}
	local := startsAt.In(s.location)
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, s.location)
	if startsAt.After(now) && startsAt.Before(now.In(s.location).AddDate(0, 0, bookingHorizonDays)) {
		for _, slot := range daySlots(schedule, day, duration) {
			if slot.StartsAt.Equal(startsAt) {
				return slot, nil
			}
		}
	}
	return Slot{}, identity.ErrConflict
}

func validExpiry(expiresAt *time.Time, now, startsAt time.Time) bool {
	return expiresAt == nil || expiresAt.After(now) && !expiresAt.After(startsAt)
}

func claimError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && (pgErr.Code == "23P01" || pgErr.Code == "23505") {
		return identity.ErrConflict
	}
	return err
}

// LockClaim serializes the owning request's decision with any competing
// allocation and evaluates expiry using the database clock after locking.
func (s *Service) LockClaim(ctx context.Context, tx *sql.Tx, id, doctorID string, requireEnabled bool) (ClaimStatus, time.Time, error) {
	now, err := s.lockDoctor(ctx, tx, doctorID, requireEnabled)
	if err != nil {
		return "", time.Time{}, err
	}
	var status ClaimStatus
	err = tx.QueryRowContext(ctx, `SELECT status FROM calendar_claims WHERE id=$1 AND doctor_id=$2`,
		id, doctorID).Scan(&status)
	return status, now, err
}

// Reinstate reuses the original claim. Schedule validation and exclusion
// locking apply equally to the original slot and a replacement.
func (s *Service) Reinstate(ctx context.Context, tx *sql.Tx, id, doctorID string, starts time.Time, status ClaimStatus) error {
	if status != Confirmed && status != PendingReview {
		return identity.ErrInvalid
	}
	now, err := s.lockDoctor(ctx, tx, doctorID, true)
	if err != nil {
		return err
	}
	var service string
	err = tx.QueryRowContext(ctx, `SELECT service_code FROM calendar_claims
		WHERE id=$1 AND doctor_id=$2 AND status='cancelled'`, id, doctorID).Scan(&service)
	if errors.Is(err, sql.ErrNoRows) {
		return identity.ErrConflict
	}
	if err != nil {
		return err
	}
	slot, err := s.checkSlot(ctx, tx, service, starts, now)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE calendar_claims SET starts_at=$2,ends_at=$3,status=$4,expires_at=NULL
		WHERE id=$1`, id, slot.StartsAt, slot.EndsAt, status)
	return claimError(err)
}
