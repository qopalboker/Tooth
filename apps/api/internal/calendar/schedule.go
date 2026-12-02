package calendar

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // Keep the clinic's timezone available in minimal containers.

	"bita.invalid/clinic/api/internal/identity"
)

const timezone = "Asia/Tehran"

const (
	slotIntervalMinutes    = 30
	capacityPerDoctor      = 1
	bookingHorizonDays     = 30
	defaultDurationMinutes = 60
)

var allowedDurations = []int{30, 45, 60, 90, 120}

type Window struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

type Rule struct {
	Weekday *int     `json:"weekday"`
	Windows []Window `json:"windows"`
}

type Exception struct {
	Date    string   `json:"date"`
	Windows []Window `json:"windows"`
}

type Update struct {
	Version                int64       `json:"version"`
	DefaultDurationMinutes int         `json:"default_duration_minutes"`
	Rules                  []Rule      `json:"rules"`
	Exceptions             []Exception `json:"exceptions"`
}

type Schedule struct {
	Update
	TimeZone               string     `json:"time_zone"`
	SlotIntervalMinutes    int        `json:"slot_interval_minutes"`
	CapacityPerDoctor      int        `json:"capacity_per_doctor"`
	BookingHorizonDays     int        `json:"booking_horizon_days"`
	AllowedDurationMinutes []int      `json:"allowed_duration_minutes"`
	UpdatedAt              *time.Time `json:"updated_at,omitempty"`
}

type Service struct {
	db       *sql.DB
	identity *identity.Service
	location *time.Location
}

func New(db *sql.DB, accounts *identity.Service) (*Service, error) {
	location, err := time.LoadLocation(timezone)
	if err != nil {
		return nil, err
	}
	return &Service{db: db, identity: accounts, location: location}, nil
}

const scheduleColumns = "version,default_duration_minutes,weekly_rules,date_exceptions,occurred_at"

func (s *Service) Get(ctx context.Context, session string) (Schedule, error) {
	if _, err := s.identity.AuthorizeStaff(ctx, session, identity.CalendarManage); err != nil {
		return Schedule{}, err
	}
	return s.current(ctx, s.db)
}

type queryRower interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s *Service) current(ctx context.Context, db queryRower) (Schedule, error) {
	schedule, err := s.scan(db.QueryRowContext(ctx, `SELECT `+scheduleColumns+`
		FROM clinic_schedule_revisions ORDER BY version DESC LIMIT 1`))
	if err != nil {
		return Schedule{}, err
	}
	// Older revisions may have used a duration that OD-05 now disallows.
	// Keep their history and idempotent replay intact.
	if !slices.Contains(allowedDurations, schedule.DefaultDurationMinutes) {
		schedule.DefaultDurationMinutes = defaultDurationMinutes
	}
	return schedule, nil
}

func (s *Service) Save(ctx context.Context, session, key string, update Update) (Schedule, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Schedule{}, err
	}
	defer tx.Rollback()
	actor, err := s.identity.LockStaffSession(ctx, tx, session, identity.CalendarManage)
	if err != nil {
		return Schedule{}, err
	}
	if err := s.normalize(&update); err != nil {
		return Schedule{}, err
	}
	payload, err := json.Marshal(update)
	if err != nil {
		return Schedule{}, err
	}
	digest := sha256.Sum256(payload)

	// All editors of the clinic's single schedule lock the initial revision.
	// Subsequent statements see the latest committed version under READ COMMITTED.
	var initial int64
	if err := tx.QueryRowContext(ctx, `SELECT version FROM clinic_schedule_revisions
		WHERE version=1 FOR UPDATE`).Scan(&initial); err != nil {
		return Schedule{}, err
	}
	var replayVersion int64
	var replayMatches bool
	err = tx.QueryRowContext(ctx, `SELECT version,payload_hash=$3 FROM clinic_schedule_revisions
		WHERE actor_id=$1 AND request_key=$2`, actor.ID, key, digest[:]).Scan(&replayVersion, &replayMatches)
	switch {
	case err == nil:
		if !replayMatches {
			return Schedule{}, identity.ErrConflict
		}
		return s.scan(tx.QueryRowContext(ctx, `SELECT `+scheduleColumns+`
			FROM clinic_schedule_revisions WHERE version=$1`, replayVersion))
	case !errors.Is(err, sql.ErrNoRows):
		return Schedule{}, err
	}

	if !slices.Contains(allowedDurations, update.DefaultDurationMinutes) {
		return Schedule{}, identity.ErrInvalid
	}

	var current int64
	if err := tx.QueryRowContext(ctx, `SELECT max(version) FROM clinic_schedule_revisions`).Scan(&current); err != nil {
		return Schedule{}, err
	}
	if update.Version != current {
		return Schedule{}, identity.ErrStaleVersion
	}
	saved, err := s.scan(tx.QueryRowContext(ctx, `INSERT INTO clinic_schedule_revisions
		(version,default_duration_minutes,weekly_rules,date_exceptions,actor_id,actor_role,occurred_at,request_key,payload_hash)
		VALUES($1,$2,$3::jsonb->'rules',$3::jsonb->'exceptions',$4,$5,clock_timestamp(),$6,$7)
		RETURNING `+scheduleColumns, current+1, update.DefaultDurationMinutes, string(payload), actor.ID, actor.Role, key, digest[:]))
	if err != nil {
		return Schedule{}, err
	}
	if err := tx.Commit(); err != nil {
		return Schedule{}, err
	}
	return saved, nil
}

