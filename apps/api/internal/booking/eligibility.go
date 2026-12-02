package booking

import (
	"context"
	"database/sql"
	"errors"

	"bita.invalid/clinic/api/internal/calendar"
	"bita.invalid/clinic/api/internal/identity"
)

const serviceCode = "in_person_visit"

type Service struct {
	db       *sql.DB
	identity *identity.Service
	calendar *calendar.Service
}

func New(db *sql.DB, accounts *identity.Service, schedule *calendar.Service) *Service {
	return &Service{db: db, identity: accounts, calendar: schedule}
}

type Eligibility struct {
	ID             string `json:"id"`
	ConversationID string `json:"conversation_id"`
	Title          string `json:"title,omitempty"`
}

type VisitInput struct {
	DoctorID string `json:"doctor_id"`
	Version  int64  `json:"version"`
}

type Doctor struct {
	ID       string `json:"id"`
	Username string `json:"username"`
}

type VisitOptions struct {
	Marked  bool     `json:"marked"`
	Doctors []Doctor `json:"doctors"`
}

func (s *Service) Options(ctx context.Context, session, conversation string) (VisitOptions, error) {
	if _, err := s.identity.AuthorizeStaff(ctx, session, identity.VisitMark); err != nil {
		return VisitOptions{}, err
	}
	if !identity.ValidID(conversation) {
		return VisitOptions{}, identity.ErrNotFound
	}
	options := VisitOptions{Doctors: []Doctor{}}
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM visit_eligibilities WHERE conversation_id=c.id)
		FROM conversations c WHERE c.id=$1`, conversation).Scan(&options.Marked)
	if errors.Is(err, sql.ErrNoRows) {
		return VisitOptions{}, identity.ErrNotFound
	}
	if err != nil || options.Marked {
		return options, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,username FROM staff_accounts WHERE role='doctor' AND enabled ORDER BY username`)
	if err != nil {
		return VisitOptions{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var doctor Doctor
		if err := rows.Scan(&doctor.ID, &doctor.Username); err != nil {
			return VisitOptions{}, err
		}
		options.Doctors = append(options.Doctors, doctor)
	}
	return options, rows.Err()
}

