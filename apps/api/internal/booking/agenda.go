package booking

import (
	"context"
	"time"

	"bita.invalid/clinic/api/internal/calendar"
	"bita.invalid/clinic/api/internal/identity"
)

type AgendaVisit struct {
	ID          string               `json:"id"`
	StartsAt    time.Time            `json:"starts_at"`
	Status      calendar.ClaimStatus `json:"status"`
	PatientName string               `json:"patient_name"`
}

type StaffAgenda struct {
	Today        []AgendaVisit `json:"today"`
	Upcoming     []AgendaVisit `json:"upcoming"`
	ActionsToday int           `json:"actions_today"`
}

func (s *Checkout) StaffAgenda(ctx context.Context, session string) (StaffAgenda, error) {
	if _, err := s.identity.AuthorizeStaff(ctx, session, identity.AppointmentManage); err != nil {
		return StaffAgenda{}, err
	}
	var today, tomorrow time.Time
	err := s.db.QueryRowContext(ctx, `SELECT date_trunc('day',now(),'Asia/Tehran'),
		((now() AT TIME ZONE 'Asia/Tehran')::date + 1)::timestamp AT TIME ZONE 'Asia/Tehran'`).
		Scan(&today, &tomorrow)
	if err != nil {
		return StaffAgenda{}, err
	}
	result := StaffAgenda{Today: []AgendaVisit{}, Upcoming: []AgendaVisit{}}
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM appointment_operations
		WHERE actor_realm='staff' AND occurred_at >= $1 AND occurred_at < $2`, today, tomorrow).
		Scan(&result.ActionsToday); err != nil {
		return StaffAgenda{}, err
	}
	const entries = `SELECT a.id,c.starts_at,c.status,concat_ws(' ',p.first_name,p.last_name) AS patient_name` +
		appointmentRows
	rows, err := s.db.QueryContext(ctx, `(`+entries+`
		WHERE c.starts_at >= $1 AND c.starts_at < $2)
		UNION ALL (`+entries+`
		WHERE c.starts_at >= $2 AND c.status IN ('confirmed','pending_review')
		ORDER BY c.starts_at,a.id LIMIT 8)
		ORDER BY starts_at,id`, today, tomorrow)
	if err != nil {
		return StaffAgenda{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var visit AgendaVisit
		if err := rows.Scan(&visit.ID, &visit.StartsAt, &visit.Status, &visit.PatientName); err != nil {
			return StaffAgenda{}, err
		}
		if visit.StartsAt.Before(tomorrow) {
			result.Today = append(result.Today, visit)
		} else {
			result.Upcoming = append(result.Upcoming, visit)
		}
	}
	return result, rows.Err()
}
