package booking

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"bita.invalid/clinic/api/internal/identity"
)

func (s *Checkout) PatientRequests(ctx context.Context, session string) ([]Request, error) {
	patient, err := s.identity.PatientSession(ctx, session)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, readRequestSQL+
		` WHERE b.patient_id=$1 ORDER BY r.created_at DESC,r.id LIMIT 100`, patient.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Request{}
	for rows.Next() {
		var item checkoutRequest
		if err := rows.Scan(&item.ID, &item.Status, &item.Version, &item.DecisionReason, &item.doctorID, &item.Doctor, &item.StartsAt,
			&item.DepositToman, &item.HoldUntil); err != nil {
			return nil, err
		}
		items = append(items, item.Request)
	}
	return items, rows.Err()
}

type ReviewRequest struct {
	Request
	PatientName string `json:"patient_name"`
	DoctorID    string `json:"doctor_id"`
}

const staffRequestsSQL = `SELECT r.id,r.version,c.doctor_id,COALESCE(d.doctor_display_name,d.username),c.starts_at,b.deposit_toman,
		concat_ws(' ',p.first_name,p.last_name) FROM appointment_requests r
		JOIN booking_attempts b ON b.id=r.booking_attempt_id JOIN patients p ON p.id=b.patient_id
		JOIN calendar_claims c ON c.id=r.id JOIN staff_accounts d ON d.id=c.doctor_id
		WHERE c.status='pending_review' AND (c.expires_at IS NULL OR c.expires_at > clock_timestamp())
		AND NOT EXISTS (SELECT 1 FROM appointments a WHERE a.booking_request_id=r.id)`

func (s *Checkout) StaffRequests(ctx context.Context, session string) ([]ReviewRequest, error) {
	actor, err := s.identity.StaffSession(ctx, session)
	if err != nil {
		return nil, err
	}
	// All scheduling roles share the booking queue under OD-28.
	if !actor.Allows(identity.AppointmentManage) {
		return nil, identity.ErrForbidden
	}
	rows, err := s.db.QueryContext(ctx, staffRequestsSQL+`
		ORDER BY c.starts_at,r.id LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []ReviewRequest{}
	for rows.Next() {
		item, err := scanStaffRequest(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func scanStaffRequest(rows *sql.Rows) (ReviewRequest, error) {
	var item ReviewRequest
	item.Status = "pending_review"
	err := rows.Scan(&item.ID, &item.Version, &item.DoctorID, &item.Doctor, &item.StartsAt, &item.DepositToman, &item.PatientName)
	return item, err
}

type BookingRecord struct {
	Request
	ConversationID string `json:"conversation_id,omitempty"`
}

const patientBookingRecordSQL = `SELECT r.id,
		CASE WHEN c.status='pending_review' AND c.expires_at <= clock_timestamp()
			THEN 'expired'
			WHEN c.status='pending_review' AND EXISTS (SELECT 1 FROM appointments a WHERE a.booking_request_id=r.id)
			THEN 'confirmed' ELSE c.status END,
		COALESCE(d.doctor_display_name,''),c.starts_at,b.deposit_toman,
		CASE WHEN $2 THEN e.conversation_id::text ELSE '' END
		FROM appointment_requests r JOIN calendar_claims c ON c.id=r.id
		JOIN booking_attempts b ON b.id=r.booking_attempt_id
		JOIN visit_eligibilities e ON e.id=b.eligibility_id
		JOIN staff_accounts d ON d.id=c.doctor_id
		WHERE b.patient_id=$1 AND c.status<>'payment_hold'
		AND (b.has_booklet OR EXISTS (SELECT 1 FROM payment_attempts WHERE appointment_request_id=r.id AND status='applied'))`

func (s *Checkout) PatientBookingRecord(ctx context.Context, session, patientID string) ([]BookingRecord, error) {
	actor, err := s.identity.AuthorizeStaff(ctx, session, identity.RequestManage)
	if err != nil {
		return nil, err
	}
	if !identity.ValidID(patientID) {
		return nil, identity.ErrNotFound
	}
	rows, err := s.db.QueryContext(ctx, patientBookingRecordSQL+`
		ORDER BY r.created_at DESC,r.id LIMIT 100`, patientID, actor.Allows(identity.ConversationRead))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []BookingRecord{}
	for rows.Next() {
		item, err := scanBookingRecord(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func scanBookingRecord(rows *sql.Rows) (BookingRecord, error) {
	var item BookingRecord
	err := rows.Scan(&item.ID, &item.Status, &item.Doctor, &item.StartsAt, &item.DepositToman, &item.ConversationID)
	return item, err
}

type StaffRequestTarget struct {
	PatientName string    `json:"patient_name"`
	Status      string    `json:"status"`
	StartsAt    time.Time `json:"starts_at"`
}

func (s *Checkout) StaffRequestTarget(ctx context.Context, session, id, kind string) (StaffRequestTarget, error) {
	if _, err := s.identity.AuthorizeStaff(ctx, session, identity.AppointmentManage); err != nil {
		return StaffRequestTarget{}, err
	}
	if !identity.ValidID(id) {
		return StaffRequestTarget{}, identity.ErrNotFound
	}
	var item StaffRequestTarget
	var err error
	switch kind {
	case "booking":
		err = s.db.QueryRowContext(ctx, `SELECT concat_ws(' ',u.first_name,u.last_name),
			CASE WHEN c.status='pending_review' AND c.expires_at <= clock_timestamp()
				THEN 'expired' ELSE c.status END,c.starts_at
			FROM appointment_requests r JOIN calendar_claims c ON c.id=r.id
			JOIN booking_attempts b ON b.id=r.booking_attempt_id JOIN patients u ON u.id=b.patient_id
			WHERE r.id=$1 AND c.status<>'payment_hold'
			AND (b.has_booklet OR EXISTS (SELECT 1 FROM payment_attempts WHERE appointment_request_id=r.id AND status='applied'))`, id).
			Scan(&item.PatientName, &item.Status, &item.StartsAt)
	case "reschedule", "cancel":
		err = s.db.QueryRowContext(ctx, `SELECT concat_ws(' ',u.first_name,u.last_name),x.status,
			COALESCE(x.requested_start,x.previous_start) FROM appointment_changes x
			JOIN appointments a ON a.id=x.appointment_id JOIN patients u ON u.id=a.patient_id
			WHERE x.id=$1 AND x.kind=$2`, id, kind).Scan(&item.PatientName, &item.Status, &item.StartsAt)
	default:
		return StaffRequestTarget{}, identity.ErrInvalid
	}
	if errors.Is(err, sql.ErrNoRows) {
		err = identity.ErrNotFound
	}
	return item, err
}
