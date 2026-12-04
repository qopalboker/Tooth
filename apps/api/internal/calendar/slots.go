package calendar

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"bita.invalid/clinic/api/internal/identity"
)

type Slot struct {
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
}

func (s Slot) overlaps(other Slot) bool {
	return s.StartsAt.Before(other.EndsAt) && other.StartsAt.Before(s.EndsAt)
}

func (s *Service) dateRange(from, to string, maxDays int) (time.Time, time.Time, error) {
	start, err := time.ParseInLocation(time.DateOnly, from, s.location)
	if err != nil || start.Year() < 1 {
		return time.Time{}, time.Time{}, identity.ErrInvalid
	}
	end, err := time.ParseInLocation(time.DateOnly, to, s.location)
	if err != nil || !end.After(start) || end.After(start.AddDate(0, 0, maxDays)) {
		return time.Time{}, time.Time{}, identity.ErrInvalid
	}
	return start, end, nil
}

func (s *Service) duration(ctx context.Context, db queryRower, serviceCode string, schedule Schedule) (time.Duration, error) {
	var minutes int
	err := db.QueryRowContext(ctx, `SELECT duration_minutes FROM clinic_service_durations
		WHERE service_code=$1`, serviceCode).Scan(&minutes)
	if errors.Is(err, sql.ErrNoRows) {
		minutes, err = schedule.DefaultDurationMinutes, nil
	}
	return time.Duration(minutes) * time.Minute, err
}

// OpenSlots is internal to the booking flow. The caller must enforce visit
// eligibility, patient ownership and account status before exposing the result.
func (s *Service) OpenSlots(ctx context.Context, doctorID, serviceCode, from, to string) ([]Slot, error) {
	if !identity.ValidID(doctorID) {
		return nil, identity.ErrInvalid
	}
	start, end, err := s.dateRange(from, to, bookingHorizonDays+1)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var now time.Time
	err = tx.QueryRowContext(ctx, `SELECT transaction_timestamp() FROM staff_accounts
		WHERE id=$1 AND role='doctor' AND enabled`, doctorID).Scan(&now)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, identity.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	schedule, err := s.current(ctx, tx)
	if err != nil {
		return nil, err
	}
	duration, err := s.duration(ctx, tx, serviceCode, schedule)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT starts_at,ends_at FROM calendar_claims
		WHERE doctor_id=$1 AND status IN ('payment_hold','pending_review','confirmed')
		  AND (expires_at IS NULL OR expires_at>$2)
		  AND tstzrange(starts_at,ends_at,'[)') && tstzrange($3,$4,'[)')`, doctorID, now, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var busy []Slot
	for rows.Next() {
		var slot Slot
		if err := rows.Scan(&slot.StartsAt, &slot.EndsAt); err != nil {
			return nil, err
		}
		busy = append(busy, slot)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	local := now.In(s.location)
	firstDay := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, s.location)
	horizon := local.AddDate(0, 0, bookingHorizonDays)
	slots := []Slot{}
	if firstDay.After(start) {
		start = firstDay
	}
	for day := start; day.Before(end) && day.Before(horizon); day = day.AddDate(0, 0, 1) {
		for _, slot := range daySlots(schedule, day, duration) {
			if slot.StartsAt.After(local) && slot.StartsAt.Before(horizon) && !overlapsAny(slot, busy) {
				slots = append(slots, slot)
			}
		}
	}
	return slots, nil
}

func daySlots(schedule Schedule, day time.Time, duration time.Duration) []Slot {
	var slots []Slot
	interval := slotIntervalMinutes * time.Minute
	var windowStart, windowEnd time.Time
	appendSlots := func() {
		if windowStart.IsZero() {
			return
		}
		// Align the start grid to local clock hours, including on days with
		// exceptions or working periods that open between grid points.
		minute := windowStart.Minute() % slotIntervalMinutes
		first := windowStart.Add(time.Duration((slotIntervalMinutes-minute)%slotIntervalMinutes) * time.Minute)
		for start := first; !start.Add(duration).After(windowEnd); start = start.Add(interval) {
			slots = append(slots, Slot{StartsAt: start, EndsAt: start.Add(duration)})
		}
	}
	for _, window := range schedule.windows(day) {
		start, end := localClock(day, window.Start), localClock(day, window.End)
		if !start.Equal(windowEnd) {
			appendSlots()
			windowStart = start
		}
		windowEnd = end
	}
	appendSlots()
	return slots
}

func (s Schedule) windows(day time.Time) []Window {
	date := day.Format(time.DateOnly)
	for _, exception := range s.Exceptions {
		if exception.Date == date {
			return exception.Windows
		}
	}
	for _, rule := range s.Rules {
		if *rule.Weekday == int(day.Weekday()) {
			return rule.Windows
		}
	}
	return nil
}

func localClock(day time.Time, value string) time.Time {
	if value == "24:00" {
		return day.AddDate(0, 0, 1)
	}
	hour := int(value[0]-'0')*10 + int(value[1]-'0')
	minute := int(value[3]-'0')*10 + int(value[4]-'0')
	return time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, day.Location())
}

func overlapsAny(slot Slot, busy []Slot) bool {
	for _, block := range busy {
		if slot.overlaps(block) {
			return true
		}
	}
	return false
}

// Preview validates an available time for a summary. Capacity is acquired only
// by Allocate, which repeats the schedule validation under the capacity lock.
func (s *Service) Preview(ctx context.Context, tx *sql.Tx, doctorID, serviceCode string, startsAt time.Time) (Slot, error) {
	var now time.Time
	err := tx.QueryRowContext(ctx, `SELECT clock_timestamp() FROM staff_accounts
		WHERE id=$1 AND role='doctor' AND enabled FOR SHARE`, doctorID).Scan(&now)
	if errors.Is(err, sql.ErrNoRows) {
		return Slot{}, identity.ErrNotFound
	}
	if err != nil {
		return Slot{}, err
	}
	slot, err := s.checkSlot(ctx, tx, serviceCode, startsAt, now)
	if err != nil {
		return Slot{}, err
	}
	var busy bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM calendar_claims
		WHERE doctor_id=$1 AND status IN ('payment_hold','pending_review','confirmed')
		AND (expires_at IS NULL OR expires_at>$4)
		AND tstzrange(starts_at,ends_at,'[)') && tstzrange($2,$3,'[)'))`,
		doctorID, slot.StartsAt, slot.EndsAt, now).Scan(&busy)
	if err != nil {
		return Slot{}, err
	}
	if busy {
		return Slot{}, identity.ErrConflict
	}
	return slot, nil
}
