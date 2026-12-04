package booking

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"bita.invalid/clinic/api/internal/calendar"
	"bita.invalid/clinic/api/internal/identity"
)

type Appointment struct {
	ID            string               `json:"id"`
	Doctor        string               `json:"doctor,omitempty"`
	StartsAt      time.Time            `json:"starts_at"`
	Status        calendar.ClaimStatus `json:"status"`
	Version       int64                `json:"version"`
	Source        string               `json:"source"`
	PatientName   string               `json:"patient_name,omitempty"`
	DoctorID      string               `json:"doctor_id,omitempty"`
	ActiveChange  string               `json:"active_change,omitempty"`
	CanMarkNoShow bool                 `json:"can_mark_no_show,omitempty"`
	NoShowOrigin  string               `json:"no_show_appointment_id,omitempty"`
	DepositID     string               `json:"deposit_payment_attempt_id,omitempty"`
	TransferredAt *time.Time           `json:"deposit_transferred_at,omitempty"`
}

type AppointmentChange struct {
	ID             string     `json:"id"`
	AppointmentID  string     `json:"appointment_id"`
	Kind           string     `json:"type"`
	Status         string     `json:"status"`
	Version        int64      `json:"version"`
	PreviousStart  time.Time  `json:"previous_start"`
	RequestedStart *time.Time `json:"requested_start,omitempty"`
	Reason         string     `json:"reason,omitempty"`
	PatientName    string     `json:"patient_name,omitempty"`
	HandledBy      string     `json:"handled_by,omitempty"`
}

type NextVisit struct {
	StartsAt time.Time `json:"starts_at"`
	Doctor   string    `json:"doctor,omitempty"`
}

func (s *Checkout) PatientNextVisit(ctx context.Context, session string) (*NextVisit, error) {
	patient, err := s.identity.PatientSession(ctx, session)
	if err != nil {
		return nil, err
	}
	var next NextVisit
	err = s.db.QueryRowContext(ctx, `SELECT c.starts_at,COALESCE(d.doctor_display_name,'')`+appointmentRows+`
		WHERE a.patient_id=$1 AND c.status='confirmed' AND c.starts_at>=statement_timestamp()
		ORDER BY c.starts_at,a.id LIMIT 1`, patient.ID).Scan(&next.StartsAt, &next.Doctor)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &next, err
}

const appointmentRows = ` FROM appointments a JOIN calendar_claims c ON c.id=a.id
	JOIN staff_accounts d ON d.id=c.doctor_id JOIN patients p ON p.id=a.patient_id`

const changeFields = `x.id,x.appointment_id,x.kind,x.status,x.version,x.previous_start,x.requested_start,COALESCE(x.reason,'')`

func (s *Checkout) appointmentsViewer(ctx context.Context, realm, session string) (string, error) {
	if realm == "staff" {
		_, err := s.identity.AuthorizeStaff(ctx, session, identity.AppointmentManage)
		return "", err
	}
	patient, err := s.identity.PatientSession(ctx, session)
	return patient.ID, err
}

func (s *Checkout) Appointments(ctx context.Context, realm, session string) ([]Appointment, error) {
	return s.readAppointments(ctx, realm, session, "")
}

func (s *Checkout) Appointment(ctx context.Context, realm, session, id string) (Appointment, error) {
	if !identity.ValidID(id) {
		return Appointment{}, identity.ErrNotFound
	}
	items, err := s.readAppointments(ctx, realm, session, id)
	if err != nil {
		return Appointment{}, err
	}
	if len(items) == 0 {
		return Appointment{}, identity.ErrNotFound
	}
	return items[0], nil
}

const appointmentViewsSQL = `SELECT a.id,COALESCE(d.doctor_display_name,''),c.starts_at,c.status,a.version,a.source,
		CASE WHEN $1='' THEN concat_ws(' ',p.first_name,p.last_name) ELSE '' END,
		CASE WHEN $1='' THEN d.id::text ELSE '' END,
		COALESCE((SELECT x.status FROM appointment_changes x WHERE x.appointment_id=a.id
			AND x.status IN ('pending_review','needs_alternative')),''),
		($1='' AND c.status='confirmed' AND c.starts_at<=statement_timestamp()),
		COALESCE(n.appointment_id::text,''),COALESCE(t.payment_attempt_id::text,''),op.occurred_at` + appointmentRows + `
		LEFT JOIN appointment_no_show_followups n ON n.replacement_id=a.id
		LEFT JOIN no_show_deposit_transfers t ON t.replacement_id=a.id` + depositTransferOperation

