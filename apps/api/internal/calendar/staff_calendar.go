package calendar

import (
	"context"

	"bita.invalid/clinic/api/internal/identity"
)

type CalendarEntry struct {
	ID       string      `json:"id"`
	DoctorID string      `json:"doctor_id"`
	Status   ClaimStatus `json:"status"`
	Slot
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