func (s *Service) Mark(ctx context.Context, session, conversation, key string, input VisitInput) (Eligibility, error) {
	if !identity.ValidID(conversation) {
		return Eligibility{}, identity.ErrNotFound
	}
	if !identity.ValidID(input.DoctorID) || input.Version < 1 {
		return Eligibility{}, identity.ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Eligibility{}, err
	}
	defer tx.Rollback()
	actor, err := s.identity.LockStaffSession(ctx, tx, session, identity.VisitMark)
	if err != nil {
		return Eligibility{}, err
	}
	var patient string
	var blocked bool
	err = tx.QueryRowContext(ctx, `SELECT p.id,p.blocked FROM patients p
		JOIN conversations c ON c.patient_id=p.id WHERE c.id=$1 FOR UPDATE OF p`, conversation).Scan(&patient, &blocked)
	if errors.Is(err, sql.ErrNoRows) {
		return Eligibility{}, identity.ErrNotFound
	}
	if err != nil {
		return Eligibility{}, err
	}

	var saved Eligibility
	var doctor string
	var version int64
	err = tx.QueryRowContext(ctx, `SELECT id,conversation_id,doctor_id,expected_version FROM visit_eligibilities
		WHERE actor_id=$1 AND request_key=$2`, actor.ID, key).Scan(&saved.ID, &saved.ConversationID, &doctor, &version)
	if err == nil {
		if saved.ConversationID != conversation || doctor != input.DoctorID || version != input.Version {
			return Eligibility{}, identity.ErrConflict
		}
		return saved, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Eligibility{}, err
	}
	if blocked {
		return Eligibility{}, identity.ErrAccountBlocked
	}

	if err := tx.QueryRowContext(ctx, `SELECT version FROM conversations WHERE id=$1 FOR UPDATE`, conversation).
		Scan(&version); err != nil {
		return Eligibility{}, err
	}
	if version != input.Version {
		return Eligibility{}, identity.ErrStaleVersion
	}
	var activeDoctor string
	err = tx.QueryRowContext(ctx, `SELECT id FROM staff_accounts WHERE id=$1 AND role='doctor' AND enabled FOR SHARE`,
		input.DoctorID).Scan(&activeDoctor)
	if errors.Is(err, sql.ErrNoRows) {
		return Eligibility{}, identity.ErrInvalid
	}
	if err != nil {
		return Eligibility{}, err
	}

	saved.ConversationID = conversation
	err = tx.QueryRowContext(ctx, `INSERT INTO visit_eligibilities
		(conversation_id,patient_id,doctor_id,actor_id,actor_role,request_key,expected_version)
		VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING RETURNING id`,
		conversation, patient, activeDoctor, actor.ID, actor.Role, key, version).Scan(&saved.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return Eligibility{}, identity.ErrConflict
	}
	if err != nil {
		return Eligibility{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO patient_staff_activity(patient_id,actor_id,actor_role,section,action)
		VALUES($1,$2,$3,'conversation','visit_required_marked')`, patient, actor.ID, actor.Role); err != nil {
		return Eligibility{}, err
	}
	if err := tx.QueryRowContext(ctx, `UPDATE conversations SET version=version+1,updated_at=clock_timestamp()
		WHERE id=$1 RETURNING version`, conversation).Scan(&version); err != nil {
		return Eligibility{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO outbox_events(dedupe_key,kind,payload)
		VALUES('conversation.changed:'||$1::text||':'||$2::bigint,'conversation.changed',
		jsonb_build_object('conversation_id',$1::uuid,'version',$2::bigint))`, conversation, version); err != nil {
		return Eligibility{}, err
	}
	return saved, tx.Commit()
}

func (s *Service) PatientList(ctx context.Context, session string) ([]Eligibility, error) {
	patient, err := s.patient(ctx, session)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT e.id,e.conversation_id,c.title FROM visit_eligibilities e
		JOIN conversations c ON c.id=e.conversation_id
		JOIN staff_accounts a ON a.id=e.doctor_id WHERE e.patient_id=$1 AND a.enabled AND a.role='doctor'
		ORDER BY e.occurred_at DESC,e.id`, patient.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Eligibility{}
	for rows.Next() {
		var entry Eligibility
		if err := rows.Scan(&entry.ID, &entry.ConversationID, &entry.Title); err != nil {
			return nil, err
		}
		items = append(items, entry)
	}
	return items, rows.Err()
}

func (s *Service) PatientSlots(ctx context.Context, session, eligibility, from, to string) ([]calendar.Slot, error) {
	patient, err := s.patient(ctx, session)
	if err != nil {
		return nil, err
	}
	doctor, err := s.eligibleDoctor(ctx, s.db, patient.ID, eligibility)
	if err != nil {
		return nil, err
	}
	return s.calendar.OpenSlots(ctx, doctor, serviceCode, from, to)
}

func (s *Service) patient(ctx context.Context, session string) (identity.Patient, error) {
	patient, err := s.identity.PatientSession(ctx, session)
	if err != nil {
		return identity.Patient{}, err
	}
	return patient, patient.Authorize(patient.ID, identity.BookingCreate)
}

type rowQueryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s *Service) eligibleDoctor(ctx context.Context, db rowQueryer, patient, eligibility string) (string, error) {
	if !identity.ValidID(eligibility) {
		return "", identity.ErrNotFound
	}
	var doctor string
	err := db.QueryRowContext(ctx, `SELECT doctor_id FROM visit_eligibilities
		WHERE id=$1 AND patient_id=$2`, eligibility, patient).Scan(&doctor)
	if errors.Is(err, sql.ErrNoRows) {
		return "", identity.ErrNotFound
	}
	return doctor, err
}
