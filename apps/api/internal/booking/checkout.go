package booking

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"bita.invalid/clinic/api/internal/calendar"
	"bita.invalid/clinic/api/internal/identity"
	"bita.invalid/clinic/api/internal/payments"
)

const holdDuration = 15 * time.Minute

type Checkout struct {
	*Service
	provider string
	gateways map[string]payments.Gateway
}

func NewCheckout(booking *Service, provider string, gateways map[string]payments.Gateway) *Checkout {
	return &Checkout{Service: booking, provider: provider, gateways: gateways}
}

type Request struct {
	ID             string               `json:"appointment_request_id"`
	Status         calendar.ClaimStatus `json:"status"`
	Version        int64                `json:"version"`
	DecisionReason string               `json:"decision_reason,omitempty"`
	Doctor         string               `json:"doctor,omitempty"`
	StartsAt       time.Time            `json:"starts_at"`
	DepositToman   int                  `json:"deposit_toman"`
	HoldUntil      *time.Time           `json:"hold_expires_at,omitempty"`
	Payment        *Payment             `json:"payment,omitempty"`
	CanRetry       bool                 `json:"can_retry"`
	Paid           bool                 `json:"paid"`
	Unresolved     bool                 `json:"unresolved"`
	RefundStatus   string               `json:"refund_status,omitempty"`
	Refund         *Refund              `json:"refund,omitempty"`
}

type Payment struct {
	ID            string     `json:"payment_attempt_id"`
	Status        string     `json:"status"`
	RedirectUntil *time.Time `json:"redirect_expires_at,omitempty"`
}

type checkoutRequest struct {
	Request
	doctorID string
}

const readRequestSQL = `SELECT r.id,
	CASE WHEN c.status IN ('payment_hold','pending_review') AND c.expires_at <= clock_timestamp()
		THEN 'expired'
		WHEN c.status='pending_review' AND EXISTS (SELECT 1 FROM appointments a WHERE a.booking_request_id=r.id)
		AND NOT EXISTS (SELECT 1 FROM refund_requests f JOIN payment_attempts fp ON fp.id=f.payment_attempt_id
			WHERE fp.appointment_request_id=r.id AND f.review_status='replacement_pending')
		THEN 'confirmed' ELSE c.status END,
	r.version,COALESCE(r.decision_reason,''),c.doctor_id, COALESCE(d.doctor_display_name,''), c.starts_at, b.deposit_toman, r.hold_expires_at
	FROM appointment_requests r JOIN calendar_claims c ON c.id=r.id
	JOIN booking_attempts b ON b.id=r.booking_attempt_id JOIN staff_accounts d ON d.id=c.doctor_id`

func readRequest(row *sql.Row) (checkoutRequest, error) {
	var item checkoutRequest
	err := row.Scan(&item.ID, &item.Status, &item.Version, &item.DecisionReason, &item.doctorID, &item.Doctor, &item.StartsAt,
		&item.DepositToman, &item.HoldUntil)
	if errors.Is(err, sql.ErrNoRows) {
		err = identity.ErrNotFound
	}
	return item, err
}

// Finalize reserves the reviewed slot once. The request ID also owns the
// existing calendar claim for both paid and booklet flows.
func (s *Checkout) Finalize(ctx context.Context, session, summaryID string) (Request, error) {
	if !identity.ValidID(summaryID) {
		return Request{}, identity.ErrNotFound
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Request{}, err
	}
	defer tx.Rollback()
	patient, err := s.identity.LockPatientSession(ctx, tx, session, identity.BookingCreate)
	if err != nil {
		return Request{}, err
	}
	item, err := readRequest(tx.QueryRowContext(ctx, readRequestSQL+
		` WHERE r.booking_attempt_id=$1 AND b.patient_id=$2`, summaryID, patient.ID))
	if err == nil {
		return s.requestState(ctx, tx, item.Request)
	}
	if !errors.Is(err, identity.ErrNotFound) {
		return Request{}, err
	}
	summary, err := readAttempt(tx.QueryRowContext(ctx, "SELECT "+attemptColumns+
		" FROM booking_attempts WHERE id=$1 AND patient_id=$2", summaryID, patient.ID))
	if errors.Is(err, sql.ErrNoRows) {
		return Request{}, identity.ErrNotFound
	}
	if err != nil {
		return Request{}, err
	}
	if !summary.HasBooklet {
		if err := payments.Ready(ctx, s.gateways[s.provider], tx); err != nil {
			return Request{}, err
		}
	}
	doctor, err := s.eligibleDoctor(ctx, tx, patient.ID, summary.EligibilityID)
	if err != nil {
		return Request{}, err
	}
	var conflicting bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM booking_attempts b JOIN appointment_requests r ON r.booking_attempt_id=b.id
		JOIN calendar_claims c ON c.id=r.id WHERE b.eligibility_id=$1 AND (
		(c.status IN ('payment_hold','pending_review','confirmed')
		 AND (c.expires_at IS NULL OR c.expires_at > clock_timestamp()))
		OR (c.status <> 'cancelled' AND r.hold_expires_at <= clock_timestamp()
		    AND c.status IN ('expired','payment_hold') AND c.starts_at=$2)))`,
		summary.EligibilityID, summary.StartsAt).Scan(&conflicting)
	if err != nil {
		return Request{}, err
	}
	if conflicting {
		return Request{}, identity.ErrConflict
	}
	var id string
	var now time.Time
	err = tx.QueryRowContext(ctx, `SELECT gen_random_uuid(), clock_timestamp()`).Scan(&id, &now)
	if err != nil {
		return Request{}, err
	}
	expiry := summary.StartsAt
	var holdUntil *time.Time
	status := calendar.PendingReview
	if !summary.HasBooklet {
		deadline := now.Add(holdDuration)
		holdUntil = &deadline
		if deadline.Before(expiry) {
			expiry = deadline
		}
		status = calendar.PaymentHold
	}
	slot, err := s.calendar.Allocate(ctx, tx, id, doctor, serviceCode, summary.StartsAt, status, &expiry)
	if err != nil {
		return Request{}, err
	}
	if !slot.EndsAt.Equal(summary.EndsAt) {
		return Request{}, identity.ErrConflict
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO appointment_requests(id,booking_attempt_id,created_at,hold_expires_at)
		VALUES($1,$2,$3,$4)`, id, summaryID, now, holdUntil)
	if err != nil {
		return Request{}, err
	}
	item, err = readRequest(tx.QueryRowContext(ctx, readRequestSQL+" WHERE r.id=$1", id))
	if err != nil {
		return Request{}, err
	}
	if summary.HasBooklet {
		if err := emitAppointmentRequest(ctx, tx, patient.ID, AppointmentResult{id, string(status), item.Version}, "booking"); err != nil {
			return Request{}, err
		}
	}
	return item.Request, tx.Commit()
}