func (s *Checkout) readAppointments(ctx context.Context, realm, session, id string) ([]Appointment, error) {
	owner, err := s.appointmentsViewer(ctx, realm, session)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, appointmentViewsSQL+`
		WHERE ($1='' OR a.patient_id=NULLIF($1,'')::uuid) AND ($2='' OR a.id=NULLIF($2,'')::uuid)
		ORDER BY (c.status NOT IN ('confirmed','pending_review')),c.starts_at DESC,a.id LIMIT 100`, owner, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Appointment{}
	for rows.Next() {
		item, err := scanAppointment(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func scanAppointment(rows *sql.Rows) (Appointment, error) {
	var item Appointment
	err := rows.Scan(&item.ID, &item.Doctor, &item.StartsAt, &item.Status, &item.Version, &item.Source,
		&item.PatientName, &item.DoctorID, &item.ActiveChange, &item.CanMarkNoShow,
		&item.NoShowOrigin, &item.DepositID, &item.TransferredAt)
	return item, err
}

const appointmentChangesSQL = `SELECT ` + changeFields + `,
		CASE WHEN $1='' THEN concat_ws(' ',p.first_name,p.last_name) ELSE '' END,
		CASE WHEN $1='' THEN COALESCE((
			SELECT COALESCE(actor.doctor_display_name,actor.username)
			FROM appointment_operations o JOIN staff_accounts actor ON actor.id=o.actor_id
			WHERE o.actor_realm='staff' AND ((o.target_type='change' AND o.target_id=x.id)
				OR (o.target_type='appointment' AND o.target_id=a.id AND o.result->>'id'=x.id::text))
			ORDER BY o.occurred_at DESC LIMIT 1
		),'') ELSE '' END
		FROM appointment_changes x JOIN appointments a ON a.id=x.appointment_id JOIN patients p ON p.id=a.patient_id
		WHERE ($1='' OR a.patient_id=NULLIF($1,'')::uuid)`

func (s *Checkout) AppointmentChanges(ctx context.Context, realm, session string) ([]AppointmentChange, error) {
	owner, err := s.appointmentsViewer(ctx, realm, session)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, appointmentChangesSQL+`
		ORDER BY (x.status NOT IN ('pending_review','needs_alternative')),x.created_at DESC,x.id LIMIT 100`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []AppointmentChange{}
	for rows.Next() {
		item, err := scanAppointmentChange(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func scanAppointmentChange(rows *sql.Rows) (AppointmentChange, error) {
	var item AppointmentChange
	err := rows.Scan(&item.ID, &item.AppointmentID, &item.Kind, &item.Status, &item.Version,
		&item.PreviousStart, &item.RequestedStart, &item.Reason, &item.PatientName, &item.HandledBy)
	return item, err
}

func (s *Checkout) AppointmentSlots(ctx context.Context, realm, session, id, from, to string) ([]calendar.Slot, error) {
	if !identity.ValidID(id) {
		return nil, identity.ErrNotFound
	}
	owner, err := s.appointmentsViewer(ctx, realm, session)
	if err != nil {
		return nil, err
	}
	var doctor string
	var blocked bool
	err = s.db.QueryRowContext(ctx, `SELECT c.doctor_id,p.blocked`+appointmentRows+`
		WHERE a.id=$1 AND ($2='' OR a.patient_id=NULLIF($2,'')::uuid)
		AND c.status IN ('confirmed','pending_review')`, id, owner).Scan(&doctor, &blocked)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, identity.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if owner != "" && blocked {
		return nil, identity.ErrAccountBlocked
	}
	return s.calendar.OpenSlots(ctx, doctor, serviceCode, from, to)
}

type ManualDoctor struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
}

func (s *Checkout) AppointmentDoctors(ctx context.Context, session string) ([]ManualDoctor, error) {
	if _, err := s.identity.AuthorizeStaff(ctx, session, identity.RequestManage); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,COALESCE(doctor_display_name,username)
		FROM staff_accounts WHERE enabled AND role='doctor' ORDER BY 2,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []ManualDoctor{}
	for rows.Next() {
		var doctor ManualDoctor
		if err := rows.Scan(&doctor.ID, &doctor.DisplayName); err != nil {
			return nil, err
		}
		items = append(items, doctor)
	}
	return items, rows.Err()
}

func (s *Checkout) AppointmentAvailability(ctx context.Context, session, doctor, from, to string) ([]calendar.Slot, error) {
	if _, err := s.identity.AuthorizeStaff(ctx, session, identity.AppointmentManage); err != nil {
		return nil, err
	}
	return s.calendar.OpenSlots(ctx, doctor, serviceCode, from, to)
}
