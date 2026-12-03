package booking

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"bita.invalid/clinic/api/internal/calendar"
	"bita.invalid/clinic/api/internal/identity"
)

func (s *Checkout) decideBooking(ctx context.Context, tx *sql.Tx, cmd appointmentCommand, owner string) (AppointmentResult, string, error) {
	if cmd.realm != "staff" {
		return AppointmentResult{}, "", identity.ErrForbidden
	}
	current, err := s.currentClaim(ctx, tx, cmd.id, owner, true)
	if err != nil {
		return AppointmentResult{}, "", err
	}
	if current.version != cmd.Version {
		return AppointmentResult{}, "", identity.ErrStaleVersion
	}
	if current.status != calendar.PendingReview {
		return AppointmentResult{}, "", identity.ErrConflict
	}
	status := calendar.Confirmed
	switch {
	case cmd.Action == "approve" && cmd.Reason == "" && cmd.Slot == nil:
		err = s.calendar.Transition(ctx, tx, cmd.id, current.doctor, current.status, status)
	case cmd.Action == "reject_booking" && cmd.Reason == "time_full" && cmd.Slot != nil:
		err = s.moveConfirmed(ctx, tx, current, *cmd.Slot)
	case cmd.Action == "reject_booking" && cancellationReason(cmd.Reason) && cmd.Slot == nil:
		status = calendar.Cancelled
		err = s.cancelAppointmentClaim(ctx, tx, current, cmd.Reason)
	default:
		return AppointmentResult{}, "", identity.ErrInvalid
	}
	if err != nil {
		return AppointmentResult{}, "", err
	}
	if status == calendar.Confirmed {
		_, err = tx.ExecContext(ctx, `INSERT INTO appointments(id,patient_id,booking_request_id,source)
			VALUES($1,$2,$1,'patient_booking')`, cmd.id, owner)
		if err != nil {
			return AppointmentResult{}, "", err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE appointment_requests SET version=version+1,decision_reason=NULLIF($2,'') WHERE id=$1`,
		cmd.id, cmd.Reason)
	return AppointmentResult{cmd.id, string(status), current.version + 1}, string(current.status), err
}

func (s *Checkout) manualAppointment(ctx context.Context, tx *sql.Tx, cmd appointmentCommand, owner string) (AppointmentResult, string, error) {
	if cmd.realm != "staff" {
		return AppointmentResult{}, "", identity.ErrForbidden
	}
	if cmd.Action != "create" || cmd.Slot == nil || !identity.ValidID(cmd.DoctorID) || cmd.Reason != "" || cmd.Version != 0 {
		return AppointmentResult{}, "", identity.ErrInvalid
	}
	var id string
	if err := tx.QueryRowContext(ctx, `SELECT gen_random_uuid()`).Scan(&id); err != nil {
		return AppointmentResult{}, "", err
	}
	if _, err := s.calendar.Allocate(ctx, tx, id, cmd.DoctorID, serviceCode, *cmd.Slot, calendar.Confirmed, nil); err != nil {
		return AppointmentResult{}, "", err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO appointments(id,patient_id,source) VALUES($1,$2,'staff_manual')`, id, owner)
	return AppointmentResult{id, string(calendar.Confirmed), 1}, "", err
}

func (s *Checkout) actOnAppointment(ctx context.Context, tx *sql.Tx, cmd appointmentCommand, owner string) (AppointmentResult, string, error) {
	current, err := s.currentClaim(ctx, tx, cmd.id, owner, false)
	if err != nil {
		return AppointmentResult{}, "", err
	}
	if current.version != cmd.Version {
		return AppointmentResult{}, "", identity.ErrStaleVersion
	}
	if cmd.realm == "patient" {
		return s.requestAppointmentChange(ctx, tx, cmd, current)
	}
	if cmd.Action == "no_show" {
		return s.markNoShow(ctx, tx, current, cmd)
	}
	if current.status != calendar.Confirmed && current.status != calendar.PendingReview {
		return AppointmentResult{}, "", identity.ErrConflict
	}
	var refundOpen bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM appointment_changes x JOIN refund_requests f
		ON f.replacement_change_id=x.id WHERE x.appointment_id=$1)`, current.id).Scan(&refundOpen)
	if err != nil {
		return AppointmentResult{}, "", err
	}
	if refundOpen {
		return AppointmentResult{}, "", identity.ErrConflict
	}
	status := calendar.Confirmed
	switch {
	case cmd.Action == "reschedule" && cmd.Reason == "time_full" && cmd.Slot != nil:
		err = s.moveConfirmed(ctx, tx, current, *cmd.Slot)
	case cmd.Action == "cancel" && cancellationReason(cmd.Reason) && cmd.Slot == nil:
		status = calendar.Cancelled
		err = s.cancelAppointmentClaim(ctx, tx, current, cmd.Reason)
	default:
		return AppointmentResult{}, "", identity.ErrInvalid
	}
	if err != nil {
		return AppointmentResult{}, "", err
	}
	_, err = tx.ExecContext(ctx, `UPDATE appointment_changes SET status='cancelled',reason=$2,version=version+1
		WHERE appointment_id=$1 AND status IN ('pending_review','needs_alternative')`, current.id, cmd.Reason)
	if err != nil {
		return AppointmentResult{}, "", err
	}
	record, err := createAppointmentChange(ctx, tx, current, cmd.Action, "approved", cmd.Reason, cmd.Slot)
	if err != nil {
		return AppointmentResult{}, "", err
	}
	if err := bumpAppointment(ctx, tx, current.id); err != nil {
		return AppointmentResult{}, "", err
	}
	return AppointmentResult{record.ID, string(status), record.Version}, string(current.status), nil
}

func cancellationReason(reason string) bool {
	return reason == "patient_cancelled" || reason == "doctor_cancelled"
}

func (s *Checkout) cancelAppointmentClaim(ctx context.Context, tx *sql.Tx, current claim, reason string) error {
	if err := s.calendar.Transition(ctx, tx, current.id, current.doctor, current.status, calendar.Cancelled); err != nil {
		return err
	}
	refundReason := "cancelled_by_patient"
	if reason == "doctor_cancelled" {
		refundReason = "cancelled_by_doctor"
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO refund_requests(payment_attempt_id,reason)
		SELECT id,$2 FROM payment_attempts WHERE appointment_request_id=$1 AND status='applied'
		ON CONFLICT(payment_attempt_id) DO UPDATE SET reason=EXCLUDED.reason,review_status='pending_review',
			decision_reason=NULL,original_starts_at=NULL,review_version=refund_requests.review_version+1
		WHERE refund_requests.review_status='rejected' AND refund_requests.decision_reason='patient_will_attend'`,
		current.id, refundReason)
	return err
}

