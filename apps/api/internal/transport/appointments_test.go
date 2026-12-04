package transport

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"bita.invalid/clinic/api/internal/booking"
	"bita.invalid/clinic/api/internal/calendar"
	"bita.invalid/clinic/api/internal/chat"
	"bita.invalid/clinic/api/internal/identity"
	"bita.invalid/clinic/api/internal/notifications"
	"bita.invalid/clinic/api/internal/payments"
)

func TestAppointmentChangesAndCancellation(t *testing.T) {
	db, redis := identityTestStores(t)
	ctx := t.Context()
	accounts := identity.NewFixture(db, redis, t.Name()+time.Now().String(), testOTPCode, "synthetic-captcha")
	schedule, err := calendar.New(db, accounts)
	if err != nil {
		t.Fatal(err)
	}
	domain := booking.New(db, accounts, schedule)
	fake := &fakePaymentGateway{orders: map[string]string{}, received: map[string]bool{}, checks: map[string]int{}}
	checkout := booking.NewCheckout(domain, "zibal", map[string]payments.Gateway{"zibal": fake})
	router := API(nil)
	RegisterIdentity(router, accounts, IdentityOptions{
		PatientOrigin: testPatientOrigin, StaffOrigin: testStaffOrigin, Chat: chat.New(db, accounts),
		Calendar: schedule, Booking: domain, Checkout: checkout,
	})
	staff := identityTestClient{t, router, testStaffOrigin}
	patient := identityTestClient{t, router, testPatientOrigin}
	const password = "synthetic-appointment-password"
	if err := identity.BootstrapStaff(ctx, db, "schedule-admin", password); err != nil {
		t.Fatal(err)
	}
	login := func(username string) (string, map[string]string) {
		t.Helper()
		_, session, err := accounts.StaffLogin(ctx, username, password, "", "192.0.2.31")
		if err != nil {
			t.Fatal(err)
		}
		return session, map[string]string{"Cookie": staffCookie + "=" + session, "X-CSRF-Token": accounts.CSRF("staff", session)}
	}
	admin, adminHeaders := login("schedule-admin")
	doctor, err := createActiveStaffFixture(ctx, db, accounts, admin, identity.StaffAccountInput{
		Username: "schedule-doctor", Password: password, Role: identity.Doctor,
	})
	if err != nil {
		t.Fatal(err)
	}
	doctorSession, doctorHeaders := login(doctor.Username)
	assistant, err := createActiveStaffFixture(ctx, db, accounts, admin, identity.StaffAccountInput{
		Username: "schedule-assistant", Password: password, Role: identity.Assistant,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, assistantHeaders := login(assistant.Username)
	secretary, err := createActiveStaffFixture(ctx, db, accounts, admin, identity.StaffAccountInput{
		Username: "schedule-secretary", Password: password, Role: identity.Secretary,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, secretaryHeaders := login(secretary.Username)

	tehran, err := time.LoadLocation("Asia/Tehran")
	if err != nil {
		t.Fatal(err)
	}
	date := time.Now().In(tehran).AddDate(0, 0, 2)
	replacementDate := date.AddDate(0, 0, 2)
	_, err = schedule.Save(ctx, admin, "appointment-change-schedule", calendar.Update{
		Version: 1, DefaultDurationMinutes: 60, Rules: []calendar.Rule{},
		Exceptions: []calendar.Exception{
			{Date: date.Format(time.DateOnly), Windows: []calendar.Window{{Start: "09:00", End: "18:00"}}},
			{Date: replacementDate.Format(time.DateOnly), Windows: []calendar.Window{{Start: "09:00", End: "13:00"}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ownerID, owner := chatPatientFixture(t, accounts, "09000000323", "appointment-owner")
	otherID, other := chatPatientFixture(t, accounts, "09000000324", "appointment-other")
	startAt := func(hour int) string {
		return time.Date(date.Year(), date.Month(), date.Day(), hour, 0, 0, 0, tehran).Format(time.RFC3339)
	}
	post := func(client identityTestClient, headers map[string]string, route string, body any, key string, code int) *booking.AppointmentResult {
		t.Helper()
		bytes, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reply := client.do("POST", route, string(bytes), key, headers, code)
		if code != 200 {
			return nil
		}
		result := readTestJSON[booking.AppointmentResult](t, reply)
		return &result
	}
	createBooking := func(headers map[string]string, hour int, booklet bool, key string) booking.Request {
		t.Helper()
		thread := readTestJSON[chat.ConsultationOutcome](t, patient.do("POST", "/patient/consultations",
			`{"tooth_selection":"unknown","tooth_ids":[],"issue_type":"tooth_pain",
				"description":"","consent_version":"consultation-v1","consent_locale":"en","consented":true}`, key, headers, 201))
		eligible := readTestJSON[booking.Eligibility](t, staff.do("PUT", "/staff/conversations/"+thread.ConversationID+"/visit-eligibility",
			fmt.Sprintf(`{"version":1,"doctor_id":%q}`, doctor.ID), key, doctorHeaders, 200))
		summary := readTestJSON[booking.Attempt](t, patient.do("POST", "/patient/booking-attempts",
			fmt.Sprintf(`{"eligibility_id":%q,"slot_id":%q,"has_booklet":%t}`, eligible.ID, startAt(hour), booklet), key, headers, 200))
		result := readTestJSON[booking.Request](t, patient.do("POST", "/patient/booking-attempts/"+summary.ID+"/finalize", "{}", key, headers, 200))
		if !booklet {
			path := "/patient/appointment-requests/" + result.ID
			payment := readTestJSON[booking.Request](t, patient.do("POST", path+"/payment-attempts", "{}", key, headers, 200))
			redirect := patient.do("GET", "/patient/payment-attempts/"+payment.Payment.ID+"/redirect", "", "", headers, 303)
			track := strings.TrimPrefix(redirect.Header().Get("Location"), "https://gateway.fixture.invalid/start/")
			fake.pay(track)
			patient.do("GET", "/patient/payments/zibal/callback?trackId="+track, "", "", headers, 303)
			patient.do("GET", "/patient/payments/zibal/callback?trackId="+track, "", "", headers, 303)
			result = readTestJSON[booking.Request](t, patient.do("GET", path, "", "", headers, 200))
		}
		return result
	}
	manual := func(hour int, key string, code int) *booking.AppointmentResult {
		t.Helper()
		return post(staff, doctorHeaders, "/staff/patients/"+otherID+"/manual-appointments",
			map[string]any{"doctor_id": doctor.ID, "slot_id": startAt(hour)}, key, code)
	}
	current := func(id string) booking.Appointment {
		t.Helper()
		items := readTestJSON[[]booking.Appointment](t, patient.do("GET", "/patient/appointments", "", "", owner, 200))
		for _, item := range items {
			if item.ID == id {
				return item
			}
		}
		t.Fatalf("appointment %s is missing", id)
		return booking.Appointment{}
	}
	assertSlot := func(id string, hour int, status calendar.ClaimStatus) {
		t.Helper()
		item := current(id)
		if item.StartsAt.In(tehran).Format(time.RFC3339) != startAt(hour) || item.Status != status ||
			item.DoctorID != "" || item.PatientName != "" {
			t.Fatalf("unexpected appointment projection: %+v", item)
		}
	}
	change := func(id, key string, hour int, code int) *booking.AppointmentResult {
		t.Helper()
		return post(patient, owner, "/patient/appointments/"+id+"/reschedule-requests",
			map[string]any{"version": current(id).Version, "slot_id": startAt(hour)}, key, code)
	}
	decideChange := func(change *booking.AppointmentResult, action, key string, code int) *booking.AppointmentResult {
		t.Helper()
		return post(staff, doctorHeaders, "/staff/appointment-changes/"+change.ID+"/decisions",
			map[string]any{"version": change.Version, "action": action}, key, code)
	}

	ownerFeed := readTestJSON[chat.EventPage](t, patient.do("GET", "/patient/sync?topic=requests", "", "", owner, 200))
	otherFeed := readTestJSON[chat.EventPage](t, patient.do("GET", "/patient/sync?topic=requests", "", "", other, 200))
	staffFeed := readTestJSON[chat.EventPage](t, staff.do("GET", "/staff/sync?topic=requests", "", "", doctorHeaders, 200))
	book := createBooking(owner, 9, false, "owner-payment-booking")
	if book.Status != calendar.PendingReview || !book.Paid {
		t.Fatalf("paid booking was not ready for staff review: %+v", book)
	}
	calendarEntries := "/staff/calendar/entries?from=" + date.Format(time.DateOnly) + "&to=" + date.AddDate(0, 0, 1).Format(time.DateOnly)
	filteredDay := readTestJSON[calendar.CalendarPage](t, staff.do("GET", calendarEntries+"&status=pending_review", "", "", secretaryHeaders, 200))
	if len(filteredDay.Items) != 1 || filteredDay.Items[0].ID != book.ID || filteredDay.Items[0].PatientName == "" {
		t.Fatal("calendar did not include permitted patient information for the booking request")
	}
	noMatches := readTestJSON[calendar.CalendarPage](t, staff.do("GET", calendarEntries+"&q=not-a-fixture-name", "", "", secretaryHeaders, 200))
	if len(noMatches.Items) != 0 {
		t.Fatal("calendar did not filter the search on the server")
	}
	staff.do("GET", calendarEntries, "", "", adminHeaders, 403)
	queuePage := readTestJSON[booking.RequestPage[booking.ReviewRequest]](t, staff.do("GET",
		"/staff/appointment-requests/queue?from="+date.Format(time.DateOnly)+"&through="+date.Format(time.DateOnly),
		"", "", secretaryHeaders, 200))
	if len(queuePage.Items) != 1 || queuePage.Items[0].ID != book.ID || queuePage.NextCursor != "" {
		t.Fatal("request queue ignored the Tehran date window")
	}
	staff.do("GET", "/staff/appointment-requests/queue?limit=51", "", "", secretaryHeaders, 422)
	recordPage := readTestJSON[booking.RequestPage[booking.BookingRecord]](t, staff.do("GET",
		"/staff/patients/"+ownerID+"/appointment-requests/history?status=pending_review", "", "", assistantHeaders, 200))
	if len(recordPage.Items) != 1 || recordPage.Items[0].ID != book.ID {
		t.Fatal("assistant could not see the authorized appointment request history")
	}
	bookingHistory := "/patient/appointment-requests/history?status=pending_review"
	bookingPage := readTestJSON[booking.RequestPage[booking.Request]](t, patient.do("GET", bookingHistory, "", "", owner, 200))
	if len(bookingPage.Items) != 1 || bookingPage.Items[0].ID != book.ID {
		t.Fatal("patient request history ignored the request status")
	}
	foreignPage := readTestJSON[booking.RequestPage[booking.Request]](t, patient.do("GET", bookingHistory+"&cursor="+book.ID, "", "", other, 200))
	if len(foreignPage.Items) != 0 {
		t.Fatal("patient used a cursor from another patient")
	}
	sms := &testSMS{accepted: map[int64]time.Time{}}
	smsWorker := notifications.NewWorker(db, sms)
	flushSMS := func(now time.Time) {
		t.Helper()
		sms.now = now
		drainTestSMS(t, smsWorker, now)
	}
	flushSMS(time.Now())
	if len(sms.messages) != 1 || !containsSMS(sms.messages, "ثبت درخواست به معنی تأیید نوبت نیست") {
		t.Fatal("verified payment should send exactly one pending booking SMS")
	}
	reminderDue := func(id string, status string) time.Time {
		t.Helper()
		var due time.Time
		var count int
		err := db.QueryRowContext(ctx, `SELECT COALESCE(min(due_at),'epoch'),count(*) FROM patient_sms_jobs
			WHERE appointment_id=$1 AND state=$2`, id, status).Scan(&due, &count)
		if err != nil || count != 1 {
			t.Fatalf("expected one %s reminder, got %d: %v", status, count, err)
		}
		return due
	}
	path := "/staff/appointment-requests/" + book.ID + "/decisions"
	post(staff, nil, path, map[string]any{"action": "approve", "version": book.Version}, "unauthenticated-approval", 401)
	for _, headers := range []map[string]string{doctorHeaders, assistantHeaders, secretaryHeaders, adminHeaders} {
		staff.do("GET", "/staff/appointment-requests", "", "", headers, 200)
		staff.do("GET", "/staff/appointments", "", "", headers, 200)
		staff.do("GET", "/staff/appointment-changes", "", "", headers, 200)
		staff.do("GET", "/staff/appointment-availability?doctor_id="+doctor.ID+"&from="+date.Format(time.DateOnly)+
			"&to="+date.AddDate(0, 0, 1).Format(time.DateOnly), "", "", headers, 200)
	}
	failures := make(chan error, 2)
	var group sync.WaitGroup
	input := booking.AppointmentAction{Action: "approve", Version: book.Version}
	for _, key := range []string{"booking-approval-first", "booking-approval-second"} {
		group.Go(func() {
			_, err := checkout.ApplyAppointmentAction(ctx, "staff", doctorSession, key, "booking", book.ID, input)
			failures <- err
		})
	}
	group.Wait()
	var approved, stale int
	for range 2 {
		err := <-failures
		if err == nil {
			approved++
		} else if errors.Is(err, identity.ErrStaleVersion) {
			stale++
		} else {
			t.Fatal(err)
		}
	}
	if approved != 1 || stale != 1 {
		t.Fatalf("appointment decision was duplicated: approved=%d stale=%d", approved, stale)
	}
	var savedKey string
	if err := db.QueryRowContext(ctx, `SELECT request_key FROM appointment_operations
		WHERE target_id=$1 AND actor_role='doctor' AND status_before='pending_review' AND status_after='confirmed'`,
		book.ID).Scan(&savedKey); err != nil {
		t.Fatal(err)
	}
	post(staff, doctorHeaders, path, input, savedKey, 200)
	assertSlot(book.ID, 9, calendar.Confirmed)
	for _, headers := range []map[string]string{doctorHeaders, assistantHeaders, secretaryHeaders, adminHeaders} {
		agenda := readTestJSON[booking.StaffAgenda](t, staff.do("GET", "/staff/appointments/agenda", "", "", headers, 200))
		if len(agenda.Today) != 0 || len(agenda.Upcoming) != 1 || agenda.Upcoming[0].ID != book.ID || agenda.ActionsToday != 1 {
			t.Fatalf("unexpected staff agenda: %+v", agenda)
		}
	}
	nextVisit := func(headers map[string]string) *booking.NextVisit {
		t.Helper()
		return readTestJSON[struct {
			Appointment *booking.NextVisit `json:"appointment"`
		}](t, patient.do("GET", "/patient/appointments/next", "", "", headers, 200)).Appointment
	}
	if next := nextVisit(owner); next == nil || next.StartsAt.In(tehran).Format(time.RFC3339) != startAt(9) {
		t.Fatalf("unexpected next confirmed appointment: %+v", next)
	}
	if next := nextVisit(other); next != nil {
		t.Fatal("another patient saw the next confirmed appointment")
	}
	flushSMS(time.Now())
	if len(sms.messages) != 2 || !containsSMS(sms.messages, "نوبت شما تأیید شد") {
		t.Fatal("concurrent approval and replay should add exactly one confirmation")
	}
	originalDue := reminderDue(book.ID, "pending")
	if !originalDue.Equal(current(book.ID).StartsAt.Add(-24 * time.Hour)) {
		t.Fatal("appointment reminder is not scheduled 24 hours before the visit")
	}
	patient.do("GET", "/patient/appointments/"+book.ID+"/slots?from="+date.Format(time.DateOnly)+
		"&to="+date.AddDate(0, 0, 1).Format(time.DateOnly), "", "", other, 404)
	ownerEvents := readTestJSON[chat.EventPage](t, patient.do("GET", "/patient/sync?topic=requests&cursor="+ownerFeed.Cursor, "", "", owner, 200))
	otherEvents := readTestJSON[chat.EventPage](t, patient.do("GET", "/patient/sync?topic=requests&cursor="+otherFeed.Cursor, "", "", other, 200))
	staffEvents := readTestJSON[chat.EventPage](t, staff.do("GET", "/staff/sync?topic=requests&cursor="+staffFeed.Cursor, "", "", doctorHeaders, 200))
	if len(ownerEvents.Items) != 2 || len(otherEvents.Items) != 0 || len(staffEvents.Items) != 2 ||
		strings.Contains(string(staffEvents.Items[0].Data), ownerID) {
		t.Fatalf("incorrect real-time request scope: %+v %+v %+v", ownerEvents, otherEvents, staffEvents)
	}

	first := change(book.ID, "first-time-change", 10, 200)
	assertSlot(book.ID, 10, calendar.PendingReview)
	if !reminderDue(book.ID, "cancelled").Equal(originalDue) {
		t.Fatal("pending reschedule left the old reminder active")
	}
	manual(10, "new-time-must-remain-held", 409)
	if result := post(staff, assistantHeaders, "/staff/appointment-changes/"+first.ID+"/decisions",
		map[string]any{"version": first.Version, "action": "reject"}, "reject-original-is-free", 200); result.Status != "rejected" {
		t.Fatalf("did not reject change back to the original slot: %+v", result)
	}
	assertSlot(book.ID, 9, calendar.Confirmed)

	second := change(book.ID, "second-time-change", 11, 200)
	manual(9, "manual-takes-original-slot", 200)
	needed := decideChange(second, "reject", "reject-original-is-occupied", 200)
	if needed.Status != "needs_alternative" {
		t.Fatalf("occupied original slot did not require a replacement: %+v", needed)
	}
	assertSlot(book.ID, 11, calendar.PendingReview)
	replacementPath := "/patient/appointment-replacements/" + needed.ID + "/selection"
	post(patient, owner, replacementPath,
		map[string]any{"version": needed.Version, "slot_id": startAt(9)}, "conflicting-patient-replacement", 409)
	assertSlot(book.ID, 11, calendar.PendingReview)
	replacement := post(patient, owner, replacementPath,
		map[string]any{"version": needed.Version, "slot_id": startAt(12)}, "valid-patient-replacement", 200)
	if replacement.ID == second.ID || replacement.Status != "pending_review" {
		t.Fatalf("patient replacement skipped a new review: %+v", replacement)
	}
	assertSlot(book.ID, 12, calendar.PendingReview)
	post(staff, secretaryHeaders, "/staff/appointment-changes/"+replacement.ID+"/decisions",
		map[string]any{"version": replacement.Version, "action": "approve"}, "approve-new-patient-slot", 200)
	assertSlot(book.ID, 12, calendar.Confirmed)
	newDue := reminderDue(book.ID, "pending")
	if !newDue.Equal(current(book.ID).StartsAt.Add(-24*time.Hour)) || !newDue.After(originalDue) {
		t.Fatal("rescheduled appointment did not get a new reminder deadline")
	}
	// Check this visit directly because the other patient's manual appointment
	// has an earlier deadline.
	flushSMS(newDue.Add(-time.Millisecond))
	var state string
	if err := db.QueryRowContext(ctx, `SELECT state FROM patient_sms_jobs
		WHERE appointment_id=$1 AND due_at=$2`, book.ID, newDue).Scan(&state); err != nil || state != "pending" {
		t.Fatalf("new reminder dispatched too early: %s, %v", state, err)
	}
	flushSMS(newDue)
	if !reminderDue(book.ID, "accepted").Equal(newDue) {
		t.Fatal("rescheduled reminder was not dispatched at its deadline")
	}

	third := change(book.ID, "third-time-change", 13, 200)
	manual(12, "second-original-slot-occupied", 200)
	pick := decideChange(third, "reject", "need-staff-slot-instead", 200)
	post(staff, adminHeaders, "/staff/appointment-replacements/"+pick.ID+"/selection",
		map[string]any{"version": pick.Version, "slot_id": startAt(14)}, "staff-confirms-replacement", 200)
	assertSlot(book.ID, 14, calendar.Confirmed)

	cancelPath := "/patient/appointments/" + book.ID + "/cancellation-requests"
	requestCancellation := func(key string) *booking.AppointmentResult {
		return post(patient, owner, cancelPath, map[string]any{"version": current(book.ID).Version}, key, 200)
	}
	request := requestCancellation("patient-cancellation-request")
	decideChange(request, "reject", "declined-cancellation-request", 200)
	assertSlot(book.ID, 14, calendar.Confirmed)
	request = requestCancellation("renewed-cancellation-request")
	cancelled := decideChange(request, "approve", "approved-cancellation-request", 200)
	decideChange(request, "approve", "approved-cancellation-request", 200)
	decideChange(request, "approve", "stale-cancellation-request", 409)
	if cancelled.Status != "approved" {
		t.Fatalf("cancellation was not approved: %+v", cancelled)
	}
	assertSlot(book.ID, 14, calendar.Cancelled)
	manual(14, "reuse-released-cancelled-slot", 200)
	var refunds int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM refund_requests f JOIN payment_attempts p
		ON p.id=f.payment_attempt_id WHERE p.appointment_request_id=$1 AND f.reason='cancelled_by_patient'`, book.ID).Scan(&refunds); err != nil || refunds != 1 {
		t.Fatalf("cancelled paid booking produced %d refunds: %v", refunds, err)
	}

	// OD-28 starts from the paid cancellation above, whose original slot is already held by another patient.
	var refundID string
	if err := db.QueryRowContext(ctx, `SELECT f.id FROM refund_requests f JOIN payment_attempts p
		ON p.id=f.payment_attempt_id WHERE p.appointment_request_id=$1`, book.ID).Scan(&refundID); err != nil {
		t.Fatal(err)
	}
	staffRefund := "/staff/refund-requests/" + refundID
	patientRefund := "/patient/refund-requests/" + refundID
	refundPost := func(client identityTestClient, headers map[string]string, route string, version int64, reason, key string, slotHour int, code int) booking.Refund {
		t.Helper()
		payload := map[string]any{"version": version}
		if reason != "" {
			payload["reason"] = reason
		}
		if slotHour > 0 {
			payload["slot_id"] = startAt(slotHour)
		}
		bytes, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		response := client.do("POST", route, string(bytes), key, headers, code)
		if code == 200 {
			return readTestJSON[booking.Refund](t, response)
		}
		return booking.Refund{}
	}
	ownerBlock := "/staff/patients/" + ownerID + "/block-state"
	staff.do("PUT", ownerBlock, `{"blocked":true,"version":1}`, "block-paid-cancelled-patient", adminHeaders, 200)
	waiting := refundPost(staff, doctorHeaders, staffRefund+"/decisions", 1, "patient_will_attend", "refund-waiting-after-block", 0, 200)
	if waiting.Status != "waiting_unblock" {
		t.Fatalf("blocked request was finalized: %+v", waiting)
	}
	assertSlot(book.ID, 14, calendar.Cancelled)
	refundPost(patient, owner, patientRefund+"/replacement", waiting.Version, "", "blocked-refund-replacement", 11, 403)
	staff.do("PUT", ownerBlock, `{"blocked":false,"version":2}`, "unblock-paid-cancelled-patient", adminHeaders, 200)
	detail := readTestJSON[booking.Request](t, patient.do("GET", "/patient/appointment-requests/"+book.ID, "", "", owner, 200))
	if detail.RefundStatus != "waiting_unblock" || detail.Status != calendar.Cancelled {
		t.Fatalf("unblock made an automatic decision: %+v", detail)
	}
	alternative := refundPost(staff, doctorHeaders, staffRefund+"/decisions", waiting.Version, "patient_will_attend", "review-after-refund-unblock", 0, 200)
	if alternative.Status != "needs_alternative" {
		t.Fatalf("occupied former slot did not lead to replacement: %+v", alternative)
	}
	refundPost(patient, other, patientRefund+"/replacement", alternative.Version, "", "other-patient-tries-refund", 11, 404)
	refundPost(patient, owner, patientRefund+"/replacement", alternative.Version, "", "overlapping-refund-replacement", 14, 409)
	provisional := refundPost(patient, owner, patientRefund+"/replacement", alternative.Version, "", "select-refund-replacement", 11, 200)
	if provisional.Status != "replacement_pending" {
		t.Fatalf("patient selection finalized the refund: %+v", provisional)
	}
	assertSlot(book.ID, 11, calendar.PendingReview)
	manual(11, "refund-replacement-provisional-hold", 409)
	refundPost(patient, owner, patientRefund+"/replacement", alternative.Version, "", "select-refund-replacement", 11, 200)
	staff.do("PUT", ownerBlock, `{"blocked":true,"version":3}`, "block-provisional-refund-replacement", adminHeaders, 200)
	assertSlot(book.ID, 11, calendar.Cancelled)
	detail = readTestJSON[booking.Request](t, patient.do("GET", "/patient/appointment-requests/"+book.ID, "", "", owner, 200))
	if detail.Refund == nil || detail.Refund.Status != "waiting_unblock" {
		t.Fatalf("blocking a provisional replacement did not preserve the open refund: %+v", detail)
	}
	staff.do("PUT", ownerBlock, `{"blocked":false,"version":4}`, "unblock-provisional-refund-replacement", adminHeaders, 200)
	alternative = refundPost(staff, doctorHeaders, staffRefund+"/decisions", detail.Refund.Version,
		"patient_will_attend", "review-again-after-second-unblock", 0, 200)
	refundPost(patient, owner, patientRefund+"/replacement", alternative.Version, "", "select-fresh-refund-replacement", 11, 200)
	var provisionalChange booking.AppointmentResult
	if err := db.QueryRowContext(ctx, `SELECT x.id,x.version FROM refund_requests f JOIN appointment_changes x
		ON x.id=f.replacement_change_id WHERE f.id=$1`, refundID).Scan(&provisionalChange.ID, &provisionalChange.Version); err != nil {
		t.Fatal(err)
	}
	decideChange(&provisionalChange, "approve", "staff-finalizes-refund-replacement", 200)
	assertSlot(book.ID, 11, calendar.Confirmed)
	detail = readTestJSON[booking.Request](t, patient.do("GET", "/patient/appointment-requests/"+book.ID, "", "", owner, 200))
	if detail.Refund == nil || detail.Refund.ID != refundID || detail.Refund.Status != "rejected" || detail.Refund.Reason != "patient_will_attend" {
		t.Fatalf("staff decision did not close the same refund: %+v", detail)
	}

	post(staff, doctorHeaders, "/staff/appointments/"+book.ID+"/actions",
		map[string]any{"version": current(book.ID).Version, "action": "cancel", "reason": "doctor_cancelled"}, "cancel-restored-paid-visit", 200)
	detail = readTestJSON[booking.Request](t, patient.do("GET", "/patient/appointment-requests/"+book.ID, "", "", owner, 200))
	if detail.Refund == nil || detail.Refund.ID != refundID || detail.Refund.Status != "pending_review" {
		t.Fatalf("a new cancellation did not reopen the same refund: %+v", detail)
	}
	restored := refundPost(staff, doctorHeaders, staffRefund+"/decisions", detail.Refund.Version,
		"patient_will_attend", "refund-original-slot-is-free", 0, 200)
	if restored.Status != "rejected" {
		t.Fatalf("free original slot was not restored by staff: %+v", restored)
	}
	assertSlot(book.ID, 11, calendar.Confirmed)
	post(staff, doctorHeaders, "/staff/appointments/"+book.ID+"/actions",
		map[string]any{"version": current(book.ID).Version, "action": "cancel", "reason": "doctor_cancelled"}, "third-cancel-restored-visit", 200)
	manual(11, "fill-now-cancelled-refund-slot", 200)
	detail = readTestJSON[booking.Request](t, patient.do("GET", "/patient/appointment-requests/"+book.ID, "", "", owner, 200))
	alternative = refundPost(staff, doctorHeaders, staffRefund+"/decisions", detail.Refund.Version,
		"patient_will_attend", "staff-must-find-alternative", 0, 200)
	if alternative.Status != "needs_alternative" {
		t.Fatalf("staff choice did not require a replacement: %+v", alternative)
	}
	refundPost(staff, doctorHeaders, staffRefund+"/decisions", alternative.Version, "patient_will_attend", "staff-chooses-alternative", 13, 200)
	assertSlot(book.ID, 13, calendar.Confirmed)

	post(staff, doctorHeaders, "/staff/appointments/"+book.ID+"/actions",
		map[string]any{"version": current(book.ID).Version, "action": "cancel", "reason": "doctor_cancelled"}, "late-cancel-restored-visit", 200)
	detail = readTestJSON[booking.Request](t, patient.do("GET", "/patient/appointment-requests/"+book.ID, "", "", owner, 200))
	late := refundPost(staff, doctorHeaders, staffRefund+"/decisions", detail.Refund.Version,
		"late_cancellation", "explicit-late-cancellation-refusal", 0, 200)
	if late.Status != "rejected" || late.Reason != "late_cancellation" {
		t.Fatalf("manual late cancellation was not visible: %+v", late)
	}
	assertSlot(book.ID, 13, calendar.Cancelled)
	flushSMS(time.Now())
	for _, statusText := range []string{"تغییر کرد و زمان جدید تأیید شد", "تغییر زمان شما تأیید نشد", "درخواست لغو نوبت شما رد شد", "نوبت شما لغو شد"} {
		if !containsSMS(sms.messages, statusText) {
			t.Fatalf("missing appointment status SMS %q", statusText)
		}
	}

	booklet := createBooking(other, 15, true, "second-booking-booklet")
	post(staff, secretaryHeaders, "/staff/appointment-requests/"+booklet.ID+"/decisions",
		map[string]any{"version": booklet.Version, "action": "reject_booking", "reason": "time_full", "slot_id": startAt(16)},
		"replace-booking-and-confirm", 200)
	post(staff, adminHeaders, "/staff/appointments/"+booklet.ID+"/actions",
		map[string]any{"version": 1, "action": "cancel", "reason": "doctor_cancelled"}, "doctor-cancels-booklet", 200)
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM refund_requests f JOIN payment_attempts p
		ON p.id=f.payment_attempt_id WHERE p.appointment_request_id=$1`, booklet.ID).Scan(&refunds); err != nil || refunds != 0 {
		t.Fatalf("booklet cancellation produced %d refunds: %v", refunds, err)
	}
	staff.do("PUT", "/staff/patients/"+otherID+"/block-state", `{"blocked":true,"version":1}`, "block-manual-bookings", adminHeaders, 200)
	otherAppointments := readTestJSON[[]booking.Appointment](t, patient.do("GET", "/patient/appointments", "", "", other, 200))
	if len(otherAppointments) != 5 {
		t.Fatalf("manual and booklet history disappeared after blocking: %+v", otherAppointments)
	}
	limitedAppointments := "/patient/appointments/history?status=cancelled&limit=1"
	firstPage := readTestJSON[booking.RequestPage[booking.Appointment]](t, patient.do("GET", limitedAppointments, "", "", other, 200))
	nextPage := readTestJSON[booking.RequestPage[booking.Appointment]](t, patient.do("GET", limitedAppointments+"&cursor="+firstPage.NextCursor, "", "", other, 200))
	if len(firstPage.Items) != 1 || len(nextPage.Items) != 1 || firstPage.Items[0].ID == nextPage.Items[0].ID {
		t.Fatal("appointment history did not move to the next eligible record")
	}
	changesPage := "/patient/appointment-changes/history?limit=1"
	changesFirst := readTestJSON[booking.RequestPage[booking.AppointmentChange]](t, patient.do("GET", changesPage, "", "", owner, 200))
	changesNext := readTestJSON[booking.RequestPage[booking.AppointmentChange]](t, patient.do("GET", changesPage+"&cursor="+changesFirst.NextCursor, "", "", owner, 200))
	if len(changesFirst.Items) != 1 || len(changesNext.Items) != 1 || changesFirst.Items[0].ID == changesNext.Items[0].ID {
		t.Fatal("appointment change history did not move to the next eligible record")
	}
	for _, item := range otherAppointments {
		if item.Status != calendar.Cancelled {
			t.Fatalf("an appointment stayed active after blocking: %+v", item)
		}
	}
	var roles int
	if err := db.QueryRowContext(ctx, `SELECT count(DISTINCT actor_role) FROM appointment_operations WHERE actor_realm='staff'`).Scan(&roles); err != nil || roles != 4 {
		t.Fatalf("audit did not record all four staff roles: %d / %v", roles, err)
	}
	otherSession := strings.TrimPrefix(other["Cookie"], patientCookie+"=")
	if _, err := checkout.ApplyAppointmentAction(ctx, "patient", otherSession, "blocked-schedule-action",
		"appointment", booklet.ID, booking.AppointmentAction{Action: "cancel", Version: 1}); !errors.Is(err, identity.ErrAccountBlocked) {
		t.Fatalf("blocked patient can mutate appointments: %v", err)
	}
	const notifications = "/staff/notifications"
	var doctorNoticeID, adminNoticeID string
	for index, headers := range []map[string]string{doctorHeaders, assistantHeaders, secretaryHeaders, adminHeaders} {
		result := staff.do("GET", notifications, "", "", headers, 200)
		notices := readTestJSON[struct {
			Items []chat.StaffNotification `json:"items"`
		}](t, result)
		if strings.Contains(result.Body.String(), ownerID) {
			t.Fatal("appointment notification exposed the patient identifier")
		}
		counts := make(map[string]int)
		for _, notice := range notices.Items {
			if notice.Type != "appointment_request.changed" {
				continue
			}
			counts[notice.RequestType+":"+notice.RequestID]++
			if notice.ConversationID != "" || notice.ReadAt != nil {
				t.Fatalf("unexpected appointment notice projection: %+v", notice)
			}
			if notice.RequestID == book.ID {
				if index == 0 {
					doctorNoticeID = notice.ID
				}
				if index == 3 {
					adminNoticeID = notice.ID
				}
			}
		}
		for _, key := range []string{"booking:" + book.ID, "reschedule:" + first.ID, "cancel:" + request.ID} {
			if counts[key] != 1 {
				t.Fatalf("role %d received %d notices for %s", index, counts[key], key)
			}
		}
	}
	staff.do("PUT", notifications+"/"+doctorNoticeID+"/read", "", "", doctorHeaders, 200)
	adminNotices := readTestJSON[struct {
		Items []chat.StaffNotification `json:"items"`
	}](t,
		staff.do("GET", notifications, "", "", adminHeaders, 200))
	for _, item := range adminNotices.Items {
		if item.ID == adminNoticeID && item.ReadAt != nil {
			t.Fatal("doctor marked the superadmin's notice read")
		}
	}
	targetPath := "/staff/appointment-notice-targets/" + book.ID + "?type=booking"
	target := readTestJSON[booking.StaffRequestTarget](t, staff.do("GET", targetPath, "", "", adminHeaders, 200))
	if target.Status != "cancelled" {
		t.Fatalf("historical notification did not resolve: %+v", target)
	}
	staff.do("GET", "/staff/appointment-notice-targets/"+book.ID+"?type=cancel", "", "", adminHeaders, 404)

	t.Run("no-show follow-up", func(t *testing.T) {
		replacementOwnerID, replacementOwner := chatPatientFixture(t, accounts, "09000000325", "replacement-owner")
		_, paidOwner := chatPatientFixture(t, accounts, "09000000326", "missed-paid-owner")
		makePastVisit := func(patientID string, hoursAgo int) string {
			t.Helper()
			var id string
			start := time.Now().Add(-time.Duration(hoursAgo) * time.Hour)
			err := db.QueryRowContext(ctx, `WITH claim AS (
				INSERT INTO calendar_claims(id,doctor_id,service_code,starts_at,ends_at,status)
				VALUES(gen_random_uuid(),$1,'in_person_visit',$2,$3,'confirmed') RETURNING id
			) INSERT INTO appointments(id,patient_id,source) SELECT id,$4,'staff_manual' FROM claim RETURNING id`,
				doctor.ID, start, start.Add(time.Hour), patientID).Scan(&id)
			if err != nil {
				t.Fatal(err)
			}
			return id
		}
		mark := func(id, key string, headers map[string]string, status int) *booking.AppointmentResult {
			t.Helper()
			return post(staff, headers, "/staff/appointments/"+id+"/actions",
				map[string]any{"action": "no_show", "version": 1}, key, status)
		}
		previous := makePastVisit(ownerID, 48)
		competing := makePastVisit(replacementOwnerID, 51)
		missed := mark(previous, "first-no-show-action", assistantHeaders, 200)
		replayed := mark(previous, "first-no-show-action", assistantHeaders, 200)
		var count int
		err := db.QueryRowContext(ctx, `SELECT count(*) FROM appointment_no_show_followups WHERE appointment_id=$1`,
			previous).Scan(&count)
		if err != nil || *replayed != *missed || missed.Status != "no_show" || count != 1 {
			t.Fatalf("no-show did not preserve its idempotent follow-up: %d %v", count, err)
		}
		otherFollowUp := mark(competing, "second-no-show-action", secretaryHeaders, 200)
		visible := readTestJSON[booking.NoShowPage](t, staff.do("GET", "/staff/no-show-followups?pending=true", "", "", adminHeaders, 200))
		if len(visible.Items) != 2 || visible.Items[1].AppointmentID != previous || visible.Items[1].RefundID != "" {
			t.Fatal("unexpected pending no-show cases or automatic refund")
		}
		selection := "/patient/no-show-followups/" + missed.ID + "/selection"
		post(patient, owner, selection, map[string]any{"version": 1, "slot_id": startAt(10)}, "before-staff-opens-rebooking", 409)
		offer := post(staff, adminHeaders, "/staff/no-show-followups/"+missed.ID+"/decisions",
			map[string]any{"version": 1, "action": "offer_reschedule"}, "offer-patient-rebooking", 200)
		post(patient, replacementOwner, selection, map[string]any{"version": offer.Version, "slot_id": startAt(10)}, "another-patient-rebooking", 404)
		slot, err := time.Parse(time.RFC3339, startAt(10))
		if err != nil {
			t.Fatal(err)
		}
		rebooking := make(chan error, 2)
		var concurrent sync.WaitGroup
		concurrent.Go(func() {
			_, err := checkout.ApplyAppointmentAction(ctx, "patient", strings.TrimPrefix(owner["Cookie"], patientCookie+"="),
				"patient-races-no-show", "no_show", missed.ID,
				booking.AppointmentAction{Action: "reschedule", Version: offer.Version, Slot: &slot})
			rebooking <- err
		})
		concurrent.Go(func() {
			_, err := checkout.ApplyAppointmentAction(ctx, "staff", doctorSession, "staff-races-no-show", "no_show", otherFollowUp.ID,
				booking.AppointmentAction{Action: "reschedule", Version: 1, Slot: &slot})
			rebooking <- err
		})
		concurrent.Wait()
		win, conflict := 0, 0
		for range 2 {
			if err := <-rebooking; err == nil {
				win++
			} else if errors.Is(err, identity.ErrConflict) {
				conflict++
			} else {
				t.Fatal(err)
			}
		}
		if win != 1 || conflict != 1 {
			t.Fatal("competing no-show replacements did not preserve one available slot")
		}
		var replacements, preserved int
		err = db.QueryRowContext(ctx, `SELECT count(*) FILTER(WHERE r.status='confirmed'),
			count(*) FILTER(WHERE old.status='no_show') FROM appointment_no_show_followups n
			JOIN calendar_claims old ON old.id=n.appointment_id LEFT JOIN calendar_claims r ON r.id=n.replacement_id`).
			Scan(&replacements, &preserved)
		if err != nil || replacements != 1 || preserved != 2 {
			t.Fatalf("replacement was not confirmed or prior visits changed: %d %d %v", replacements, preserved, err)
		}
		paid := createBooking(paidOwner, 17, false, "start-paid-no-show-booking")
		post(staff, secretaryHeaders, "/staff/appointment-requests/"+paid.ID+"/decisions",
			map[string]any{"action": "approve", "version": paid.Version}, "approve-paid-no-show-booking", 200)
		mark(paid.ID, "cannot-mark-future-no-show", assistantHeaders, 409)
		if _, err := db.ExecContext(ctx, `UPDATE calendar_claims SET starts_at=$2,ends_at=$3 WHERE id=$1`,
			paid.ID, slot.AddDate(0, 0, -5), slot.AddDate(0, 0, -5).Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		paidFollowUp := mark(paid.ID, "mark-paid-no-show", assistantHeaders, 200)
		path := "/staff/no-show-followups/" + paidFollowUp.ID + "/decisions"
		offer = post(staff, doctorHeaders, path, map[string]any{"action": "offer_reschedule", "version": 1}, "offer-paid-rebooking", 200)
		result := post(staff, secretaryHeaders, path, map[string]any{"action": "refund", "version": offer.Version},
			"request-manual-no-show-refund", 200)
		post(patient, paidOwner, "/patient/no-show-followups/"+paidFollowUp.ID+"/selection",
			map[string]any{"version": result.Version, "slot_id": startAt(17)}, "cannot-transfer-in-refund-review", 409)
		page := readTestJSON[booking.NoShowPage](t, patient.do("GET", "/patient/no-show-followups", "", "", paidOwner, 200))
		if len(page.Items) != 1 || page.Items[0].RefundStatus != "pending_review" || page.Items[0].ReplacementID != "" {
			t.Fatal("explicit refund choice did not create an open manual review")
		}
		refundPost(staff, secretaryHeaders, "/staff/refund-requests/"+page.Items[0].RefundID+"/decisions", 1,
			"patient_will_attend", "reject-no-show-refund-without-reinstating", 0, 200)
		original := readTestJSON[booking.Appointment](t, patient.do("GET", "/patient/appointments/"+paid.ID, "", "", paidOwner, 200))
		if original.Status != calendar.NoShow {
			t.Fatal("refund review replaced or reopened the original missed appointment")
		}
	})

	t.Run("paid no-show deposit transfer", func(t *testing.T) {
		newSlot := func(hour int) time.Time {
			return time.Date(replacementDate.Year(), replacementDate.Month(), replacementDate.Day(), hour, 0, 0, 0, tehran)
		}
		preparePaid := func(patientHeaders map[string]string, previous time.Time, key string) (booking.Request, *booking.AppointmentResult) {
			t.Helper()
			paid := createBooking(patientHeaders, 17, false, "start-"+key)
			post(staff, secretaryHeaders, "/staff/appointment-requests/"+paid.ID+"/decisions",
				map[string]any{"action": "approve", "version": paid.Version}, "approve-"+key, 200)
			if _, err := db.ExecContext(ctx, `UPDATE calendar_claims SET starts_at=$2,ends_at=$3 WHERE id=$1`,
				paid.ID, previous, previous.Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
			missed := post(staff, assistantHeaders, "/staff/appointments/"+paid.ID+"/actions",
				map[string]any{"action": "no_show", "version": 1}, "mark-"+key, 200)
			return paid, missed
		}
		followUp := func(headers map[string]string, id string) booking.NoShowFollowUp {
			t.Helper()
			page := readTestJSON[booking.NoShowPage](t, patient.do("GET", "/patient/no-show-followups", "", "", headers, 200))
			for _, item := range page.Items {
				if item.ID == id {
					return item
				}
			}
			t.Fatalf("no-show follow-up %s missing from Requests", id)
			return booking.NoShowFollowUp{}
		}
		appointment := func(headers map[string]string, id string) booking.Appointment {
			t.Helper()
			return readTestJSON[booking.Appointment](t, patient.do("GET", "/patient/appointments/"+id, "", "", headers, 200))
		}
		type history struct{ appointment, request, claim, payment, track string }
		snapshot := func(requestID string) history {
			t.Helper()
			var h history
			err := db.QueryRowContext(ctx, `SELECT to_jsonb(a),to_jsonb(r),to_jsonb(c),to_jsonb(p),p.provider_id
				FROM appointments a JOIN appointment_requests r ON r.id=a.booking_request_id
				JOIN calendar_claims c ON c.id=a.id
				JOIN payment_attempts p ON p.appointment_request_id=r.id AND p.status='applied' WHERE a.id=$1`, requestID).
				Scan(&h.appointment, &h.request, &h.claim, &h.payment, &h.track)
			if err != nil {
				t.Fatal(err)
			}
			return h
		}
		checkFunding := func(paymentID, replacementID string) {
			t.Helper()
			var effectiveID string
			var transfers int
			if err := db.QueryRowContext(ctx, `SELECT
				(SELECT count(*) FROM no_show_deposit_transfers WHERE payment_attempt_id=$1),
				(SELECT appointment_id::text FROM appointment_deposit_payments WHERE payment_attempt_id=$1)`,
				paymentID).Scan(&transfers, &effectiveID); err != nil {
				t.Fatal(err)
			}
			if transfers != 1 || effectiveID != replacementID {
				t.Fatalf("expected one transfer to %s, got %d transfers and funding for %s", replacementID, transfers, effectiveID)
			}
		}

		paidOwnerID, paidOwner := chatPatientFixture(t, accounts, "09000000327", "deposit-transfer-owner")
		previous := newSlot(11).AddDate(0, 0, -8)
		paid, missed := preparePaid(paidOwner, previous, "deposit-transfer")
		before := snapshot(paid.ID)
		offers := followUp(paidOwner, missed.ID)
		if !offers.DepositPaid || !offers.CanReschedule || offers.RefundID != "" || offers.Status != "pending" {
			t.Fatalf("paid follow-up could not be selected by the patient: %+v", offers)
		}
		slotURL := "/patient/no-show-followups/" + missed.ID + "/slots?from=" + replacementDate.Format(time.DateOnly) +
			"&to=" + replacementDate.AddDate(0, 0, 1).Format(time.DateOnly)
		patient.do("GET", slotURL, "", "", paidOwner, 200)
		patient.do("GET", slotURL, "", "", other, 404)
		post(staff, doctorHeaders, "/staff/patients/"+paidOwnerID+"/manual-appointments",
			map[string]any{"doctor_id": doctor.ID, "slot_id": newSlot(9)}, "fill-paid-no-show-slot", 200)
		selection := "/patient/no-show-followups/" + missed.ID + "/selection"
		payload := map[string]any{"version": offers.Version, "slot_id": newSlot(9)}
		post(patient, paidOwner, selection, payload, "failed-paid-no-show-selection", 409)
		failed := followUp(paidOwner, missed.ID)
		var transfers, attemptsBefore int
		err := db.QueryRowContext(ctx, `SELECT
			(SELECT count(*) FROM no_show_deposit_transfers WHERE payment_attempt_id=$1),
			(SELECT count(*) FROM payment_attempts)`, paid.Payment.ID).Scan(&transfers, &attemptsBefore)
		if err != nil || transfers != 0 || failed.Version != offers.Version || failed.ReplacementID != "" ||
			failed.RefundID != "" || !failed.CanReschedule || snapshot(paid.ID) != before {
			t.Fatalf("failed capacity allocation changed the paid follow-up: %+v, transfers=%d, err=%v", failed, transfers, err)
		}

		payload["slot_id"] = newSlot(10)
		success := post(patient, paidOwner, selection, payload, "confirm-paid-no-show-selection", 200)
		retry := post(patient, paidOwner, selection, payload, "confirm-paid-no-show-selection", 200)
		if *success != *retry || success.Status != "rescheduled" {
			t.Fatalf("selection was not confirmed idempotently: %+v %+v", success, retry)
		}
		completed := followUp(paidOwner, missed.ID)
		replacement := appointment(paidOwner, completed.ReplacementID)
		if replacement.Status != calendar.Confirmed || replacement.Version != 1 || !replacement.StartsAt.Equal(newSlot(10)) ||
			replacement.NoShowOrigin != paid.ID || replacement.DepositID != paid.Payment.ID ||
			completed.TransferredAt == nil || replacement.TransferredAt == nil ||
			!completed.TransferredAt.Equal(*replacement.TransferredAt) ||
			appointment(paidOwner, paid.ID).Status != calendar.NoShow {
			t.Fatalf("incorrect paid replacement or original visit: %+v %+v", replacement, completed)
		}
		var auditedAt time.Time
		err = db.QueryRowContext(ctx, `SELECT op.occurred_at FROM no_show_deposit_transfers t
			JOIN appointment_operations op USING(actor_realm,actor_id,request_key)
			WHERE t.replacement_id=$1 AND op.target_id=$2 AND op.status_after='rescheduled'
				AND op.request_key='confirm-paid-no-show-selection' AND op.actor_realm='patient'
				AND op.payload->>'action'='reschedule'`, replacement.ID, missed.ID).Scan(&auditedAt)
		if err != nil || !auditedAt.Equal(*replacement.TransferredAt) {
			t.Fatalf("incorrect transfer audit: %v %v", auditedAt, err)
		}
		staffDecision := "/staff/no-show-followups/" + missed.ID + "/decisions"
		post(staff, secretaryHeaders, staffDecision, map[string]any{"action": "refund", "version": success.Version},
			"cannot-refund-transferred-no-show", 409)
		patient.do("POST", "/patient/appointment-requests/"+replacement.ID+"/payment-attempts", "{}",
			"cannot-pay-for-replacement", paidOwner, 404)
		originalPayment := readTestJSON[booking.Request](t, patient.do("POST", "/patient/appointment-requests/"+paid.ID+"/payment-attempts",
			"{}", "cannot-pay-original-again", paidOwner, 200))
		if !originalPayment.Paid || originalPayment.Payment == nil || originalPayment.Payment.ID != paid.Payment.ID {
			t.Fatalf("the original payment attempt was not retained: %+v", originalPayment)
		}
		for range 2 {
			patient.do("GET", "/patient/payments/zibal/callback?trackId="+before.track, "", "", paidOwner, 303)
		}
		checkFunding(paid.Payment.ID, replacement.ID)
		var attemptsAfter int
		err = db.QueryRowContext(ctx, `SELECT count(*) FROM payment_attempts`).Scan(&attemptsAfter)
		if err != nil || attemptsAfter != attemptsBefore || snapshot(paid.ID) != before || fake.checks[before.track] != 1 {
			t.Fatalf("transfer or callback changed the original payment or visit: attempts=%d, err=%v", attemptsAfter, err)
		}

		post(staff, secretaryHeaders, "/staff/appointments/"+replacement.ID+"/actions",
			map[string]any{"action": "cancel", "reason": "doctor_cancelled", "version": replacement.Version}, "cancel-paid-replacement", 200)
		var refundID string
		err = db.QueryRowContext(ctx, `SELECT id FROM refund_requests
			WHERE payment_attempt_id=$1 AND reason='cancelled_by_doctor'`, paid.Payment.ID).Scan(&refundID)
		if err != nil {
			t.Fatal(err)
		}
		refundPost(staff, secretaryHeaders, "/staff/refund-requests/"+refundID+"/decisions", 1,
			"patient_will_attend", "restore-replacement-not-original", 0, 200)
		if appointment(paidOwner, replacement.ID).Status != calendar.Confirmed || snapshot(paid.ID) != before {
			t.Fatal("refund review did not restore the replacement visit independently of the original")
		}
		secondMiss := previous.AddDate(0, 0, 1)
		if _, err := db.ExecContext(ctx, `UPDATE calendar_claims SET starts_at=$2,ends_at=$3 WHERE id=$1`,
			replacement.ID, secondMiss, secondMiss.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		replacement = appointment(paidOwner, replacement.ID)
		second := post(staff, assistantHeaders, "/staff/appointments/"+replacement.ID+"/actions",
			map[string]any{"action": "no_show", "version": replacement.Version}, "mark-replacement-no-show", 200)
		post(patient, paidOwner, "/patient/no-show-followups/"+second.ID+"/selection",
			map[string]any{"version": 1, "slot_id": newSlot(10)}, "cannot-transfer-a-second-time", 409)
		post(staff, secretaryHeaders, "/staff/no-show-followups/"+second.ID+"/decisions",
			map[string]any{"action": "refund", "version": 1}, "refund-after-second-no-show", 200)
		if item := followUp(paidOwner, second.ID); item.RefundID != refundID || item.RefundStatus != "pending_review" {
			t.Fatalf("replacement refund was not linked to the original payment: %+v", item)
		}
		checkFunding(paid.Payment.ID, replacement.ID)

		racingOwnerID, racingOwner := chatPatientFixture(t, accounts, "09000000328", "deposit-race-owner")
		racing, racingMiss := preparePaid(racingOwner, previous.AddDate(0, 0, -1), "deposit-race")
		outcomes := make(chan error, 2)
		start := make(chan struct{})
		var race sync.WaitGroup
		for i, actor := range []struct{ realm, session string }{
			{"patient", strings.TrimPrefix(racingOwner["Cookie"], patientCookie+"=")},
			{"staff", doctorSession},
		} {
			race.Go(func() {
				slot := newSlot(11 + i)
				<-start
				_, err := checkout.ApplyAppointmentAction(ctx, actor.realm, actor.session, fmt.Sprintf("race-paid-transfer-%d", i),
					"no_show", racingMiss.ID, booking.AppointmentAction{Action: "reschedule", Version: 1, Slot: &slot})
				outcomes <- err
			})
		}
		close(start)
		race.Wait()
		win, stale := 0, 0
		for range 2 {
			switch err := <-outcomes; {
			case err == nil:
				win++
			case errors.Is(err, identity.ErrStaleVersion):
				stale++
			default:
				t.Fatal(err)
			}
		}
		racingResult := followUp(racingOwner, racingMiss.ID)
		var claims int
		err = db.QueryRowContext(ctx, `SELECT count(*) FROM calendar_claims WHERE doctor_id=$1
			AND starts_at IN ($2,$3) AND status='confirmed'`, doctor.ID, newSlot(11), newSlot(12)).Scan(&claims)
		if err != nil || win != 1 || stale != 1 || claims != 1 || racingResult.Status != "rescheduled" {
			t.Fatalf("competing requests did not reserve exactly one replacement: win=%d stale=%d claims=%d %v", win, stale, claims, err)
		}
		checkFunding(racing.Payment.ID, racingResult.ReplacementID)
		staff.do("PUT", "/staff/patients/"+racingOwnerID+"/block-state", `{"blocked":true,"version":1}`,
			"block-patient-with-transferred-deposit", adminHeaders, 200)
		err = db.QueryRowContext(ctx, `SELECT count(*) FROM refund_requests
			WHERE payment_attempt_id=$1 AND reason='cancelled_while_blocked'`, racing.Payment.ID).Scan(&claims)
		if err != nil || claims != 1 || appointment(racingOwner, racingResult.ReplacementID).Status != calendar.Cancelled ||
			appointment(racingOwner, racing.ID).Status != calendar.NoShow {
			t.Fatalf("blocking did not cancel and refund the funded replacement: refund count=%d, err=%v", claims, err)
		}
	})
}