func (s *Checkout) PatientRequest(ctx context.Context, session, id string) (Request, error) {
	patient, err := s.identity.PatientSession(ctx, session)
	if err != nil {
		return Request{}, err
	}
	item, err := s.ownedRequest(ctx, s.db, patient.ID, id)
	if err != nil {
		return Request{}, err
	}
	return s.requestState(ctx, s.db, item.Request)
}

func (s *Checkout) ownedRequest(ctx context.Context, db rowQueryer, patient, id string) (checkoutRequest, error) {
	if !identity.ValidID(id) {
		return checkoutRequest{}, identity.ErrNotFound
	}
	return readRequest(db.QueryRowContext(ctx, readRequestSQL+
		" WHERE r.id=$1 AND b.patient_id=$2", id, patient))
}

func (s *Checkout) requestState(ctx context.Context, db rowQueryer, item Request) (Request, error) {
	var last Payment
	var refundJSON []byte
	err := db.QueryRowContext(ctx, `SELECT id, CASE WHEN status='creating'
		AND created_at <= clock_timestamp() - interval '20 seconds' THEN 'creation_unknown'
		WHEN status='started' AND redirected_at+interval '10 minutes' <= clock_timestamp()
		THEN 'unresolved' ELSE status END,
		CASE WHEN redirected_at IS NOT NULL THEN LEAST(redirected_at + interval '10 minutes', $2::timestamptz) END,
		EXISTS (SELECT 1 FROM payment_attempts WHERE appointment_request_id=$1 AND verified_at IS NOT NULL),
		EXISTS (SELECT 1 FROM payment_attempts WHERE appointment_request_id=$1 AND
		  (status IN ('creation_unknown','started','unresolved')
		   OR status='creating' AND created_at <= clock_timestamp()-interval '20 seconds')),
		(SELECT jsonb_build_object('id',f.id,'status',`+refundStatusSQL+`,
			'version',f.review_version,'reason',COALESCE(f.decision_reason,''))
			FROM refund_requests f JOIN payment_attempts fp ON fp.id=f.payment_attempt_id
			WHERE fp.appointment_request_id=$1
			ORDER BY (f.refunded_at IS NOT NULL),
				(f.review_status='rejected'),(f.approved_at IS NOT NULL),f.created_at LIMIT 1)
		FROM payment_attempts p WHERE p.appointment_request_id=$1
		AND NOT EXISTS (SELECT 1 FROM payment_attempts n WHERE n.appointment_request_id=$1 AND n.previous_id=p.id)`, item.ID, item.HoldUntil).
		Scan(&last.ID, &last.Status, &last.RedirectUntil, &item.Paid, &item.Unresolved, &refundJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return item, nil
	}
	if err != nil {
		return Request{}, err
	}
	item.Payment = &last
	if len(refundJSON) != 0 {
		var refund Refund
		if err := json.Unmarshal(refundJSON, &refund); err != nil {
			return Request{}, err
		}
		item.Refund = &refund
		item.RefundStatus = refund.Status
	}
	item.CanRetry = item.Status == calendar.PaymentHold && !item.Paid &&
		(last.Status == "unresolved" || last.Status == "creation_unknown")
	return item, nil
}

func (s *Checkout) CancelPayment(ctx context.Context, session, id string, confirmed bool) (Request, error) {
	if !confirmed {
		return Request{}, identity.ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Request{}, err
	}
	defer tx.Rollback()
	patient, err := s.identity.LockPatientSession(ctx, tx, session, identity.PatientReadSelf)
	if err != nil {
		return Request{}, err
	}
	item, err := s.ownedRequest(ctx, tx, patient.ID, id)
	if err != nil {
		return Request{}, err
	}
	status, _, err := s.calendar.LockClaim(ctx, tx, id, item.doctorID, false)
	if err != nil {
		return Request{}, err
	}
	switch status {
	case calendar.PaymentHold:
		if err := s.calendar.Transition(ctx, tx, id, item.doctorID, status, calendar.Cancelled); err != nil {
			return Request{}, err
		}
		status = calendar.Cancelled
	case calendar.Cancelled, calendar.Expired:
	default:
		return Request{}, identity.ErrConflict
	}
	item.Status = status
	result, err := s.requestState(ctx, tx, item.Request)
	if err != nil {
		return Request{}, err
	}
	return result, tx.Commit()
}
