package booking

import (
	"context"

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
		if err := rows.Scan(&item.ID, &item.Status, &item.doctorID, &item.Doctor, &item.StartsAt,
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
}

func (s *Checkout) StaffRequests(ctx context.Context, session string) ([]ReviewRequest, error) {
	actor, err := s.identity.StaffSession(ctx, session)
	if err != nil {
		return nil, err
	}
	// The three scheduling roles share the booking queue under OD-26.
	if !actor.Allows(identity.VisitMark) && !actor.Allows(identity.RequestManage) {
		return nil, identity.ErrForbidden
	}
	rows, err := s.db.QueryContext(ctx, `SELECT r.id,d.username,c.starts_at,b.deposit_toman,
		concat_ws(' ',p.first_name,p.last_name) FROM appointment_requests r
		JOIN booking_attempts b ON b.id=r.booking_attempt_id JOIN patients p ON p.id=b.patient_id
		JOIN calendar_claims c ON c.id=r.id JOIN staff_accounts d ON d.id=c.doctor_id
		WHERE c.status='pending_review' AND (c.expires_at IS NULL OR c.expires_at > clock_timestamp())
		ORDER BY c.starts_at,r.id LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []ReviewRequest{}
	for rows.Next() {
		var item ReviewRequest
		if err := rows.Scan(&item.ID, &item.Doctor, &item.StartsAt, &item.DepositToman, &item.PatientName); err != nil {
			return nil, err
		}
		item.Status = "pending_review"
		items = append(items, item)
	}
	return items, rows.Err()
}
