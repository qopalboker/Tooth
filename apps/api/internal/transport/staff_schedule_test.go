package transport

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"bita.invalid/clinic/api/internal/calendar"
	"bita.invalid/clinic/api/internal/identity"
)

func TestStaffClinicSchedule(t *testing.T) {
	db, redis := identityTestStores(t)
	ctx := context.Background()
	accounts := identity.NewFixture(db, redis, t.Name()+time.Now().String(), testOTPCode, "synthetic-captcha")
	schedule, err := calendar.New(db, accounts)
	if err != nil {
		t.Fatal(err)
	}
	const password = "synthetic-schedule-password"
	if err := identity.BootstrapStaff(ctx, db, "schedule-admin", password); err != nil {
		t.Fatal(err)
	}
	login := func(username string) (identity.Staff, string, map[string]string) {
		t.Helper()
		actor, session, err := accounts.StaffLogin(ctx, username, password, "", "192.0.2.31")
		if err != nil {
			t.Fatal(err)
		}
		return actor, session, map[string]string{
			"Cookie": staffCookie + "=" + session, "X-CSRF-Token": accounts.CSRF("staff", session),
		}
	}
	actor, session, admin := login("schedule-admin")
	router := API(nil)
	RegisterIdentity(router, accounts, IdentityOptions{
		PatientOrigin: testPatientOrigin, StaffOrigin: testStaffOrigin, Calendar: schedule,
	})
	staff := identityTestClient{t, router, testStaffOrigin}
	patientHost := identityTestClient{t, router, testPatientOrigin}
	const path = "/staff/calendar/schedule"
	const body = `{
		"version":1,"default_duration_minutes":45,
		"rules":[{"weekday":6,"windows":[{"start":"14:00","end":"18:00"},{"start":"08:00","end":"12:30"}]}],
		"exceptions":[{"date":"2027-03-21","windows":[]},{"date":"2027-03-22","windows":[{"start":"20:00","end":"24:00"}]}]
	}`
	const key = "staff-schedule-update-001"

	staff.do("GET", path, "", "", nil, 401)
	staff.do("PUT", path, body, key, nil, 401)
	patientHost.do("GET", path, "", "", admin, 404)
	staff.do("PUT", path, body, key, map[string]string{"Cookie": admin["Cookie"]}, 403)
	staff.do("PUT", path, body, key, map[string]string{
		"Cookie": admin["Cookie"], "X-CSRF-Token": admin["X-CSRF-Token"], "Origin": testPatientOrigin,
	}, 403)
	for _, role := range []identity.Role{identity.Doctor, identity.Assistant, identity.Secretary} {
		username := "schedule-" + string(role)
		if _, err := createActiveStaffFixture(ctx, db, accounts, session, identity.StaffAccountInput{
			Username: username, Password: password, Role: role,
		}); err != nil {
			t.Fatal(err)
		}
		_, _, headers := login(username)
		staff.do("GET", path, "", "", headers, 403)
		staff.do("PUT", path, body, key, headers, 403)
	}

	get := func() calendar.Schedule {
		t.Helper()
		response := staff.do("GET", path, "", "", admin, 200)
		if response.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("expected a private, uncached schedule response")
		}
		return readTestJSON[calendar.Schedule](t, response)
	}
	initial := get()
	if initial.Version != 1 || initial.DefaultDurationMinutes != 60 || initial.TimeZone != "Asia/Tehran" ||
		initial.SlotIntervalMinutes != 30 || initial.CapacityPerDoctor != 1 || initial.BookingHorizonDays != 30 ||
		!slices.Equal(initial.AllowedDurationMinutes, []int{30, 45, 60, 90, 120}) ||
		initial.UpdatedAt != nil || initial.Rules == nil || len(initial.Rules) != 0 ||
		initial.Exceptions == nil || len(initial.Exceptions) != 0 {
		t.Fatalf("unexpected initial schedule: %+v", initial)
	}
	for _, input := range []string{
		strings.Replace(body, "14:00", "12:29", 1),
		strings.Replace(body, "08:00", "8:00", 1),
		strings.Replace(body, "18:00", "00:00", 1),
		strings.Replace(body, "2027-03-21", "2027-02-29", 1),
		strings.Replace(body, "2027-03-21", "2027-03-22", 1),
		strings.Replace(body, `"weekday":6,`, "", 1),
		strings.Replace(body, `"weekday":6`, `"weekday":7`, 1),
		strings.Replace(body, `"windows":[]`, `"windows":null`, 1),
		strings.Replace(body, `"default_duration_minutes":45`, `"default_duration_minutes":0`, 1),
		strings.Replace(body, `"default_duration_minutes":45`, `"default_duration_minutes":75`, 1),
	} {
		staff.do("PUT", path, input, key, admin, 422)
	}
	staff.do("PUT", path, strings.Replace(body, `"version":1`, `"version":1,"capacity":1`, 1), key, admin, 400)
	response := staff.do("PUT", path, body, key, admin, 200)
	saved := readTestJSON[calendar.Schedule](t, response)
	if saved.Version != 2 || saved.DefaultDurationMinutes != 45 || saved.UpdatedAt == nil ||
		!strings.Contains(response.Body.String(), "+03:30") ||
		len(saved.Rules) != 1 || len(saved.Rules[0].Windows) != 2 || saved.Rules[0].Windows[0].Start != "08:00" ||
		len(saved.Exceptions) != 2 || len(saved.Exceptions[0].Windows) != 0 || saved.Exceptions[0].Windows == nil ||
		len(saved.Exceptions[1].Windows) != 1 || saved.Exceptions[1].Windows[0].End != "24:00" {
		t.Fatalf("unexpected saved schedule: %+v", saved)
	}
	if current := get(); current.Version != saved.Version || !current.UpdatedAt.Equal(*saved.UpdatedAt) {
		t.Fatalf("GET did not return the saved revision: %+v", current)
	}
	modified := strings.Replace(body, `"default_duration_minutes":45`, `"default_duration_minutes":90`, 1)
	staff.do("PUT", path, modified, key, admin, 409)
	staff.do("PUT", path, modified, "staff-schedule-stale-001", admin, 409)

	type result struct {
		revision calendar.Schedule
		err      error
	}
	start := make(chan struct{})
	attempts := make(chan result, 2)
	for i, requestKey := range []string{"staff-schedule-race-first", "staff-schedule-race-second"} {
		go func() {
			update := calendar.Update{
				Version: 2, DefaultDurationMinutes: 90 + 30*i,
				Rules: []calendar.Rule{}, Exceptions: []calendar.Exception{},
			}
			<-start
			revision, err := schedule.Save(ctx, session, requestKey, update)
			attempts <- result{revision, err}
		}()
	}
	close(start)
	first, second := <-attempts, <-attempts
	if first.err != nil {
		first, second = second, first
	}
	if first.err != nil || first.revision.Version != 3 || !errors.Is(second.err, identity.ErrStaleVersion) {
		t.Fatalf("expected one winner and one stale request, got %+v and %+v", first, second)
	}
	if replay := staff.do("PUT", path, body, key, admin, 200); replay.Body.String() != response.Body.String() {
		t.Fatal("replayed response differed from the original saved revision")
	}
	var revisions, auditRows int
	err = db.QueryRowContext(ctx, `SELECT count(*),
		count(*) FILTER (WHERE actor_id=$1 AND actor_role='superadmin' AND occurred_at IS NOT NULL)
		FROM clinic_schedule_revisions`, actor.ID).Scan(&revisions, &auditRows)
	if err != nil || revisions != 3 || auditRows != 2 {
		t.Fatalf("invalid revision history: revisions=%d audit=%d err=%v", revisions, auditRows, err)
	}
	staff.do("DELETE", "/staff/session", "", "", admin, 204)
	staff.do("PUT", path, body, key, admin, 401)
}
