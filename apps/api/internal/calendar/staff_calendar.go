package calendar

import (
	"context"
	"strings"
	"unicode/utf8"

	"bita.invalid/clinic/api/internal/identity"
)

type CalendarEntry struct {
	ID          string      `json:"id"`
	DoctorID    string      `json:"doctor_id"`
	Status      ClaimStatus `json:"status"`
	PatientName string      `json:"patient_name,omitempty"`
	Slot
}

type CalendarPage struct {
	Items     []CalendarEntry `json:"items"`
	NextAfter string          `json:"next_after,omitempty"`
}

func (s *Service) StaffCalendarDetails(ctx context.Context, session, from, to, search, status, after string) (CalendarPage, error) {
	if err := s.authorizeStaffCalendar(ctx, session); err != nil {
		return CalendarPage{}, err
	}
	start, end, err := s.dateRange(from, to, 42)
	if err != nil {
		return CalendarPage{}, err
	}
	search = strings.TrimSpace(search)
	if utf8.RuneCountInString(search) > 120 || strings.ContainsRune(search, 0) ||
		(status != "" && status != string(Confirmed) && status != string(PendingReview) && status != string(NoShow)) ||
		(after != "" && !identity.ValidID(after)) {
		return CalendarPage{}, identity.ErrInvalid
	}
	const pageSize = 30
	rows, err := s.db.QueryContext(ctx, `SELECT c.id,c.doctor_id,c.status,c.starts_at,c.ends_at,
		concat_ws(' ',u.first_name,u.last_name) AS patient_name
		FROM calendar_claims c
		LEFT JOIN appointments a ON a.id=c.id
		LEFT JOIN appointment_requests r ON r.id=c.id
		LEFT JOIN booking_attempts b ON b.id=r.booking_attempt_id
		LEFT JOIN patients u ON u.id=COALESCE(a.patient_id,b.patient_id)
		WHERE c.status IN ('pending_review','confirmed','no_show')
		AND c.starts_at >= $1 AND c.starts_at < $2
		AND (c.expires_at IS NULL OR c.expires_at > statement_timestamp())
		AND ($3='' OR position(lower($3) in lower(concat_ws(' ',u.first_name,u.last_name)))>0)
		AND ($4='' OR c.status=$4)
		AND ($5='' OR (c.starts_at,c.id) > (SELECT x.starts_at,x.id FROM calendar_claims x
			WHERE x.id=NULLIF($5,'')::uuid AND x.starts_at >= $1 AND x.starts_at < $2))
		ORDER BY c.starts_at,c.id LIMIT $6`, start, end, search, status, after, pageSize+1)
	if err != nil {
		return CalendarPage{}, err
	}
	defer rows.Close()
	page := CalendarPage{Items: []CalendarEntry{}}
	for rows.Next() {
		var item CalendarEntry
		if err := rows.Scan(&item.ID, &item.DoctorID, &item.Status, &item.StartsAt, &item.EndsAt, &item.PatientName); err != nil {
			return CalendarPage{}, err
		}
		if len(page.Items) == pageSize {
			page.NextAfter = page.Items[pageSize-1].ID
			break
		}
		item.StartsAt = item.StartsAt.In(s.location)
		item.EndsAt = item.EndsAt.In(s.location)
		page.Items = append(page.Items, item)
	}
	return page, rows.Err()
}

func (s *Service) StaffCalendar(ctx context.Context, session, from, to string) ([]CalendarEntry, error) {
	if err := s.authorizeStaffCalendar(ctx, session); err != nil {
		return nil, err
	}
	start, end, err := s.dateRange(from, to, 42)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,doctor_id,status,starts_at,ends_at FROM calendar_claims
		WHERE status IN ('pending_review','confirmed') AND starts_at >= $1 AND starts_at < $2
		AND (expires_at IS NULL OR expires_at > statement_timestamp())
		ORDER BY starts_at,id`, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []CalendarEntry{}
	for rows.Next() {
		var item CalendarEntry
		if err := rows.Scan(&item.ID, &item.DoctorID, &item.Status, &item.StartsAt, &item.EndsAt); err != nil {
			return nil, err
		}
		item.StartsAt = item.StartsAt.In(s.location)
		item.EndsAt = item.EndsAt.In(s.location)
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Service) StaffAvailability(ctx context.Context, session, doctorID, from, to string) ([]Slot, error) {
	if err := s.authorizeStaffCalendar(ctx, session); err != nil {
		return nil, err
	}
	return s.OpenSlots(ctx, doctorID, "in_person_visit", from, to)
}

func (s *Service) authorizeStaffCalendar(ctx context.Context, session string) error {
	actor, err := s.identity.StaffSession(ctx, session)
	if err != nil {
		return err
	}
	switch actor.Role {
	case identity.Doctor, identity.Assistant, identity.Secretary:
		return nil
	default:
		return identity.ErrForbidden
	}
}
