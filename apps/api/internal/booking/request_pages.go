package booking

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"bita.invalid/clinic/api/internal/identity"
)

type RequestFilters struct {
	From, Through, Status, Cursor, Search string
	Limit                                 int
}

type RequestPage[T any] struct {
	Items      []T    `json:"items"`
	NextCursor string `json:"next_cursor,omitempty"`
}

var bookingStatuses = []string{"payment_hold", "pending_review", "confirmed", "rejected", "cancelled", "expired", "no_show"}

func (filter *RequestFilters) validate(statuses []string) (*time.Time, *time.Time, error) {
	if filter.Limit == 0 {
		filter.Limit = 25
	}
	filter.Search = strings.TrimSpace(filter.Search)
	if filter.Limit < 1 || filter.Limit > 50 || (filter.Status != "" && !slices.Contains(statuses, filter.Status)) ||
		(filter.Cursor != "" && !identity.ValidID(filter.Cursor)) ||
		utf8.RuneCountInString(filter.Search) > 120 || strings.ContainsRune(filter.Search, 0) {
		return nil, nil, identity.ErrInvalid
	}
	location, err := time.LoadLocation("Asia/Tehran")
	if err != nil {
		return nil, nil, err
	}
	var start, end *time.Time
	if filter.From != "" {
		value, err := time.ParseInLocation(time.DateOnly, filter.From, location)
		if err != nil {
			return nil, nil, identity.ErrInvalid
		}
		start = &value
	}
	if filter.Through != "" {
		value, err := time.ParseInLocation(time.DateOnly, filter.Through, location)
		if err != nil {
			return nil, nil, identity.ErrInvalid
		}
		value = value.AddDate(0, 0, 1)
		end = &value
	}
	if start != nil && end != nil && !start.Before(*end) {
		return nil, nil, identity.ErrInvalid
	}
	return start, end, nil
}

func scanRequestPage[T any](rows *sql.Rows, limit int, scan func(*sql.Rows) (T, string, error)) (RequestPage[T], error) {
	defer rows.Close()
	page := RequestPage[T]{Items: []T{}}
	var cursor string
	for rows.Next() {
		item, id, err := scan(rows)
		if err != nil {
			return RequestPage[T]{}, err
		}
		if len(page.Items) == limit {
			page.NextCursor = cursor
			break
		}
		cursor = id
		page.Items = append(page.Items, item)
	}
	return page, rows.Err()
}

func (s *Checkout) PatientRequestHistory(ctx context.Context, session string, filter RequestFilters) (RequestPage[Request], error) {
	patient, err := s.identity.PatientSession(ctx, session)
	if err != nil {
		return RequestPage[Request]{}, err
	}
	start, end, err := filter.validate(bookingStatuses)
	if err != nil {
		return RequestPage[Request]{}, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT record.* FROM (`+readRequestSQL+`
		WHERE b.patient_id=$1 AND ($2::timestamptz IS NULL OR c.starts_at >= $2)
		AND ($3::timestamptz IS NULL OR c.starts_at < $3)
		AND ($4='' OR (r.created_at,r.id)<(SELECT previous.created_at,previous.id
			FROM appointment_requests previous JOIN booking_attempts attempt ON attempt.id=previous.booking_attempt_id
			WHERE previous.id=NULLIF($4,'')::uuid AND attempt.patient_id=$1))
		) record(id,status,version,reason,doctor_id,doctor,starts_at,deposit,hold)
		JOIN appointment_requests r ON r.id=record.id WHERE ($5='' OR record.status=$5)
		ORDER BY r.created_at DESC,r.id DESC LIMIT $6`, patient.ID, start, end, filter.Cursor, filter.Status, filter.Limit+1)
	if err != nil {
		return RequestPage[Request]{}, err
	}
	return scanRequestPage(rows, filter.Limit, func(rows *sql.Rows) (Request, string, error) {
		var item checkoutRequest
		err := rows.Scan(&item.ID, &item.Status, &item.Version, &item.DecisionReason, &item.doctorID, &item.Doctor,
			&item.StartsAt, &item.DepositToman, &item.HoldUntil)
		return item.Request, item.ID, err
	})
}

func (s *Checkout) StaffRequestQueue(ctx context.Context, session string, filter RequestFilters) (RequestPage[ReviewRequest], error) {
	if _, err := s.identity.AuthorizeStaff(ctx, session, identity.AppointmentManage); err != nil {
		return RequestPage[ReviewRequest]{}, err
	}
	start, end, err := filter.validate([]string{"pending_review"})
	if err != nil {
		return RequestPage[ReviewRequest]{}, err
	}
	rows, err := s.db.QueryContext(ctx, staffRequestsSQL+`
		AND ($1::timestamptz IS NULL OR c.starts_at >= $1)
		AND ($2::timestamptz IS NULL OR c.starts_at < $2)
		AND ($3='' OR position(lower($3) in lower(concat_ws(' ',p.first_name,p.last_name)))>0)
		AND ($4='' OR (c.starts_at,r.id)>(SELECT x.starts_at,x.id FROM calendar_claims x
			WHERE x.id=NULLIF($4,'')::uuid))
		ORDER BY c.starts_at,r.id LIMIT $5`, start, end, filter.Search, filter.Cursor, filter.Limit+1)
	if err != nil {
		return RequestPage[ReviewRequest]{}, err
	}
	return scanRequestPage(rows, filter.Limit, func(rows *sql.Rows) (ReviewRequest, string, error) {
		item, err := scanStaffRequest(rows)
		return item, item.ID, err
	})
}

func (s *Checkout) StaffPatientBookingHistory(ctx context.Context, session, patientID string, filter RequestFilters) (RequestPage[BookingRecord], error) {
	actor, err := s.identity.AuthorizeStaff(ctx, session, identity.AppointmentManage)
	if err != nil {
		return RequestPage[BookingRecord]{}, err
	}
	if !identity.ValidID(patientID) {
		return RequestPage[BookingRecord]{}, identity.ErrNotFound
	}
	start, end, err := filter.validate(bookingStatuses)
	if err != nil {
		return RequestPage[BookingRecord]{}, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT record.* FROM (`+patientBookingRecordSQL+`
		AND ($3::timestamptz IS NULL OR c.starts_at >= $3)
		AND ($4::timestamptz IS NULL OR c.starts_at < $4)
		AND ($5='' OR (r.created_at,r.id)<(SELECT previous.created_at,previous.id
			FROM appointment_requests previous JOIN booking_attempts attempt ON attempt.id=previous.booking_attempt_id
			WHERE previous.id=NULLIF($5,'')::uuid AND attempt.patient_id=$1))
		) record(id,status,doctor,starts_at,deposit,conversation_id)
		JOIN appointment_requests r ON r.id=record.id WHERE ($6='' OR record.status=$6)
		ORDER BY r.created_at DESC,r.id DESC LIMIT $7`, patientID, actor.Allows(identity.ConversationRead),
		start, end, filter.Cursor, filter.Status, filter.Limit+1)
	if err != nil {
		return RequestPage[BookingRecord]{}, err
	}
	return scanRequestPage(rows, filter.Limit, func(rows *sql.Rows) (BookingRecord, string, error) {
		item, err := scanBookingRecord(rows)
		return item, item.ID, err
	})
}

