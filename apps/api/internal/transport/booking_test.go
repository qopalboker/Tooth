package transport

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"bita.invalid/clinic/api/internal/booking"
	"bita.invalid/clinic/api/internal/calendar"
	"bita.invalid/clinic/api/internal/chat"
	"bita.invalid/clinic/api/internal/identity"
)

func TestVisitEligibilityAndBookingSummary(t *testing.T) {
	db, redis := identityTestStores(t)
	ctx := t.Context()
	accounts := identity.NewFixture(db, redis, t.Name()+time.Now().String(), testOTPCode, "synthetic-captcha")
	schedule, err := calendar.New(db, accounts)
	if err != nil {
		t.Fatal(err)
	}
	router := API(nil)
	RegisterIdentity(router, accounts, IdentityOptions{
		PatientOrigin: testPatientOrigin, StaffOrigin: testStaffOrigin, Chat: chat.New(db, accounts),
		Calendar: schedule, Booking: booking.New(db, accounts, schedule),
	})
	staff := identityTestClient{t, router, testStaffOrigin}
	patient := identityTestClient{t, router, testPatientOrigin}
	patientID, owner := chatPatientFixture(t, accounts, "09000000299", "booking-owner")
	_, other := chatPatientFixture(t, accounts, "09000000300", "booking-other")
	const password = "synthetic-booking-test-password"
	if err := identity.BootstrapStaff(ctx, db, "booking-admin", password); err != nil {
		t.Fatal(err)
	}
	login := func(username string) (string, map[string]string) {
		t.Helper()
		_, session, err := accounts.StaffLogin(ctx, username, password, "", "192.0.2.35")
		if err != nil {
			t.Fatal(err)
		}
		return session, map[string]string{"Cookie": staffCookie + "=" + session, "X-CSRF-Token": accounts.CSRF("staff", session)}
	}
	adminSession, admin := login("booking-admin")
	roles := []identity.Role{identity.Doctor, identity.Assistant, identity.Secretary}
	workers := make(map[identity.Role]map[string]string)
	var doctorID string
	for _, role := range roles {
		username := "booking-" + string(role)
		worker, err := createActiveStaffFixture(ctx, db, accounts, adminSession, identity.StaffAccountInput{
			Username: username, Password: password, Role: role,
		})
		if err != nil {
			t.Fatal(err)
		}
		_, workers[role] = login(username)
		if role == identity.Doctor {
			doctorID = worker.ID
		}
	}

	zone, err := time.LoadLocation("Asia/Tehran")
	if err != nil {
		t.Fatal(err)
	}
	date := time.Now().In(zone).AddDate(0, 0, 1)
	period := "?from=" + date.Format(time.DateOnly) + "&to=" + date.AddDate(0, 0, 1).Format(time.DateOnly)
	_, err = schedule.Save(ctx, adminSession, "booking-fixture-schedule", calendar.Update{
		Version: 1, DefaultDurationMinutes: 60, Rules: []calendar.Rule{},
		Exceptions: []calendar.Exception{{Date: date.Format(time.DateOnly), Windows: []calendar.Window{{Start: "09:00", End: "12:00"}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO clinic_service_durations VALUES('in_person_visit',45)`); err != nil {
		t.Fatal(err)
	}
	const eligibilities = "/patient/visit-eligibilities"
	const attempts = "/patient/booking-attempts"
	const banks = "/staff/settings/banks"
	input := fmt.Sprintf(`{"version":1,"doctor_id":%q}`, doctorID)
	patient.do("GET", eligibilities, "", "", nil, 401)
	if got := readTestJSON[[]booking.Eligibility](t, patient.do("GET", eligibilities, "", "", owner, 200)); len(got) != 0 {
		t.Fatal("eligibility existed before a staff action")
	}

	var first booking.Eligibility
	for index, role := range roles {
		body := fmt.Sprintf(`{"tooth_selection":"selected","tooth_ids":[%d],
			"issue_type":"tooth_pain","description":"","consent_version":"consultation-v1","consent_locale":"en","consented":true}`, 11+index)
		key := fmt.Sprintf("booking-fixture-consultation-%d", index)
		thread := readTestJSON[chat.ConsultationOutcome](t, patient.do("POST", "/patient/consultations", body, key, owner, 201))
		path := "/staff/conversations/" + thread.ConversationID + "/visit-eligibility"
		patient.do("GET", eligibilities+"/"+thread.ConversationID+"/slots"+period, "", "", owner, 404)
		staff.do("PUT", path, input, key, admin, 403)
		staff.do("PUT", path, input, key, map[string]string{"Cookie": workers[role]["Cookie"]}, 403)
		staff.do("PUT", path, strings.Replace(input, "version\":1", "version\":2", 1), key, workers[role], 409)
		result := readTestJSON[booking.Eligibility](t, staff.do("PUT", path, input, key, workers[role], 200))
		replay := readTestJSON[booking.Eligibility](t, staff.do("PUT", path, input, key, workers[role], 200))
		if !identity.ValidID(result.ID) || result.ConversationID != thread.ConversationID || result != replay {
			t.Fatalf("unexpected staff visit record: %+v / %+v", result, replay)
		}
		var actorRole identity.Role
		var emitted int
		err := db.QueryRowContext(ctx, `SELECT actor_role,(SELECT count(*) FROM outbox_events WHERE kind='conversation.changed'
			AND payload->>'conversation_id'=$2) FROM visit_eligibilities WHERE id=$1`,
			result.ID, result.ConversationID).Scan(&actorRole, &emitted)
		if err != nil || actorRole != role || emitted != 1 {
			t.Fatalf("missing audit or repeated visit event: %q, %d, %v", actorRole, emitted, err)
		}
		if index == 0 {
			first = result
		}
	}
	visible := readTestJSON[[]booking.Eligibility](t, patient.do("GET", eligibilities, "", "", owner, 200))
	if len(visible) != len(roles) || visible[0].Title == "" {
		t.Fatalf("incorrect patient eligibility projection: %v", visible)
	}
	slotPath := eligibilities + "/" + first.ID + "/slots" + period
	patient.do("GET", slotPath, "", "", other, 404)
	list := readTestJSON[[]calendar.Slot](t, patient.do("GET", slotPath, "", "", owner, 200))
	if len(list) != 5 || list[0].EndsAt.Sub(list[0].StartsAt) != 45*time.Minute {
		t.Fatalf("service settings did not determine the available slots: %v", list)
	}
	summaryInput := fmt.Sprintf(`{"eligibility_id":%q,"slot_id":%q,"has_booklet":true}`, first.ID, list[0].StartsAt.Format(time.RFC3339))
	patient.do("POST", attempts, summaryInput, "summary-missing-csrf", map[string]string{"Cookie": owner["Cookie"]}, 403)
	patient.do("POST", attempts, summaryInput, "summary-other-patient", other, 404)
	patient.do("POST", attempts, strings.TrimSuffix(summaryInput, "}")+`,"duration_minutes":30}`, "summary-forged-duration", owner, 400)
	firstSummary := readTestJSON[booking.Attempt](t, patient.do("POST", attempts, summaryInput, "summary-booklet-fixture", owner, 200))
	replay := readTestJSON[booking.Attempt](t, patient.do("POST", attempts, summaryInput, "summary-booklet-fixture", owner, 200))
	if !firstSummary.HasBooklet || firstSummary.DepositToman != 0 || firstSummary != replay {
		t.Fatalf("incorrect booklet snapshot or replay: %+v / %+v", firstSummary, replay)
	}
	selfPayInput := strings.Replace(summaryInput, "true", "false", 1)
	patient.do("POST", attempts, selfPayInput, "summary-booklet-fixture", owner, 409)
	selfPay := readTestJSON[booking.Attempt](t, patient.do("POST", attempts, selfPayInput, "summary-self-paying", owner, 200))
	if selfPay.ID == firstSummary.ID || selfPay.HasBooklet || selfPay.DepositToman != 200000 {
		t.Fatalf("incorrect self-pay snapshot: %+v", selfPay)
	}
	patient.do("GET", attempts+"/"+firstSummary.ID, "", "", other, 404)
	var claimCount int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM calendar_claims`).Scan(&claimCount); err != nil || claimCount != 0 {
		t.Fatalf("visit summary must not reserve capacity: %d / %v", claimCount, err)
	}

	staff.do("GET", banks, "", "", workers[identity.Doctor], 403)
	patient.do("GET", banks, "", "", owner, 404)
	bank := readTestJSON[booking.Bank](t, staff.do("POST", banks, `{"name":"Fixture bank"}`, "fixture-bank-create", admin, 200))
	renamed := readTestJSON[booking.Bank](t, staff.do("PATCH", banks+"/"+bank.ID,
		`{"name":"Renamed fixture bank","version":1}`, "fixture-bank-rename", admin, 200))
	if bank.ID != renamed.ID || renamed.Version != 2 || renamed.Name == bank.Name {
		t.Fatalf("incorrect bank rename: %+v", renamed)
	}
	staff.do("DELETE", banks+"/"+bank.ID, `{"version":1}`, "fixture-bank-stale", admin, 409)
	staff.do("DELETE", banks+"/"+bank.ID, `{"version":2}`, "fixture-bank-archive", admin, 200)
	if got := readTestJSON[[]booking.Bank](t, staff.do("GET", banks, "", "", admin, 200)); len(got) != 0 {
		t.Fatal("archived bank still appears in the directory")
	}
	patient.do("POST", attempts, strings.TrimSuffix(summaryInput, "}")+`,"bank_id":"`+bank.ID+`"}`, "summary-forged-bank", owner, 400)

	staff.do("PUT", "/staff/patients/"+patientID+"/block-state", `{"blocked":true,"version":1}`,
		"booking-fixture-block", workers[identity.Secretary], 200)
	patient.do("GET", slotPath, "", "", owner, 403)
	patient.do("GET", eligibilities, "", "", owner, 403)
	patient.do("POST", attempts, selfPayInput, "summary-blocked-fixture", owner, 403)
}
