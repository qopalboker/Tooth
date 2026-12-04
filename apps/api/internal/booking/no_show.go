package booking

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"bita.invalid/clinic/api/internal/calendar"
	"bita.invalid/clinic/api/internal/identity"
)

type NoShowFollowUp struct {
	ID            string     `json:"id"`
	AppointmentID string     `json:"appointment_id"`
	StartsAt      time.Time  `json:"starts_at"`
	Status        string     `json:"status"`
	Version       int64      `json:"version"`
	PatientName   string     `json:"patient_name,omitempty"`
	DepositPaid   bool       `json:"deposit_paid"`
	CanReschedule bool       `json:"can_reschedule"`
	CanRefund     bool       `json:"can_refund,omitempty"`
	TransferredAt *time.Time `json:"deposit_transferred_at,omitempty"`
	ReplacementID string     `json:"replacement_id,omitempty"`
	ReplacementAt *time.Time `json:"replacement_starts_at,omitempty"`
	RefundID      string     `json:"refund_id,omitempty"`
	RefundStatus  string     `json:"refund_status,omitempty"`
}

type NoShowPage struct {
	Items      []NoShowFollowUp `json:"items"`
	NextBefore string           `json:"next_before,omitempty"`
}

const noShowRows = ` FROM appointment_no_show_followups n JOIN appointments a ON a.id=n.appointment_id
	JOIN calendar_claims c ON c.id=a.id JOIN patients p ON p.id=a.patient_id
	LEFT JOIN appointment_deposit_payments deposit ON deposit.appointment_id=a.id
	LEFT JOIN refund_requests funding_refund ON funding_refund.payment_attempt_id=deposit.payment_attempt_id`

const noShowRefundAvailable = `(funding_refund.id IS NULL OR (funding_refund.review_status='rejected'
	AND funding_refund.decision_reason IS NOT DISTINCT FROM 'patient_will_attend'
	AND funding_refund.approved_at IS NULL AND funding_refund.refunded_at IS NULL))`

const noShowCanReschedule = `(deposit.payment_attempt_id IS NULL OR
	(NOT deposit.transferred AND ` + noShowRefundAvailable + `))`

const activeNoShow = `n.status IN ('pending','reschedule_open')`
const patientNoShowSelection = `(n.status='reschedule_open' OR (n.status='pending' AND deposit.payment_attempt_id IS NOT NULL))`
const depositTransferOperation = ` LEFT JOIN appointment_operations op
	ON (op.actor_realm,op.actor_id,op.request_key)=(t.actor_realm,t.actor_id,t.request_key)`

func (s *Checkout) NoShowFollowUps(ctx context.Context, realm, session, before string, pendingOnly bool) (NoShowPage, error) {
	owner, err := s.appointmentsViewer(ctx, realm, session)
	if err != nil {
		return NoShowPage{}, err
	}
	if before != "" && !identity.ValidID(before) {
		return NoShowPage{}, identity.ErrInvalid
	}
	const pageSize = 25
	rows, err := s.db.QueryContext(ctx, `SELECT n.id,n.appointment_id,c.starts_at,n.status,n.version,
		CASE WHEN $1='' THEN concat_ws(' ',p.first_name,p.last_name) ELSE '' END,
		(deposit.payment_attempt_id IS NOT NULL OR t.payment_attempt_id IS NOT NULL),
		(NOT p.blocked AND `+noShowCanReschedule+` AND
			($1='' AND `+activeNoShow+` OR $1<>'' AND `+patientNoShowSelection+`)),
		($1='' AND `+activeNoShow+` AND deposit.payment_attempt_id IS NOT NULL AND `+noShowRefundAvailable+`),
		op.occurred_at,
		COALESCE(n.replacement_id::text,''),replacement.starts_at,COALESCE(f.id::text,''),
		CASE WHEN f.id IS NOT NULL THEN `+refundStatusSQL+` ELSE '' END `+noShowRows+`
		LEFT JOIN calendar_claims replacement ON replacement.id=n.replacement_id
		LEFT JOIN no_show_deposit_transfers t ON t.replacement_id=n.replacement_id`+depositTransferOperation+`
		LEFT JOIN refund_requests f ON f.id=n.refund_id
		WHERE ($1='' OR a.patient_id=NULLIF($1,'')::uuid)
		AND (NOT $3 OR `+activeNoShow+`)
		AND ($2='' OR (n.created_at,n.id) < (SELECT x.created_at,x.id FROM appointment_no_show_followups x
			JOIN appointments origin ON origin.id=x.appointment_id
			WHERE x.id=NULLIF($2,'')::uuid AND ($1='' OR origin.patient_id=NULLIF($1,'')::uuid)))
		ORDER BY n.created_at DESC,n.id DESC LIMIT $4`, owner, before, pendingOnly, pageSize+1)
	if err != nil {
		return NoShowPage{}, err
	}
	defer rows.Close()
	page := NoShowPage{Items: []NoShowFollowUp{}}
	for rows.Next() {
		var item NoShowFollowUp
		if err := rows.Scan(&item.ID, &item.AppointmentID, &item.StartsAt, &item.Status, &item.Version, &item.PatientName,
			&item.DepositPaid, &item.CanReschedule, &item.CanRefund, &item.TransferredAt,
			&item.ReplacementID, &item.ReplacementAt, &item.RefundID, &item.RefundStatus); err != nil {
			return NoShowPage{}, err
		}
		if len(page.Items) == pageSize {
			page.NextBefore = page.Items[pageSize-1].ID
			break
		}
		page.Items = append(page.Items, item)
	}
	return page, rows.Err()
}

