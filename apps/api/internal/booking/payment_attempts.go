package booking

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"bita.invalid/clinic/api/internal/calendar"
	"bita.invalid/clinic/api/internal/identity"
	"bita.invalid/clinic/api/internal/payments"
)

// StartPayment is keyed by the predecessor, including the initial nil
// predecessor. Concurrent submissions reserve only one provider creation.
func (s *Checkout) StartPayment(ctx context.Context, session, id string, previous *string) (Request, error) {
	if previous != nil && !identity.ValidID(*previous) {
		return Request{}, identity.ErrInvalid
	}
	item, attempt, err := s.reservePayment(ctx, session, id, previous)
	if err != nil || attempt == "" {
		return item, err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 12*time.Second)
	defer cancel()
	providerID, providerErr := s.gateways[s.provider].Create(ctx, attempt, int64(item.DepositToman))
	if providerErr != nil || providerID == "" {
		_, err = s.db.ExecContext(ctx, `UPDATE payment_attempts SET status='creation_unknown' WHERE id=$1`, attempt)
	} else {
		_, err = s.db.ExecContext(ctx, `UPDATE payment_attempts SET status='ready',provider_id=$2 WHERE id=$1`, attempt, providerID)
	}
	if err != nil {
		return Request{}, err
	}
	return s.PatientRequest(ctx, session, id)
}

func (s *Checkout) reservePayment(ctx context.Context, session, id string, previous *string) (Request, string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Request{}, "", err
	}
	defer tx.Rollback()
	patient, err := s.identity.LockPatientSession(ctx, tx, session, identity.BookingCreate)
	if err != nil {
		return Request{}, "", err
	}
	item, err := s.ownedRequest(ctx, tx, patient.ID, id)
	if err != nil {
		return Request{}, "", err
	}
	item.Status, _, err = s.calendar.LockClaim(ctx, tx, id, item.doctorID, true)
	if err != nil {
		return Request{}, "", err
	}
	result, err := s.requestState(ctx, tx, item.Request)
	if err != nil {
		return Request{}, "", err
	}
	if result.Status == calendar.Expired {
		return Request{}, "", identity.ErrExpired
	}
	if result.Paid || result.Status == calendar.PendingReview && result.DepositToman == 0 {
		return result, "", nil
	}
	if result.Status != calendar.PaymentHold {
		return Request{}, "", identity.ErrConflict
	}
	var existing bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM payment_attempts
		WHERE appointment_request_id=$1 AND previous_id IS NOT DISTINCT FROM $2::uuid)`,
		id, previous).Scan(&existing)
	if err != nil {
		return Request{}, "", err
	}
	if existing {
		return result, "", nil
	}
	if previous != nil && (!result.CanRetry || result.Payment.ID != *previous) {
		return Request{}, "", identity.ErrConflict
	}
	if err := payments.Ready(ctx, s.gateways[s.provider], tx); err != nil {
		return Request{}, "", err
	}
	var attempt string
	err = tx.QueryRowContext(ctx, `INSERT INTO payment_attempts(appointment_request_id,previous_id,provider,amount_toman)
		VALUES($1,$2,$3,$4) RETURNING id`, id, previous, s.provider, result.DepositToman).Scan(&attempt)
	if err != nil {
		return Request{}, "", err
	}
	return result, attempt, tx.Commit()
}

func (s *Checkout) Redirect(ctx context.Context, session, id string) (string, string, error) {
	if !identity.ValidID(id) {
		return "", "", identity.ErrNotFound
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", "", err
	}
	defer tx.Rollback()
	patient, err := s.identity.LockPatientSession(ctx, tx, session, identity.BookingCreate)
	if err != nil {
		return "", "", err
	}
	var requestID string
	err = tx.QueryRowContext(ctx, `SELECT p.appointment_request_id FROM payment_attempts p
		JOIN appointment_requests r ON r.id=p.appointment_request_id
		JOIN booking_attempts b ON b.id=r.booking_attempt_id WHERE p.id=$1 AND b.patient_id=$2`,
		id, patient.ID).Scan(&requestID)
	if errors.Is(err, sql.ErrNoRows) {
		err = identity.ErrNotFound
	}
	if err != nil {
		return "", "", err
	}
	item, err := s.ownedRequest(ctx, tx, patient.ID, requestID)
	if err != nil {
		return "", requestID, err
	}
	item.Status, _, err = s.calendar.LockClaim(ctx, tx, requestID, item.doctorID, true)
	if err != nil {
		return "", requestID, err
	}
	var provider, providerID string
	if item.Status != calendar.PaymentHold {
		return "", requestID, identity.ErrConflict
	}
	err = tx.QueryRowContext(ctx, `UPDATE payment_attempts p SET
		redirected_at=COALESCE(redirected_at,clock_timestamp()), status='started',
		check_after=CASE WHEN redirected_at IS NULL THEN clock_timestamp()+interval '30 seconds' ELSE check_after END
		WHERE p.id=$1 AND p.status IN ('ready','started')
		AND (p.redirected_at IS NULL OR p.redirected_at+interval '10 minutes' > clock_timestamp())
		AND $2 > clock_timestamp()
		AND NOT EXISTS (SELECT 1 FROM payment_attempts n WHERE n.previous_id=p.id)
		AND NOT EXISTS (SELECT 1 FROM payment_attempts v WHERE v.appointment_request_id=p.appointment_request_id
			AND v.verified_at IS NOT NULL)
		RETURNING provider,provider_id`, id, item.HoldUntil).Scan(&provider, &providerID)
	if errors.Is(err, sql.ErrNoRows) {
		err = identity.ErrConflict
	}
	if err != nil {
		return "", requestID, err
	}
	gateway := s.gateways[provider]
	if err := payments.Ready(ctx, gateway, tx); err != nil {
		return "", requestID, err
	}
	destination, err := gateway.PaymentURL(providerID)
	if err != nil {
		return "", requestID, err
	}
	return destination, requestID, tx.Commit()
}