func (s *Checkout) AppointmentChangeHistory(ctx context.Context, realm, session string, filter RequestFilters) (RequestPage[AppointmentChange], error) {
	owner, err := s.appointmentsViewer(ctx, realm, session)
	if err != nil {
		return RequestPage[AppointmentChange]{}, err
	}
	start, end, err := filter.validate([]string{"pending_review", "needs_alternative", "approved", "rejected", "cancelled"})
	if err != nil {
		return RequestPage[AppointmentChange]{}, err
	}
	rows, err := s.db.QueryContext(ctx, appointmentChangesSQL+`
		AND ($2::timestamptz IS NULL OR COALESCE(x.requested_start,x.previous_start) >= $2)
		AND ($3::timestamptz IS NULL OR COALESCE(x.requested_start,x.previous_start) < $3)
		AND ($4='' OR x.status=$4)
		AND ($5='' OR EXISTS (SELECT 1
			FROM appointment_changes previous JOIN appointments visit ON visit.id=previous.appointment_id
			WHERE previous.id=NULLIF($5,'')::uuid AND ($1='' OR visit.patient_id=NULLIF($1,'')::uuid)
			AND ((x.status NOT IN ('pending_review','needs_alternative')) > (previous.status NOT IN ('pending_review','needs_alternative'))
				OR (x.status NOT IN ('pending_review','needs_alternative')) = (previous.status NOT IN ('pending_review','needs_alternative'))
				AND (x.created_at,x.id)<(previous.created_at,previous.id))))
		ORDER BY (x.status NOT IN ('pending_review','needs_alternative')),x.created_at DESC,x.id DESC
		LIMIT $6`, owner, start, end, filter.Status, filter.Cursor, filter.Limit+1)
	if err != nil {
		return RequestPage[AppointmentChange]{}, err
	}
	return scanRequestPage(rows, filter.Limit, func(rows *sql.Rows) (AppointmentChange, string, error) {
		item, err := scanAppointmentChange(rows)
		return item, item.ID, err
	})
}

func (s *Checkout) AppointmentHistory(ctx context.Context, realm, session string, filter RequestFilters) (RequestPage[Appointment], error) {
	owner, err := s.appointmentsViewer(ctx, realm, session)
	if err != nil {
		return RequestPage[Appointment]{}, err
	}
	start, end, err := filter.validate([]string{"confirmed", "pending_review", "cancelled", "no_show"})
	if err != nil {
		return RequestPage[Appointment]{}, err
	}
	rows, err := s.db.QueryContext(ctx, appointmentViewsSQL+`
		WHERE ($1='' OR a.patient_id=NULLIF($1,'')::uuid)
		AND ($2::timestamptz IS NULL OR c.starts_at >= $2)
		AND ($3::timestamptz IS NULL OR c.starts_at < $3)
		AND ($4='' OR c.status=$4)
		AND ($5='' OR (c.starts_at,a.id)<(SELECT old.starts_at,previous.id
			FROM appointments previous JOIN calendar_claims old ON old.id=previous.id
			WHERE previous.id=NULLIF($5,'')::uuid AND ($1='' OR previous.patient_id=NULLIF($1,'')::uuid)))
		ORDER BY c.starts_at DESC,a.id DESC LIMIT $6`, owner, start, end, filter.Status, filter.Cursor, filter.Limit+1)
	if err != nil {
		return RequestPage[Appointment]{}, err
	}
	return scanRequestPage(rows, filter.Limit, func(rows *sql.Rows) (Appointment, string, error) {
		item, err := scanAppointment(rows)
		return item, item.ID, err
	})
}
