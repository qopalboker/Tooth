package booking

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"bita.invalid/clinic/api/internal/calendar"
	"bita.invalid/clinic/api/internal/identity"
	"bita.invalid/clinic/api/internal/notifications"
	"github.com/jackc/pgx/v5/pgconn"
)

const refundAttends = "patient_will_attend"
const refundLateCancellation = "late_cancellation"

type RefundDecision struct {
	Version int64      `json:"version"`
	Reason  string     `json:"reason,omitempty"`
	Slot    *time.Time `json:"slot_id,omitempty"`
}

type refundCase struct {
	claimID, doctorID, originalReason, status string
	original                                  time.Time
	version                                   int64
}

func (s *Checkout) RefundSlots(ctx context.Context, realm, session, id, from, to string) ([]calendar.Slot, error) {
	if !identity.ValidID(id) {
		return nil, identity.ErrNotFound
	}
	var owner string
	if realm == "staff" {
		if _, err := s.identity.AuthorizeStaff(ctx, session, identity.AppointmentManage); err != nil {
			return nil, err
		}
	} else {
		patient, err := s.patient(ctx, session)
		if err != nil {
			return nil, err
		}
		owner = patient.ID
	}
	var doctor string
	err := s.db.QueryRowContext(ctx, `SELECT c.doctor_id FROM refund_requests f
		JOIN payment_attempts p ON p.id=f.payment_attempt_id AND p.status='applied'
		JOIN appointment_deposit_payments deposit ON deposit.payment_attempt_id=p.id
		JOIN appointment_requests r ON r.id=p.appointment_request_id
		JOIN calendar_claims c ON c.id=deposit.appointment_id
		JOIN booking_attempts b ON b.id=r.booking_attempt_id JOIN patients u ON u.id=b.patient_id
		WHERE f.id=$1 AND ($2='' OR u.id=NULLIF($2,'')::uuid) AND NOT u.blocked
		AND f.review_status='needs_alternative' AND f.approved_at IS NULL AND c.status='cancelled'`, id, owner).Scan(&doctor)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, identity.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return s.calendar.OpenSlots(ctx, doctor, serviceCode, from, to)
}

func (s *Checkout) DecideRefund(ctx context.Context, realm, session, id, key string, input RefundDecision) (Refund, error) {
	if !identity.ValidID(id) {
		return Refund{}, identity.ErrNotFound
	}
	if input.Version < 1 || input.Slot != nil && input.Slot.IsZero() ||
		realm == "patient" && (input.Reason != "" || input.Slot == nil) ||
		realm == "staff" && (input.Reason != refundAttends && input.Reason != refundLateCancellation ||
			input.Reason == refundLateCancellation && input.Slot != nil) {
		return Refund{}, identity.ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Refund{}, err
	}
	defer tx.Rollback()
	actor, role, owner, blocked, err := s.lockRefundPatient(ctx, tx, realm, session, id)
	if err != nil {
		return Refund{}, err
	}
	var item refundCase
	err = tx.QueryRowContext(ctx, `SELECT c.id,c.doctor_id,f.reason,`+refundStatusSQL+`,
		COALESCE(f.original_starts_at,c.starts_at),f.review_version
		FROM refund_requests f JOIN payment_attempts p ON p.id=f.payment_attempt_id
		JOIN appointment_requests r ON r.id=p.appointment_request_id
		LEFT JOIN appointment_deposit_payments deposit ON deposit.payment_attempt_id=p.id
		JOIN calendar_claims c ON c.id=COALESCE(deposit.appointment_id,r.id)
		JOIN booking_attempts b ON b.id=r.booking_attempt_id
		WHERE f.id=$1 AND b.patient_id=$2 FOR UPDATE OF f`, id, owner).
		Scan(&item.claimID, &item.doctorID, &item.originalReason, &item.status, &item.original, &item.version)
	if errors.Is(err, sql.ErrNoRows) {
		return Refund{}, identity.ErrNotFound
	}
	if err != nil {
		return Refund{}, err
	}
	payload, err := json.Marshal(input)
	if err != nil {
		return Refund{}, err
	}
	var matches bool
	var replay []byte
	err = tx.QueryRowContext(ctx, `SELECT refund_id=$4 AND payload=$5::jsonb,result FROM refund_review_operations
		WHERE actor_realm=$1 AND actor_id=$2 AND request_key=$3`, realm, actor, key, id, payload).Scan(&matches, &replay)
	if err == nil {
		if !matches {
			return Refund{}, identity.ErrConflict
		}
		var result Refund
		err := json.Unmarshal(replay, &result)
		return result, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Refund{}, err
	}
	if item.version != input.Version {
		return Refund{}, identity.ErrStaleVersion
	}
	if item.originalReason == "unallocated_payment" {
		return Refund{}, identity.ErrConflict
	}
	switch item.status {
	case "pending_review", "waiting_unblock", "needs_alternative":
	default:
		return Refund{}, identity.ErrConflict
	}
	if realm == "patient" && item.status != "needs_alternative" {
		return Refund{}, identity.ErrConflict
	}
	if input.Slot != nil && item.status != "needs_alternative" {
		return Refund{}, identity.ErrConflict
	}
	status, reason, changeID, err := s.reviewRefund(ctx, tx, item, owner, realm, input, blocked)
	if err != nil {
		return Refund{}, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE refund_requests SET review_status=$2,decision_reason=$3,
		original_starts_at=$4,replacement_change_id=NULLIF($5,'')::uuid,review_version=review_version+1 WHERE id=$1`,
		id, status, reason, item.original, changeID)
	if err != nil {
		return Refund{}, err
	}
	result := Refund{ID: id, Status: status, Version: item.version + 1, Reason: reason, CanReject: true}
	snapshot, err := json.Marshal(result)
	if err != nil {
		return Refund{}, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO refund_review_operations
		(actor_realm,actor_id,actor_role,request_key,refund_id,payload,result)
		VALUES($1,$2,NULLIF($3,''),$4,$5,$6,$7)`, realm, actor, role, key, id, payload, snapshot)
	if err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			return Refund{}, identity.ErrConflict
		}
		return Refund{}, err
	}
	if changeID != "" {
		if err := emitAppointmentRequest(ctx, tx, owner, AppointmentResult{changeID, "pending_review", 1}, "reschedule"); err != nil {
			return Refund{}, err
		}
	}
	if err := emitAppointmentChange(ctx, tx, owner, AppointmentResult{item.claimID, status, result.Version}); err != nil {
		return Refund{}, err
	}
	if status == "rejected" && reason == refundAttends && item.originalReason != "no_show" {
		kind := "booking_confirmed"
		if input.Slot != nil && !input.Slot.Equal(item.original) {
			kind = "time_changed"
		}
		if err := notifications.QueueAppointmentEvent(ctx, tx, owner, id, result.Version, kind); err != nil {
			return Refund{}, err
		}
	}
	return result, tx.Commit()
}