func (s *Checkout) NoShowSlots(ctx context.Context, realm, session, id, from, to string) ([]calendar.Slot, error) {
	owner, err := s.appointmentsViewer(ctx, realm, session)
	if err != nil {
		return nil, err
	}
	if !identity.ValidID(id) {
		return nil, identity.ErrNotFound
	}
	var doctor, code string
	var canReschedule bool
	err = s.db.QueryRowContext(ctx, `SELECT c.doctor_id,c.service_code,`+noShowCanReschedule+noShowRows+`
		WHERE n.id=$1 AND c.status='no_show' AND NOT p.blocked
		AND ($2='' AND `+activeNoShow+`
			OR a.patient_id=NULLIF($2,'')::uuid AND `+patientNoShowSelection+`)`, id, owner).
		Scan(&doctor, &code, &canReschedule)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, identity.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if !canReschedule {
		return nil, identity.ErrConflict
	}
	return s.calendar.OpenSlots(ctx, doctor, code, from, to)
}

func (s *Checkout) markNoShow(ctx context.Context, tx *sql.Tx, current claim, cmd appointmentCommand) (AppointmentResult, string, error) {
	if cmd.Slot != nil || cmd.Reason != "" {
		return AppointmentResult{}, "", identity.ErrInvalid
	}
	if current.status != calendar.Confirmed {
		return AppointmentResult{}, "", identity.ErrConflict
	}
	if err := s.calendar.Transition(ctx, tx, current.id, current.doctor, calendar.Confirmed, calendar.NoShow); err != nil {
		return AppointmentResult{}, "", err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE appointment_changes SET status='cancelled',reason='no_show',version=version+1
		WHERE appointment_id=$1 AND status IN ('pending_review','needs_alternative')`, current.id); err != nil {
		return AppointmentResult{}, "", err
	}
	if err := bumpAppointment(ctx, tx, current.id); err != nil {
		return AppointmentResult{}, "", err
	}
	var followUp string
	err := tx.QueryRowContext(ctx, `INSERT INTO appointment_no_show_followups(appointment_id) VALUES($1) RETURNING id`,
		current.id).Scan(&followUp)
	return AppointmentResult{followUp, "no_show", 1}, string(current.status), err
}

func (s *Checkout) resolveNoShow(ctx context.Context, tx *sql.Tx, cmd appointmentCommand, owner string) (AppointmentResult, string, error) {
	if cmd.Reason != "" || cmd.realm == "patient" && cmd.Action != "reschedule" {
		return AppointmentResult{}, "", identity.ErrInvalid
	}
	var doctor, code, before, payment string
	var version int64
	var canReschedule bool
	err := tx.QueryRowContext(ctx, `SELECT c.doctor_id,c.service_code,n.status,n.version,
		COALESCE(deposit.payment_attempt_id::text,''),`+noShowCanReschedule+noShowRows+`
		WHERE n.id=$1 AND a.patient_id=$2 AND c.status='no_show' FOR UPDATE OF n`, cmd.id, owner).
		Scan(&doctor, &code, &before, &version, &payment, &canReschedule)
	if errors.Is(err, sql.ErrNoRows) {
		return AppointmentResult{}, "", identity.ErrNotFound
	}
	if err != nil {
		return AppointmentResult{}, "", err
	}
	if version != cmd.Version {
		return AppointmentResult{}, "", identity.ErrStaleVersion
	}
	if before != "pending" && before != "reschedule_open" || cmd.realm == "patient" && before == "pending" && payment == "" {
		return AppointmentResult{}, "", identity.ErrConflict
	}
	var replacement, refund, status string
	switch {
	case cmd.Action == "offer_reschedule" && cmd.Slot == nil && before == "pending":
		if !canReschedule {
			return AppointmentResult{}, "", identity.ErrConflict
		}
		status = "reschedule_open"
	case cmd.Action == "reschedule" && cmd.Slot != nil:
		if !canReschedule {
			return AppointmentResult{}, "", identity.ErrConflict
		}
		if err := tx.QueryRowContext(ctx, `SELECT gen_random_uuid()`).Scan(&replacement); err != nil {
			return AppointmentResult{}, "", err
		}
		if _, err := s.calendar.Allocate(ctx, tx, replacement, doctor, code, *cmd.Slot, calendar.Confirmed, nil); err != nil {
			return AppointmentResult{}, "", err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO appointments(id,patient_id,source)
			VALUES($1,$2,'no_show_replacement')`, replacement, owner); err != nil {
			return AppointmentResult{}, "", err
		}
		status = "rescheduled"
	case cmd.Action == "refund" && cmd.Slot == nil && payment != "":
		err := tx.QueryRowContext(ctx, `INSERT INTO refund_requests(payment_attempt_id,reason)
			VALUES($1,'no_show')
			ON CONFLICT(payment_attempt_id) DO UPDATE SET reason='no_show',review_status='pending_review',
				decision_reason=NULL,original_starts_at=NULL,replacement_change_id=NULL,
				review_version=refund_requests.review_version+1
			WHERE refund_requests.review_status='rejected'
				AND refund_requests.decision_reason='patient_will_attend'
				AND refund_requests.approved_at IS NULL
				AND refund_requests.refunded_at IS NULL
			RETURNING id`, payment).Scan(&refund)
		if errors.Is(err, sql.ErrNoRows) {
			return AppointmentResult{}, "", identity.ErrConflict
		}
		if err != nil {
			return AppointmentResult{}, "", err
		}
		status = "refund_requested"
	default:
		return AppointmentResult{}, "", identity.ErrInvalid
	}
	_, err = tx.ExecContext(ctx, `UPDATE appointment_no_show_followups SET status=$2,version=version+1,
		replacement_id=NULLIF($3,'')::uuid,refund_id=NULLIF($4,'')::uuid WHERE id=$1`,
		cmd.id, status, replacement, refund)
	return AppointmentResult{cmd.id, status, version + 1}, before, err
}