func (s *Checkout) moveConfirmed(ctx context.Context, tx *sql.Tx, current claim, slot time.Time) error {
	if _, err := s.calendar.Move(ctx, tx, current.id, current.doctor, slot, nil); err != nil {
		return err
	}
	return s.calendar.Transition(ctx, tx, current.id, current.doctor, calendar.PendingReview, calendar.Confirmed)
}

func (s *Checkout) requestAppointmentChange(ctx context.Context, tx *sql.Tx, cmd appointmentCommand, current claim) (AppointmentResult, string, error) {
	if current.status != calendar.Confirmed {
		return AppointmentResult{}, "", identity.ErrConflict
	}
	if cmd.Reason != "" || (cmd.Action != "reschedule" && cmd.Action != "cancel") || (cmd.Action == "reschedule") != (cmd.Slot != nil) {
		return AppointmentResult{}, "", identity.ErrInvalid
	}
	var open bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM appointment_changes
		WHERE appointment_id=$1 AND status IN ('pending_review','needs_alternative'))`, current.id).Scan(&open)
	if err != nil {
		return AppointmentResult{}, "", err
	}
	if open {
		return AppointmentResult{}, "", identity.ErrConflict
	}
	if cmd.Slot != nil {
		if cmd.Slot.Equal(current.start) {
			return AppointmentResult{}, "", identity.ErrInvalid
		}
		if _, err := s.calendar.Move(ctx, tx, current.id, current.doctor, *cmd.Slot, nil); err != nil {
			return AppointmentResult{}, "", err
		}
	}
	record, err := createAppointmentChange(ctx, tx, current, cmd.Action, "pending_review", "", cmd.Slot)
	if err != nil {
		return AppointmentResult{}, "", err
	}
	return record, string(current.status), bumpAppointment(ctx, tx, current.id)
}

func (s *Checkout) decideChange(ctx context.Context, tx *sql.Tx, cmd appointmentCommand, owner string) (AppointmentResult, string, error) {
	var change AppointmentChange
	err := tx.QueryRowContext(ctx, `SELECT `+changeFields+` FROM appointment_changes x
		JOIN appointments a ON a.id=x.appointment_id WHERE x.id=$1 AND a.patient_id=$2`, cmd.id, owner).
		Scan(&change.ID, &change.AppointmentID, &change.Kind, &change.Status,
			&change.Version, &change.PreviousStart, &change.RequestedStart, &change.Reason)
	if errors.Is(err, sql.ErrNoRows) {
		return AppointmentResult{}, "", identity.ErrNotFound
	}
	if err != nil {
		return AppointmentResult{}, "", err
	}
	if change.Version != cmd.Version {
		return AppointmentResult{}, "", identity.ErrStaleVersion
	}
	current, err := s.currentClaim(ctx, tx, change.AppointmentID, owner, false)
	if err != nil {
		return AppointmentResult{}, "", err
	}
	if cmd.Action == "select_replacement" {
		return s.selectReplacement(ctx, tx, cmd, change, current)
	}
	if cmd.realm != "staff" {
		return AppointmentResult{}, "", identity.ErrForbidden
	}
	if change.Status != "pending_review" || cmd.Slot != nil || cmd.Reason != "" {
		return AppointmentResult{}, "", identity.ErrConflict
	}
	if cmd.Action != "approve" && cmd.Action != "reject" {
		return AppointmentResult{}, "", identity.ErrInvalid
	}
	status := "approved"
	if cmd.Action == "reject" {
		status = "rejected"
	}
	handled, err := s.decideRefundReplacement(ctx, tx, cmd, change, current)
	if err != nil {
		return AppointmentResult{}, "", err
	}
	if !handled {
		switch {
		case cmd.Action == "approve" && change.Kind == "cancel":
			err = s.cancelAppointmentClaim(ctx, tx, current, "patient_cancelled")
		case cmd.Action == "approve":
			err = s.calendar.Transition(ctx, tx, current.id, current.doctor, calendar.PendingReview, calendar.Confirmed)
		case change.Kind == "reschedule":
			var restored bool
			restored, err = s.restoreOriginal(ctx, tx, current, change.PreviousStart)
			if !restored && err == nil {
				status = "needs_alternative"
			}
		}
	}
	if err != nil {
		return AppointmentResult{}, "", err
	}
	reason := ""
	if change.Kind == "cancel" && status == "approved" {
		reason = "patient_cancelled"
	}
	if err := updateChange(ctx, tx, change.ID, status, reason, nil); err != nil {
		return AppointmentResult{}, "", err
	}
	return AppointmentResult{change.ID, status, change.Version + 1}, change.Status, bumpAppointment(ctx, tx, current.id)
}

func (s *Checkout) restoreOriginal(ctx context.Context, tx *sql.Tx, current claim, original time.Time) (bool, error) {
	// Keep the proposed claim if the old slot cannot be reclaimed. The exclusion
	// constraint can abort an UPDATE, so isolate the attempted restoration.
	if _, err := tx.ExecContext(ctx, "SAVEPOINT restore_original_slot"); err != nil {
		return false, err
	}
	err := s.moveConfirmed(ctx, tx, current, original)
	if errors.Is(err, identity.ErrConflict) {
		if _, err := tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT restore_original_slot"); err != nil {
			return false, err
		}
		_, err := tx.ExecContext(ctx, "RELEASE SAVEPOINT restore_original_slot")
		return false, err
	}
	if err != nil {
		return false, err
	}
	_, err = tx.ExecContext(ctx, "RELEASE SAVEPOINT restore_original_slot")
	return err == nil, err
}

func (s *Checkout) selectReplacement(ctx context.Context, tx *sql.Tx, cmd appointmentCommand, change AppointmentChange, current claim) (AppointmentResult, string, error) {
	if cmd.Slot == nil || cmd.Reason != "" {
		return AppointmentResult{}, "", identity.ErrInvalid
	}
	if change.Status != "needs_alternative" || current.status != calendar.PendingReview {
		return AppointmentResult{}, "", identity.ErrConflict
	}
	if cmd.realm == "staff" {
		if err := s.moveConfirmed(ctx, tx, current, *cmd.Slot); err != nil {
			return AppointmentResult{}, "", err
		}
		if err := updateChange(ctx, tx, change.ID, "approved", "", cmd.Slot); err != nil {
			return AppointmentResult{}, "", err
		}
		return AppointmentResult{change.ID, "approved", change.Version + 1}, change.Status, bumpAppointment(ctx, tx, current.id)
	}
	if _, err := s.calendar.Move(ctx, tx, current.id, current.doctor, *cmd.Slot, nil); err != nil {
		return AppointmentResult{}, "", err
	}
	if err := updateChange(ctx, tx, change.ID, "rejected", "", nil); err != nil {
		return AppointmentResult{}, "", err
	}
	current.start = change.PreviousStart
	result, err := createAppointmentChange(ctx, tx, current, "reschedule", "pending_review", "", cmd.Slot)
	if err != nil {
		return AppointmentResult{}, "", err
	}
	return result, change.Status, bumpAppointment(ctx, tx, current.id)
}

func createAppointmentChange(ctx context.Context, tx *sql.Tx, current claim, kind, status, reason string, slot *time.Time) (AppointmentResult, error) {
	result := AppointmentResult{Status: status, Version: 1}
	err := tx.QueryRowContext(ctx, `INSERT INTO appointment_changes(appointment_id,kind,status,previous_start,requested_start,reason)
		VALUES($1,$2,$3,$4,$5,NULLIF($6,'')) RETURNING id`, current.id, kind, status, current.start, slot, reason).Scan(&result.ID)
	return result, err
}

func updateChange(ctx context.Context, tx *sql.Tx, id, status, reason string, slot *time.Time) error {
	_, err := tx.ExecContext(ctx, `UPDATE appointment_changes SET status=$2,reason=NULLIF($3,''),
		requested_start=COALESCE($4,requested_start),version=version+1 WHERE id=$1`, id, status, reason, slot)
	return err
}

func bumpAppointment(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, `UPDATE appointments SET version=version+1 WHERE id=$1`, id)
	return err
}