func (s *Service) scan(row *sql.Row) (Schedule, error) {
	schedule := Schedule{
		TimeZone: timezone, SlotIntervalMinutes: slotIntervalMinutes, CapacityPerDoctor: capacityPerDoctor,
		BookingHorizonDays: bookingHorizonDays, AllowedDurationMinutes: slices.Clone(allowedDurations),
	}
	var rules, exceptions []byte
	if err := row.Scan(&schedule.Version, &schedule.DefaultDurationMinutes, &rules, &exceptions, &schedule.UpdatedAt); err != nil {
		return Schedule{}, err
	}
	if err := json.Unmarshal(rules, &schedule.Rules); err != nil {
		return Schedule{}, err
	}
	if err := json.Unmarshal(exceptions, &schedule.Exceptions); err != nil {
		return Schedule{}, err
	}
	if schedule.UpdatedAt != nil {
		local := schedule.UpdatedAt.In(s.location)
		schedule.UpdatedAt = &local
	}
	return schedule, nil
}

func (s *Service) normalize(update *Update) error {
	if update.Version < 1 || update.DefaultDurationMinutes < 1 || update.DefaultDurationMinutes > 1440 ||
		update.Rules == nil || update.Exceptions == nil {
		return identity.ErrInvalid
	}
	var weekdays [7]bool
	for _, rule := range update.Rules {
		if rule.Weekday == nil || *rule.Weekday < 0 || *rule.Weekday > 6 || weekdays[*rule.Weekday] ||
			len(rule.Windows) == 0 || !normalizeWindows(rule.Windows) {
			return identity.ErrInvalid
		}
		weekdays[*rule.Weekday] = true
	}
	dates := make(map[string]bool, len(update.Exceptions))
	for _, exception := range update.Exceptions {
		// Exception dates name a Tehran calendar day. Validate the civil date
		// without converting it to an instant at local midnight.
		date, err := time.Parse(time.DateOnly, exception.Date)
		if err != nil || date.Year() < 1 || date.Format(time.DateOnly) != exception.Date || dates[exception.Date] ||
			exception.Windows == nil || !normalizeWindows(exception.Windows) {
			return identity.ErrInvalid
		}
		dates[exception.Date] = true
	}
	slices.SortFunc(update.Rules, func(a, b Rule) int { return *a.Weekday - *b.Weekday })
	slices.SortFunc(update.Exceptions, func(a, b Exception) int { return strings.Compare(a.Date, b.Date) })
	return nil
}

func normalizeWindows(windows []Window) bool {
	slices.SortFunc(windows, func(a, b Window) int { return strings.Compare(a.Start, b.Start) })
	var previousEnd string
	for _, window := range windows {
		if !validClock(window.Start) || (window.End != "24:00" && !validClock(window.End)) ||
			window.Start >= window.End || window.Start < previousEnd {
			return false
		}
		previousEnd = window.End
	}
	return true
}

func validClock(value string) bool {
	clock, err := time.Parse("15:04", value)
	return err == nil && clock.Format("15:04") == value
}
