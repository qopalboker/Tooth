package transport

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"bita.invalid/clinic/api/internal/calendar"
	"bita.invalid/clinic/api/internal/identity"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestCalendarCapacity(t *testing.T) {
	db, redis := identityTestStores(t)
	ctx := t.Context()
	accounts := identity.NewFixture(db, redis, t.Name()+time.Now().String(), testOTPCode, "synthetic-captcha")
	service, err := calendar.New(db, accounts)
	if err != nil {
		t.Fatal(err)
	}
	const password = "synthetic-calendar-test-password"
	if err := identity.BootstrapStaff(ctx, db, "calendar-admin", password); err != nil {
		t.Fatal(err)
	}
	login := func(username string) (identity.Staff, string) {
		t.Helper()
		actor, session, err := accounts.StaffLogin(ctx, username, password, "", "192.0.2.34")
		if err != nil {
			t.Fatal(err)
		}
		return actor, session
	}
	_, admin := login("calendar-admin")
	createStaff := func(username string, role identity.Role) identity.Staff {
		t.Helper()
		account, err := createActiveStaffFixture(ctx, db, accounts, admin, identity.StaffAccountInput{
			Username: username, Password: password, Role: role,
		})
		if err != nil {
			t.Fatal(err)
		}
		return account
	}
	doctor := createStaff("fixture-doctor-one", identity.Doctor)
	other := createStaff("fixture-doctor-two", identity.Doctor)
	createStaff("fixture-assistant", identity.Assistant)
	createStaff("fixture-secretary", identity.Secretary)

	loc, err := time.LoadLocation("Asia/Tehran")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().In(loc)
	tomorrow := now.AddDate(0, 0, 1)
	holiday := tomorrow.AddDate(0, 0, 1)
	lateHours := holiday.AddDate(0, 0, 1)
	clock := func(day time.Time, hour, minute int) time.Time {
		return time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, loc)
	}
	date := func(day time.Time) string { return day.Format(time.DateOnly) }
	windows := []calendar.Window{
		{Start: "08:15", End: "12:00"}, {Start: "13:00", End: "15:00"}, {Start: "15:00", End: "18:00"},
	}
	allDays := make([]calendar.Rule, 0, 7)
	for day := range 7 {
		allDays = append(allDays, calendar.Rule{Weekday: &day, Windows: windows})
	}
	_, err = service.Save(ctx, admin, "capacity-fixture-schedule", calendar.Update{
		Version: 1, DefaultDurationMinutes: 60, Rules: allDays,
		Exceptions: []calendar.Exception{
			{Date: date(holiday), Windows: []calendar.Window{}},
			{Date: date(lateHours), Windows: []calendar.Window{{Start: "22:30", End: "24:00"}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO clinic_service_durations VALUES ('specialist_visit',45)`); err != nil {
		t.Fatal(err)
	}
	const serviceCode = "in_person_visit"
	slots := func(staff identity.Staff, code string, day time.Time) []calendar.Slot {
		t.Helper()
		list, err := service.OpenSlots(ctx, staff.ID, code, date(day), date(day.AddDate(0, 0, 1)))
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	open := func(list []calendar.Slot, start time.Time) bool {
		return slices.ContainsFunc(list, func(slot calendar.Slot) bool { return slot.StartsAt.Equal(start) })
	}
	day := slots(doctor, serviceCode, tomorrow)
	if len(day) != 15 || !day[0].StartsAt.Equal(clock(tomorrow, 8, 30)) || day[0].EndsAt.Sub(day[0].StartsAt) != time.Hour ||
		!open(day, clock(tomorrow, 11, 0)) || open(day, clock(tomorrow, 11, 30)) || open(day, clock(tomorrow, 12, 0)) ||
		!open(day, clock(tomorrow, 14, 30)) || !open(day, clock(tomorrow, 17, 0)) || open(day, clock(tomorrow, 17, 30)) {
		t.Fatalf("unexpected grid, break or working-time boundaries: %v", day)
	}
	if len(slots(doctor, serviceCode, holiday)) != 0 || len(slots(doctor, serviceCode, now.AddDate(0, 0, 31))) != 0 {
		t.Fatal("holiday or date outside booking horizon has available slots")
	}
	evening := slots(doctor, serviceCode, lateHours)
	if len(evening) != 2 || !evening[1].EndsAt.Equal(clock(lateHours.AddDate(0, 0, 1), 0, 0)) {
		t.Fatalf("date-specific hours or midnight boundary failed: %v", evening)
	}
	override := slots(doctor, "specialist_visit", tomorrow)
	if override[0].EndsAt.Sub(override[0].StartsAt) != 45*time.Minute || !override[1].StartsAt.Equal(day[1].StartsAt) {
		t.Fatal("the service override must change duration without changing the start grid")
	}

	id := func(value int) string { return fmt.Sprintf("%08x-0000-4000-8000-000000000001", value) }
	atomic := func(write func(*sql.Tx) error) error {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if err := write(tx); err != nil {
			return err
		}
		return tx.Commit()
	}
	allocate := func(num int, doctorID string, start time.Time, status calendar.ClaimStatus, expires *time.Time) error {
		return atomic(func(tx *sql.Tx) error {
			_, err := service.Allocate(ctx, tx, id(num), doctorID, serviceCode, start, status, expires)
			return err
		})
	}
	transition := func(num int, staff identity.Staff, from, to calendar.ClaimStatus) error {
		return atomic(func(tx *sql.Tx) error {
			return service.Transition(ctx, tx, id(num), staff.ID, from, to)
		})
	}

	require := func(err, want error) {
		t.Helper()
		if !errors.Is(err, want) {
			t.Fatalf("error %v, want %v", err, want)
		}
	}
	am := clock(tomorrow, 9, 0)
	pm := clock(tomorrow, 13, 0)
	require(allocate(20, doctor.ID, clock(holiday, 9, 0), calendar.PendingReview, nil), identity.ErrConflict)
	require(allocate(21, doctor.ID, clock(tomorrow, 11, 30), calendar.PendingReview, nil), identity.ErrConflict)
	require(allocate(22, doctor.ID, clock(tomorrow, 17, 30), calendar.PendingReview, nil), identity.ErrConflict)
	require(allocate(23, doctor.ID, clock(tomorrow, 9, 15), calendar.PendingReview, nil), identity.ErrConflict)

	type raceResult struct {
		id    int
		start time.Time
		err   error
	}
	race := func(start time.Time, step time.Duration, firstID int) raceResult {
		t.Helper()
		signal := make(chan struct{})
		out := make(chan raceResult, 2)
		for index := range 2 {
			go func() {
				value := firstID + index
				stamp := start.Add(time.Duration(index) * step)
				<-signal
				out <- raceResult{value, stamp, allocate(value, doctor.ID, stamp, calendar.PendingReview, nil)}
			}()
		}
		close(signal)
		first, second := <-out, <-out
		if first.err != nil {
			first, second = second, first
		}
		require(first.err, nil)
		require(second.err, identity.ErrConflict)
		return first
	}
	visit := race(am, 30*time.Minute, 1)
	sameStart := race(pm, 0, 3)
	require(allocate(5, other.ID, visit.start, calendar.Confirmed, nil), nil)
	if open(slots(doctor, serviceCode, tomorrow), am) || !open(slots(other, serviceCode, tomorrow), pm) {
		t.Fatal("pending claim must block overlaps for its doctor only")
	}
	require(transition(visit.id, doctor, calendar.PendingReview, calendar.Confirmed), nil)
	_, err = db.ExecContext(ctx, `INSERT INTO calendar_claims(id,doctor_id,service_code,starts_at,ends_at,status)
		VALUES($1,$2,$3,$4,$5,'confirmed')`, id(6), doctor.ID, serviceCode, visit.start, visit.start.Add(time.Hour))
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23P01" {
		t.Fatalf("database did not enforce capacity against a direct write: %v", err)
	}

	router := API(nil)
	RegisterIdentity(router, accounts, IdentityOptions{PatientOrigin: testPatientOrigin, StaffOrigin: testStaffOrigin, Calendar: service})
	requestPath := "/staff/calendar?from=" + date(tomorrow) + "&to=" + date(holiday)
	staff := identityTestClient{t, router, testStaffOrigin}
	patientHost := identityTestClient{t, router, testPatientOrigin}
	availabilityPath := strings.Replace(requestPath, "calendar?", "calendar/availability?", 1) + "&doctor_id=" + doctor.ID
	staff.do("GET", requestPath, "", "", nil, 401)
	staff.do("GET", availabilityPath, "", "", nil, 401)
	patientHost.do("GET", availabilityPath, "", "", nil, 404)
	staff.do("GET", requestPath, "", "", map[string]string{"Cookie": staffCookie + "=" + admin}, 403)
	for _, username := range []string{"fixture-doctor-one", "fixture-assistant", "fixture-secretary"} {
		_, session := login(username)
		headers := map[string]string{"Cookie": staffCookie + "=" + session}
		res := staff.do("GET", requestPath, "", "", headers, 200)
		entries := readTestJSON[[]calendar.CalendarEntry](t, res)
		if len(entries) != 3 || entries[2].Status != calendar.PendingReview || !strings.Contains(res.Body.String(), "+03:30") {
			t.Fatalf("calendar should list only pending and confirmed visits using Tehran time: %v", entries)
		}
		visible := readTestJSON[[]calendar.Slot](t, staff.do("GET", availabilityPath, "", "", headers, 200))
		if open(visible, am) || open(visible, pm) {
			t.Fatal("availability exposed a time with an overlapping claim")
		}
	}

	move := func(to time.Time) error {
		return atomic(func(tx *sql.Tx) error {
			_, err := service.Move(ctx, tx, id(visit.id), doctor.ID, to, nil)
			return err
		})
	}
	require(move(pm), identity.ErrConflict)
	require(allocate(7, doctor.ID, visit.start, calendar.PendingReview, nil), identity.ErrConflict)
	require(transition(sameStart.id, doctor, calendar.PendingReview, calendar.Rejected), nil)
	require(move(pm), nil)
	require(allocate(7, doctor.ID, visit.start, calendar.PendingReview, nil), nil)
	require(transition(visit.id, doctor, calendar.PendingReview, calendar.Cancelled), nil)
	require(allocate(8, doctor.ID, pm, calendar.Confirmed, nil), nil)
	require(allocate(9, doctor.ID, pm.Add(time.Hour), calendar.Confirmed, nil), nil)

	// A persisted deadline from a prior operation. Updating it to the past
	// models a delayed payment result without relying on wall-clock sleeps.
	expire := func(num int) {
		t.Helper()
		if _, err := db.ExecContext(ctx, `UPDATE calendar_claims SET expires_at=clock_timestamp()-interval '1 second' WHERE id=$1`, id(num)); err != nil {
			t.Fatal(err)
		}
	}
	var deadline time.Time
	if err := db.QueryRowContext(ctx, `SELECT clock_timestamp()+interval '1 hour'`).Scan(&deadline); err != nil {
		t.Fatal(err)
	}
	for i, status := range []calendar.ClaimStatus{calendar.PaymentHold, calendar.PendingReview} {
		start := clock(tomorrow, 15+i, 0)
		expires := &deadline
		if status == calendar.PendingReview {
			expires = &start
		}
		require(allocate(10+i, doctor.ID, start, status, expires), nil)
		if open(slots(doctor, serviceCode, tomorrow), start) {
			t.Fatalf("%s did not occupy capacity", status)
		}
		expire(10 + i)
		if !open(slots(doctor, serviceCode, tomorrow), start) {
			t.Fatalf("elapsed %s deadline did not free the slot", status)
		}
		require(allocate(12+i, doctor.ID, start, calendar.PendingReview, nil), nil)
		next := calendar.Confirmed
		if status == calendar.PaymentHold {
			next = calendar.PendingReview
		}
		require(transition(10+i, doctor, status, next), identity.ErrConflict)
		var stored calendar.ClaimStatus
		if err := db.QueryRowContext(ctx, `SELECT status FROM calendar_claims WHERE id=$1`, id(10+i)).Scan(&stored); err != nil || stored != calendar.Expired {
			t.Fatalf("expiration lost its historical claim: %v %v", stored, err)
		}
	}
}
