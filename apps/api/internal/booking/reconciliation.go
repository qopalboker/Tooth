package booking

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"bita.invalid/clinic/api/internal/calendar"
	"bita.invalid/clinic/api/internal/identity"
	"bita.invalid/clinic/api/internal/payments"
)

func (s *Checkout) Callback(ctx context.Context, provider, providerID, session string) (string, error) {
	var attempt, requestID, patientID string
	err := s.db.QueryRowContext(ctx, `SELECT p.id,p.appointment_request_id,b.patient_id FROM payment_attempts p
		JOIN appointment_requests r ON r.id=p.appointment_request_id JOIN booking_attempts b ON b.id=r.booking_attempt_id
		WHERE p.provider=$1 AND p.provider_id=$2 AND p.redirected_at IS NOT NULL`, provider, providerID).
		Scan(&attempt, &requestID, &patientID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", identity.ErrNotFound
	}
	if err != nil {
		return "", err
	}
	// The provider parameters can trigger a read from the gateway. Only
	// the returning patient can end their browser's local attempt early.
	owner := false
	if patient, err := s.identity.PatientSession(ctx, session); err == nil && patient.ID == patientID {
		owner = true
		if _, err := s.db.ExecContext(ctx, `UPDATE payment_attempts SET status='unresolved',
			check_after=LEAST(check_after,clock_timestamp()),returned_at=clock_timestamp()
			WHERE id=$1 AND status IN ('started','unresolved') AND returned_at IS NULL`, attempt); err != nil {
			return requestID, err
		}
	}
	if !owner {
		requestID = ""
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	return requestID, s.checkPayment(ctx, attempt, true)
}

func (s *Checkout) checkPayment(ctx context.Context, id string, onReturn bool) (resultErr error) {
	var provider, providerID, requestID string
	var amount int64
	var lease time.Time
	// The short lease survives process restarts and prevents parallel Verify
	// calls. A returning browser can expedite a scheduled check only once.
	err := s.db.QueryRowContext(ctx, `UPDATE payment_attempts SET
		check_lease_until=clock_timestamp()+interval '30 seconds',
		check_after=clock_timestamp()+CASE
			WHEN redirected_at < clock_timestamp()-interval '1 day' THEN interval '6 hours'
			WHEN redirected_at < clock_timestamp()-interval '20 minutes' THEN interval '15 minutes'
			ELSE interval '1 minute' END
		WHERE id=$1 AND status IN ('started','unresolved') AND check_lease_until <= clock_timestamp()
		AND (check_after <= clock_timestamp() OR ($2 AND status='started' AND check_after <= redirected_at+interval '31 seconds'))
		RETURNING provider,provider_id,appointment_request_id,amount_toman,check_lease_until`, id, onReturn).
		Scan(&provider, &providerID, &requestID, &amount, &lease)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	gateway := s.gateways[provider]
	if gateway == nil {
		return payments.ErrGatewayUnavailable
	}
	defer func() {
		release, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		_, err := s.db.ExecContext(release, `UPDATE payment_attempts SET check_lease_until='-infinity'
			WHERE id=$1 AND check_lease_until=$2`, id, lease)
		resultErr = errors.Join(resultErr, err)
	}()
	state, gatewayErr := gateway.Check(ctx, providerID, id, amount)
	if gatewayErr != nil || !state.Received {
		_, err := s.db.ExecContext(ctx, `UPDATE payment_attempts p SET status='unresolved' FROM appointment_requests r
			WHERE r.id=p.appointment_request_id AND p.id=$1 AND p.status='started'
			AND LEAST(p.redirected_at+interval '10 minutes',r.hold_expires_at) <= clock_timestamp()`, id)
		return err
	}
	if state.BankReference == "" && !state.Sandbox {
		return payments.ErrGatewayUnavailable
	}
	return s.applyPayment(ctx, id, requestID, state)
}

func (s *Checkout) applyPayment(ctx context.Context, id, requestID string, state payments.Verification) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var blocked bool
	var patientID string
	err = tx.QueryRowContext(ctx, `SELECT p.blocked,p.id FROM patients p JOIN booking_attempts b ON b.patient_id=p.id
		JOIN appointment_requests r ON r.booking_attempt_id=b.id WHERE r.id=$1 FOR UPDATE OF p`, requestID).Scan(&blocked, &patientID)
	if err != nil {
		return err
	}
	item, err := readRequest(tx.QueryRowContext(ctx, readRequestSQL+" WHERE r.id=$1", requestID))
	if err != nil {
		return err
	}
	var processed bool
	err = tx.QueryRowContext(ctx, `SELECT verified_at IS NOT NULL FROM payment_attempts WHERE id=$1`, id).Scan(&processed)
	if err != nil || processed {
		return err
	}
	status, _, err := s.calendar.LockClaim(ctx, tx, requestID, item.doctorID, false)
	if err != nil {
		return err
	}
	outcome := "needs_refund"
	if !blocked && status == calendar.PaymentHold {
		err = s.calendar.Transition(ctx, tx, requestID, item.doctorID, status, calendar.PendingReview)
		if err == nil {
			outcome = "applied"
		} else if !errors.Is(err, identity.ErrConflict) && !errors.Is(err, identity.ErrNotFound) {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE payment_attempts SET status=$2,verified_at=clock_timestamp(),bank_reference=NULLIF($3,''),
		sandbox_verified=$4 WHERE id=$1`, id, outcome, state.BankReference, state.Sandbox)
	if err != nil {
		return err
	}
	if outcome == "needs_refund" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO refund_requests(payment_attempt_id,reason)
			VALUES($1,'unallocated_payment') ON CONFLICT(payment_attempt_id) DO NOTHING`, id); err != nil {
			return err
		}
	}
	if outcome == "applied" {
		if err := emitAppointmentRequest(ctx, tx, patientID, AppointmentResult{requestID, "pending_review", item.Version}, "booking"); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Checkout) Reconcile(ctx context.Context) error {
	// Capacity reads already treat elapsed claims as expired. Materialize
	// expiry without waiting for a payment response or a new allocation.
	_, err := s.db.ExecContext(ctx, `UPDATE calendar_claims SET status='expired'
		WHERE expires_at <= clock_timestamp() AND status IN ('payment_hold','pending_review')`)
	if err != nil || len(s.gateways) == 0 {
		return err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM payment_attempts WHERE status IN ('started','unresolved')
		AND check_after <= clock_timestamp() AND check_lease_until <= clock_timestamp() ORDER BY check_after LIMIT 10`)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	var checkErr error
	for _, id := range ids {
		checkErr = errors.Join(checkErr, s.checkPayment(ctx, id, false))
	}
	return checkErr
}

func (s *Checkout) Run(ctx context.Context, logger *slog.Logger) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		if err := s.Reconcile(ctx); err != nil && ctx.Err() == nil {
			logger.Warn("appointment payment reconciliation failed")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// CancelOnBlock runs under the same patient lock as payment application. The
// caller handles associated conversation history in the same transaction.
func (s *Checkout) CancelOnBlock(ctx context.Context, tx *sql.Tx, patientID string) error {
	_, err := tx.ExecContext(ctx, `WITH owned AS (
		SELECT r.id FROM appointment_requests r JOIN booking_attempts b ON b.id=r.booking_attempt_id WHERE b.patient_id=$1
		UNION SELECT id FROM appointments WHERE patient_id=$1
	), active AS (
	SELECT c.id,c.status FROM calendar_claims c JOIN owned ON c.id=owned.id
		WHERE c.status IN ('payment_hold','pending_review','confirmed')
	), cancelled AS (
	UPDATE calendar_claims c SET status='cancelled',expires_at=NULL FROM active
		WHERE c.id=active.id AND c.status=active.status
		AND (c.expires_at IS NULL OR c.expires_at > clock_timestamp()) RETURNING c.id,active.status AS old_status
	), booking_updates AS (
		UPDATE appointment_requests r SET version=version+1,decision_reason='account_blocked'
		FROM cancelled c WHERE r.id=c.id
	), appointment_updates AS (
		UPDATE appointments a SET version=version+1 FROM cancelled c WHERE a.id=c.id
	), change_updates AS (
		UPDATE appointment_changes x SET status='cancelled',version=version+1,reason='account_blocked'
		FROM cancelled c WHERE x.appointment_id=c.id AND x.status IN ('pending_review','needs_alternative')
	), refunds AS (
		INSERT INTO refund_requests(payment_attempt_id,reason)
		SELECT p.payment_attempt_id,'cancelled_while_blocked' FROM cancelled c
		JOIN appointment_deposit_payments p ON c.id=p.appointment_id
		WHERE NOT EXISTS (
			SELECT 1 FROM refund_requests f WHERE f.payment_attempt_id=p.payment_attempt_id AND f.review_status='replacement_pending'
		) ON CONFLICT(payment_attempt_id) DO UPDATE SET
			reason=EXCLUDED.reason,review_status='pending_review',decision_reason=NULL,
			original_starts_at=NULL,review_version=refund_requests.review_version+1
		WHERE refund_requests.review_status='rejected' AND refund_requests.decision_reason='patient_will_attend'
	), waiting_refunds AS (
		UPDATE refund_requests f SET review_status='waiting_unblock',replacement_change_id=NULL,
			review_version=review_version+1
		FROM appointment_changes x JOIN cancelled c ON c.id=x.appointment_id
		WHERE f.replacement_change_id=x.id
	), sms_jobs AS (
	INSERT INTO patient_sms_jobs(dedupe_key,patient_id,kind)
	SELECT 'appointment-block-cancelled:'||gen_random_uuid(),$1::uuid,
		CASE WHEN a.id IS NULL THEN 'booking_cancelled' ELSE 'appointment_cancelled' END
	FROM cancelled c LEFT JOIN appointments a ON a.id=c.id WHERE c.old_status <> 'payment_hold'
	)
	INSERT INTO outbox_events(dedupe_key,kind,payload)
	SELECT 'appointment_request.changed:'||gen_random_uuid()::text,'appointment_request.changed',
		jsonb_build_object('patient_id',$1::uuid,'request_id',c.id,'status','cancelled')
	FROM cancelled c`, patientID)
	return err
}
