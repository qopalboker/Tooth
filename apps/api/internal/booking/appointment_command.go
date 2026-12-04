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

type AppointmentAction struct {
	Action   string     `json:"action,omitempty"`
	Version  int64      `json:"version,omitempty"`
	Reason   string     `json:"reason,omitempty"`
	Slot     *time.Time `json:"slot_id,omitempty"`
	DoctorID string     `json:"doctor_id,omitempty"`
}

type AppointmentResult struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Version int64  `json:"version"`
}

type appointmentCommand struct {
	AppointmentAction
	realm  string
	target string
	id     string
}

type claim struct {
	id, doctor string
	status     calendar.ClaimStatus
	start      time.Time
	version    int64
}

func (s *Checkout) ApplyAppointmentAction(ctx context.Context, realm, session, key, target, id string, input AppointmentAction) (AppointmentResult, error) {
	if !identity.ValidID(id) {
		return AppointmentResult{}, identity.ErrNotFound
	}
	if input.Slot != nil && input.Slot.IsZero() || target != "manual" && (input.Version < 1 || input.DoctorID != "") {
		return AppointmentResult{}, identity.ErrInvalid
	}
	cmd := appointmentCommand{AppointmentAction: input, realm: realm, target: target, id: id}
	payload, err := json.Marshal(input)
	if err != nil {
		return AppointmentResult{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return AppointmentResult{}, err
	}
	defer tx.Rollback()
	actor, role, owner, err := s.lockAppointmentActor(ctx, tx, session, cmd)
	if err != nil {
		return AppointmentResult{}, err
	}
	var same bool
	var replay []byte
	err = tx.QueryRowContext(ctx, `SELECT target_type=$4 AND target_id=$5 AND payload=$6::jsonb,result
		FROM appointment_operations WHERE actor_realm=$1 AND actor_id=$2 AND request_key=$3`,
		realm, actor, key, target, id, payload).Scan(&same, &replay)
	if err == nil {
		if !same {
			return AppointmentResult{}, identity.ErrConflict
		}
		var result AppointmentResult
		err := json.Unmarshal(replay, &result)
		return result, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return AppointmentResult{}, err
	}

	result, before, err := s.dispatchAppointment(ctx, tx, cmd, owner)
	if err != nil {
		return AppointmentResult{}, err
	}
	snapshot, err := json.Marshal(result)
	if err != nil {
		return AppointmentResult{}, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO appointment_operations
		(actor_realm,actor_id,actor_role,request_key,target_type,target_id,payload,result,status_before,status_after)
		VALUES($1,$2,NULLIF($3,''),$4,$5,$6,$7,$8,$9,$10)`,
		realm, actor, role, key, target, id, payload, snapshot, before, result.Status)
	if err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			return AppointmentResult{}, identity.ErrConflict
		}
		return AppointmentResult{}, err
	}
	if target == "no_show" && result.Status == "rescheduled" {
		// Record the allocation with the same operation as the replacement.
		// Unpaid follow-ups have no deposit row to write.
		_, err := tx.ExecContext(ctx, `INSERT INTO no_show_deposit_transfers
			(replacement_id,payment_attempt_id,actor_realm,actor_id,request_key)
			SELECT n.replacement_id,p.id,$2,$3,$4 FROM appointment_no_show_followups n
			JOIN appointments a ON a.id=n.appointment_id
			JOIN payment_attempts p ON p.appointment_request_id=a.booking_request_id AND p.status='applied'
			WHERE n.id=$1`, id, realm, actor, key)
		if err != nil {
			var pg *pgconn.PgError
			if errors.As(err, &pg) && pg.Code == "23505" {
				return AppointmentResult{}, identity.ErrConflict
			}
			return AppointmentResult{}, err
		}
	}
	requestType := ""
	if realm == "patient" {
		if target == "appointment" {
			requestType = cmd.Action
		} else if target == "change" && cmd.Action == "select_replacement" {
			requestType = "reschedule"
		}
	}
	if err := emitAppointmentRequest(ctx, tx, owner, result, requestType); err != nil {
		return AppointmentResult{}, err
	}
	if realm == "staff" || target == "no_show" {
		if err := queueAppointmentDecision(ctx, tx, owner, cmd, result); err != nil {
			return AppointmentResult{}, err
		}
	}
	return result, tx.Commit()
}

func (s *Checkout) lockAppointmentActor(ctx context.Context, tx *sql.Tx, session string, cmd appointmentCommand) (actor, role, owner string, err error) {
	if cmd.realm == "patient" {
		patient, err := s.identity.LockPatientSession(ctx, tx, session, identity.BookingCreate)
		return patient.ID, "", patient.ID, err
	}
	capability := identity.AppointmentManage
	if cmd.target == "manual" {
		capability = identity.RequestManage
	}
	staff, err := s.identity.LockStaffSession(ctx, tx, session, capability)
	if err != nil {
		return "", "", "", err
	}
	switch cmd.target {
	case "booking":
		err = tx.QueryRowContext(ctx, `SELECT b.patient_id FROM appointment_requests r
			JOIN booking_attempts b ON b.id=r.booking_attempt_id WHERE r.id=$1`, cmd.id).Scan(&owner)
	case "change":
		err = tx.QueryRowContext(ctx, `SELECT a.patient_id FROM appointments a JOIN appointment_changes x
			ON x.appointment_id=a.id WHERE x.id=$1`, cmd.id).Scan(&owner)
	case "appointment":
		err = tx.QueryRowContext(ctx, `SELECT patient_id FROM appointments WHERE id=$1`, cmd.id).Scan(&owner)
	case "no_show":
		err = tx.QueryRowContext(ctx, `SELECT a.patient_id FROM appointment_no_show_followups n
			JOIN appointments a ON a.id=n.appointment_id WHERE n.id=$1`, cmd.id).Scan(&owner)
	case "manual":
		owner = cmd.id
	default:
		return "", "", "", identity.ErrInvalid
	}
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", "", identity.ErrNotFound
	}
	if err != nil {
		return "", "", "", err
	}
	var blocked bool
	err = tx.QueryRowContext(ctx, `SELECT blocked FROM patients WHERE id=$1 FOR UPDATE`, owner).Scan(&blocked)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", "", identity.ErrNotFound
	}
	if err != nil {
		return "", "", "", err
	}
	if blocked && !(cmd.target == "no_show" && cmd.Action == "refund") {
		return "", "", "", identity.ErrAccountBlocked
	}
	return staff.ID, string(staff.Role), owner, nil
}

func (s *Checkout) dispatchAppointment(ctx context.Context, tx *sql.Tx, cmd appointmentCommand, owner string) (AppointmentResult, string, error) {
	switch cmd.target {
	case "booking":
		return s.decideBooking(ctx, tx, cmd, owner)
	case "manual":
		return s.manualAppointment(ctx, tx, cmd, owner)
	case "change":
		return s.decideChange(ctx, tx, cmd, owner)
	case "appointment":
		return s.actOnAppointment(ctx, tx, cmd, owner)
	case "no_show":
		return s.resolveNoShow(ctx, tx, cmd, owner)
	default:
		return AppointmentResult{}, "", identity.ErrInvalid
	}
}

func emitAppointmentChange(ctx context.Context, tx *sql.Tx, owner string, result AppointmentResult) error {
	return emitAppointmentRequest(ctx, tx, owner, result, "")
}

func emitAppointmentRequest(ctx context.Context, tx *sql.Tx, owner string, result AppointmentResult, requestType string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO outbox_events(dedupe_key,kind,payload)
		VALUES('appointment_request.changed:'||gen_random_uuid()::text,'appointment_request.changed',
			jsonb_strip_nulls(jsonb_build_object('patient_id',$1::uuid,'request_id',$2::uuid,
				'status',$3::text,'version',$4::bigint,'request_type',NULLIF($5::text,''))))`,
		owner, result.ID, result.Status, result.Version, requestType)
	if err != nil {
		return err
	}
	switch requestType {
	case "booking":
		return notifications.QueueAppointmentEvent(ctx, tx, owner, result.ID, result.Version, "booking_registered")
	case "reschedule":
		return notifications.QueueAppointmentEvent(ctx, tx, owner, result.ID, result.Version, "reschedule_pending")
	default:
		return nil
	}
}

func queueAppointmentDecision(ctx context.Context, tx *sql.Tx, owner string, cmd appointmentCommand, result AppointmentResult) error {
	var kind string
	switch cmd.target {
	case "booking":
		switch {
		case result.Status == "cancelled":
			kind = "booking_rejected"
		case cmd.Action == "reject_booking":
			kind = "time_changed"
		default:
			kind = "booking_confirmed"
		}
	case "manual":
		kind = "booking_confirmed"
	case "appointment":
		if cmd.Action == "no_show" {
			return nil
		}
		kind = "time_changed"
		if result.Status == "cancelled" {
			kind = "appointment_cancelled"
		}
	case "change":
		var changeKind string
		if err := tx.QueryRowContext(ctx, `SELECT kind FROM appointment_changes WHERE id=$1`, result.ID).Scan(&changeKind); err != nil {
			return err
		}
		switch {
		case changeKind == "cancel" && result.Status == "approved":
			kind = "appointment_cancelled"
		case changeKind == "cancel":
			kind = "cancellation_rejected"
		case result.Status == "approved":
			kind = "time_changed"
		default:
			kind = "reschedule_rejected"
		}
	case "no_show":
		if result.Status != "rescheduled" {
			return nil
		}
		kind = "time_changed"
	}
	return notifications.QueueAppointmentEvent(ctx, tx, owner, result.ID, result.Version, kind)
}

func (s *Checkout) currentClaim(ctx context.Context, tx *sql.Tx, id, owner string, bookingRequest bool) (claim, error) {
	item := claim{id: id}
	query := `SELECT c.doctor_id,c.starts_at,a.version FROM appointments a JOIN calendar_claims c ON c.id=a.id
		WHERE a.id=$1 AND a.patient_id=$2`
	if bookingRequest {
		query = `SELECT c.doctor_id,c.starts_at,r.version FROM appointment_requests r JOIN calendar_claims c ON c.id=r.id
			JOIN booking_attempts b ON b.id=r.booking_attempt_id WHERE r.id=$1 AND b.patient_id=$2`
	}
	err := tx.QueryRowContext(ctx, query, id, owner).Scan(&item.doctor, &item.start, &item.version)
	if errors.Is(err, sql.ErrNoRows) {
		return claim{}, identity.ErrNotFound
	}
	if err != nil {
		return claim{}, err
	}
	item.status, _, err = s.calendar.LockClaim(ctx, tx, id, item.doctor, false)
	return item, err
}