func (s *Checkout) lockRefundPatient(ctx context.Context, tx *sql.Tx, realm, session, id string) (actor, role, owner string, blocked bool, err error) {
	if realm == "patient" {
		patient, err := s.identity.LockPatientSession(ctx, tx, session, identity.BookingCreate)
		return patient.ID, "", patient.ID, patient.Blocked, err
	}
	staff, err := s.identity.LockStaffSession(ctx, tx, session, identity.AppointmentManage)
	if err != nil {
		return "", "", "", false, err
	}
	err = tx.QueryRowContext(ctx, `SELECT u.id,u.blocked FROM refund_requests f
		JOIN payment_attempts p ON p.id=f.payment_attempt_id JOIN appointment_requests r ON r.id=p.appointment_request_id
		JOIN booking_attempts b ON b.id=r.booking_attempt_id JOIN patients u ON u.id=b.patient_id
		WHERE f.id=$1 FOR UPDATE OF u`, id).Scan(&owner, &blocked)
	if errors.Is(err, sql.ErrNoRows) {
		err = identity.ErrNotFound
	}
	return staff.ID, string(staff.Role), owner, blocked, err
}

func (s *Checkout) reviewRefund(ctx context.Context, tx *sql.Tx, item refundCase, owner, realm string, input RefundDecision, blocked bool) (status, reason, changeID string, err error) {
	if item.originalReason == "no_show" {
		if realm != "staff" || input.Slot != nil {
			return "", "", "", identity.ErrInvalid
		}
		// The recorded missed visit remains closed. A financial decision on
		// the follow-up does not reopen that appointment.
		return "rejected", input.Reason, "", nil
	}
	if input.Reason == refundLateCancellation {
		return "rejected", refundLateCancellation, "", nil
	}
	if blocked {
		return "waiting_unblock", refundAttends, "", nil
	}
	start, claimStatus := item.original, calendar.Confirmed
	if input.Slot != nil {
		start = *input.Slot
	}
	if realm == "patient" {
		claimStatus = calendar.PendingReview
	}
	if _, err := tx.ExecContext(ctx, "SAVEPOINT refund_slot"); err != nil {
		return "", "", "", err
	}
	err = s.calendar.Reinstate(ctx, tx, item.claimID, item.doctorID, start, claimStatus)
	if input.Slot == nil && errors.Is(err, identity.ErrConflict) {
		if _, err := tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT refund_slot"); err != nil {
			return "", "", "", err
		}
		_, err := tx.ExecContext(ctx, "RELEASE SAVEPOINT refund_slot")
		return "needs_alternative", refundAttends, "", err
	}
	if err != nil {
		return "", "", "", err
	}
	if _, err := tx.ExecContext(ctx, "RELEASE SAVEPOINT refund_slot"); err != nil {
		return "", "", "", err
	}
	_, err = tx.ExecContext(ctx, `WITH updated AS (
		UPDATE appointments SET version=version+1 WHERE id=$1 RETURNING id
	) INSERT INTO appointments(id,patient_id,booking_request_id,source)
		SELECT $1,$2,$1,'patient_booking' WHERE NOT EXISTS (SELECT 1 FROM updated)`,
		item.claimID, owner)
	if err != nil {
		return "", "", "", err
	}
	if realm == "staff" {
		return "rejected", refundAttends, "", nil
	}
	result, err := createAppointmentChange(ctx, tx, claim{id: item.claimID, start: item.original},
		"reschedule", "pending_review", "", &start)
	return "replacement_pending", refundAttends, result.ID, err
}

// decideRefundReplacement handles the provisional slot selected by a patient.
// It participates in the same transaction and staff audit as APT-005 decisions.
func (s *Checkout) decideRefundReplacement(ctx context.Context, tx *sql.Tx, cmd appointmentCommand, change AppointmentChange, current claim) (bool, error) {
	var id string
	err := tx.QueryRowContext(ctx, `SELECT id FROM refund_requests WHERE replacement_change_id=$1 FOR UPDATE`, change.ID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return true, err
	}
	nextClaim, nextRefund := calendar.Confirmed, "rejected"
	if cmd.Action == "reject" {
		nextClaim, nextRefund = calendar.Cancelled, "needs_alternative"
	}
	if err := s.calendar.Transition(ctx, tx, current.id, current.doctor, calendar.PendingReview, nextClaim); err != nil {
		return true, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE refund_requests SET review_status=$2,replacement_change_id=NULL,
		review_version=review_version+1 WHERE id=$1`, id, nextRefund)
	return true, err
}
