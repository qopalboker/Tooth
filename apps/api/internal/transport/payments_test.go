package transport

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strconv"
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

type fakePaymentGateway struct {
	mu       sync.Mutex
	orders   map[string]string
	received map[string]bool
	checks   map[string]int
}

func (f *fakePaymentGateway) Create(_ context.Context, order string, amount int64) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if amount != 200000 {
		return "", fmt.Errorf("unexpected amount")
	}
	id := strconv.Itoa(12001 + len(f.orders))
	f.orders[id] = order
	return id, nil
}

func (*fakePaymentGateway) PaymentURL(id string) (string, error) {
	return "https://gateway.fixture.invalid/start/" + id, nil
}

func (f *fakePaymentGateway) Check(_ context.Context, id, order string, amount int64) (payments.Verification, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checks[id]++
	if f.orders[id] != order || amount != 200000 {
		return payments.Verification{}, fmt.Errorf("verification did not reuse the stored order")
	}
	if f.received[id] {
		return payments.Verification{Received: true, BankReference: "reference-" + id}, nil
	}
	return payments.Verification{}, nil
}

func (f *fakePaymentGateway) pay(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.received[id] = true
}

func TestAppointmentPaymentLifecycle(t *testing.T) {
	testAppointmentPaymentLifecycle(t, nil)
}

func testAppointmentPaymentLifecycle(t *testing.T, verifyBackup func(*sql.DB)) {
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
	const password = "synthetic-payments-test-password"
	if err := identity.BootstrapStaff(ctx, db, "payments-admin", password); err != nil {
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
	admin, adminHeaders := login("payments-admin")
	doctor, err := createActiveStaffFixture(ctx, db, accounts, admin, identity.StaffAccountInput{
		Username: "payments-doctor", Password: password, Role: identity.Doctor,
	})
	if err != nil {
		t.Fatal(err)
	}
	doctorSession, doctorHeaders := login(doctor.Username)
	helper, err := createActiveStaffFixture(ctx, db, accounts, admin, identity.StaffAccountInput{
		Username: "payments-assistant", Password: password, Role: identity.Assistant,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, helperHeaders := login(helper.Username)
	secretary, err := createActiveStaffFixture(ctx, db, accounts, admin, identity.StaffAccountInput{
		Username: "payments-secretary", Password: password, Role: identity.Secretary,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, secretaryHeaders := login(secretary.Username)
	tehran, err := time.LoadLocation("Asia/Tehran")
	if err != nil {
		t.Fatal(err)
	}
	date := time.Now().In(tehran).AddDate(0, 0, 1)
	_, err = schedule.Save(ctx, admin, "payments-test-schedule", calendar.Update{
		Version: 1, DefaultDurationMinutes: 60, Rules: []calendar.Rule{},
		Exceptions: []calendar.Exception{{Date: date.Format(time.DateOnly), Windows: []calendar.Window{{Start: "09:00", End: "17:00"}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	ownerID, owner := chatPatientFixture(t, accounts, "09000000321", "payments-owner")
	otherID, other := chatPatientFixture(t, accounts, "09000000322", "payments-other")
	const summaries = "/patient/booking-attempts"
	const requests = "/patient/appointment-requests/"
	const callback = "/patient/payments/zibal/callback"
	eligibility := func(headers map[string]string, tooth int) string {
		t.Helper()
		body := fmt.Sprintf(`{"tooth_selection":"selected","tooth_ids":[%d],
			"issue_type":"tooth_pain","description":"","consent_version":"consultation-v1","consent_locale":"en","consented":true}`, tooth)
		key := fmt.Sprintf("payment-eligibility-%d", tooth)
		thread := readTestJSON[chat.ConsultationOutcome](t, patient.do("POST", "/patient/consultations", body, key, headers, 201))
		path := "/staff/conversations/" + thread.ConversationID + "/visit-eligibility"
		return readTestJSON[booking.Eligibility](t, staff.do("PUT", path,
			fmt.Sprintf(`{"version":1,"doctor_id":%q}`, doctor.ID), key, doctorHeaders, 200)).ID
	}
	summary := func(headers map[string]string, eligible string, hour int, booklet bool) string {
		t.Helper()
		slot := time.Date(date.Year(), date.Month(), date.Day(), hour, 0, 0, 0, tehran).Format(time.RFC3339)
		data := fmt.Sprintf(`{"eligibility_id":%q,"slot_id":%q,"has_booklet":%t}`, eligible, slot, booklet)
		return readTestJSON[booking.Attempt](t, patient.do("POST", summaries, data,
			fmt.Sprintf("summary-%s-%d", eligible, hour), headers, 200)).ID
	}
	post := func(headers map[string]string, path, body string, status int) booking.Request {
		t.Helper()
		response := patient.do("POST", path, body, "payment-lifecycle-key", headers, status)
		if status != 200 {
			return booking.Request{}
		}
		return readTestJSON[booking.Request](t, response)
	}
	read := func(id string, headers map[string]string) booking.Request {
		t.Helper()
		return readTestJSON[booking.Request](t, patient.do("GET", requests+id, "", "", headers, 200))
	}
	reserve := func(headers map[string]string, summaryID string) booking.Request {
		return post(headers, summaries+"/"+summaryID+"/finalize", "{}", 200)
	}
	start := func(headers map[string]string, id string) booking.Request {
		return post(headers, requests+id+"/payment-attempts", "{}", 200)
	}
	redirect := func(headers map[string]string, paymentID string) string {
		t.Helper()
		res := patient.do("GET", "/patient/payment-attempts/"+paymentID+"/redirect", "", "", headers, http.StatusSeeOther)
		return res.Header().Get("Location")
	}
	exec := func(statement string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, statement, args...); err != nil {
			t.Fatal(err)
		}
	}
	holdLeft := func(id string, remaining time.Duration) {
		t.Helper()
		expiry := time.Now().Add(remaining).Truncate(time.Microsecond)
		exec(`UPDATE appointment_requests SET created_at=$2,hold_expires_at=$3 WHERE id=$1`, id, expiry.Add(-15*time.Minute), expiry)
		exec(`UPDATE calendar_claims SET expires_at=$2 WHERE id=$1`, id, expiry)
	}

	ownerElig := eligibility(owner, 11)
	otherElig := eligibility(other, 21)
	first := summary(owner, ownerElig, 9, false)
	secondAtSameTime := summary(other, otherElig, 9, true)
	a := reserve(owner, first)
	if a.Status != calendar.PaymentHold || a.HoldUntil == nil || time.Until(*a.HoldUntil) < 14*time.Minute {
		t.Fatalf("missing new 15-minute hold: %+v", a)
	}
	var beforeVerify int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM patient_sms_jobs WHERE patient_id=$1`, ownerID).
		Scan(&beforeVerify); err != nil || beforeVerify != 0 {
		t.Fatalf("reserved or initiated payment scheduled SMS before Verify: jobs=%d, err=%v", beforeVerify, err)
	}
	if dup := reserve(owner, first); dup.ID != a.ID || !dup.HoldUntil.Equal(*a.HoldUntil) {
		t.Fatalf("refresh extended or duplicated the hold: %+v", dup)
	}
	post(other, summaries+"/"+secondAtSameTime+"/finalize", "{}", 409)
	patient.do("GET", requests+a.ID, "", "", other, 404)
	patient.do("POST", requests+a.ID+"/payment-attempts", "{}", "payment-no-csrf-key",
		map[string]string{"Cookie": owner["Cookie"]}, 403)

	firstPayment := start(owner, a.ID)
	if firstPayment.Payment == nil || firstPayment.Payment.Status != "ready" || firstPayment.Payment.RedirectUntil != nil {
		t.Fatalf("unexpected first session: %+v", firstPayment)
	}
	firstID := firstPayment.Payment.ID
	if target := redirect(owner, firstID); !strings.HasSuffix(target, "/12001") {
		t.Fatalf("unexpected redirect: %s", target)
	}
	deadline := read(a.ID, owner).Payment.RedirectUntil
	if deadline == nil || time.Until(*deadline) > 10*time.Minute || time.Until(*deadline) < 9*time.Minute {
		t.Fatalf("unexpected gateway deadline: %v", deadline)
	}
	redirect(owner, firstID)
	if replay := start(owner, a.ID); replay.Payment.ID != firstID || !replay.Payment.RedirectUntil.Equal(*deadline) ||
		!replay.HoldUntil.Equal(*a.HoldUntil) {
		t.Fatalf("refresh or repeated start changed the attempt: %+v", replay)
	}
	patient.do("GET", callback+"?trackId=12001&status=3&success=0", "", "", owner, 303)
	pending := read(a.ID, owner)
	if !pending.CanRetry || !pending.Unresolved || pending.Paid || pending.Status != calendar.PaymentHold {
		t.Fatalf("uncertain callback result changed capacity or blocked retry: %+v", pending)
	}

	t.Run("patient doctor display never exposes the login username", func(t *testing.T) {
		const display = "دکتر نمونه"
		route := "/staff/accounts/" + doctor.ID
		assertPublic := func(want string) {
			t.Helper()
			detail := patient.do("GET", requests+a.ID, "", "", owner, 200)
			if strings.Contains(detail.Body.String(), doctor.Username) ||
				readTestJSON[booking.Request](t, detail).Doctor != want {
				t.Fatal("patient request exposed a login name or lacked the configured display name")
			}
			list := patient.do("GET", strings.TrimSuffix(requests, "/"), "", "", owner, 200)
			if strings.Contains(list.Body.String(), doctor.Username) {
				t.Fatal("patient list exposed a login name")
			}
		}
		assertPublic("")
		staff.do("PATCH", route, fmt.Sprintf(`{"doctor_display_name":%q}`, doctor.Username), "", adminHeaders, 422)
		staff.do("PATCH", route, fmt.Sprintf(`{"doctor_display_name":%q}`, display), "", helperHeaders, 403)
		staff.do("PATCH", route, fmt.Sprintf(`{"doctor_display_name":%q}`, display), "", adminHeaders, 200)
		assertPublic(display)
		staff.do("PATCH", route, `{"doctor_display_name":""}`, "", adminHeaders, 200)
		assertPublic("")
	})

	ambiguous := readTestJSON[booking.PaymentReviewPage](t, staff.do("GET", "/staff/payment-reviews", "", "", doctorHeaders, 200))
	if len(ambiguous.Items) != 1 || ambiguous.Items[0].ProviderID != "12001" || ambiguous.Items[0].Refund != nil {
		t.Fatalf("ambiguous payment was not visible for staff review: %+v", ambiguous)
	}
	staff.do("GET", "/staff/payment-reviews", "", "", nil, 401)
	for _, headers := range []map[string]string{helperHeaders, secretaryHeaders, adminHeaders} {
		page := readTestJSON[booking.PaymentReviewPage](t, staff.do("GET", "/staff/payment-reviews", "", "", headers, 200))
		if len(page.Items) != len(ambiguous.Items) {
			t.Fatal("appointment management roles did not receive the same review queue")
		}
	}

	holdLeft(a.ID, time.Minute)
	paymentResults := make(chan booking.Request, 2)
	failures := make(chan error, 2)
	session := strings.TrimPrefix(owner["Cookie"], patientCookie+"=")
	var retries sync.WaitGroup
	for range 2 {
		retries.Go(func() {
			result, err := checkout.StartPayment(ctx, session, a.ID, &firstID)
			paymentResults <- result
			failures <- err
		})
	}
	retries.Wait()
	for range 2 {
		if err := <-failures; err != nil {
			t.Fatal(err)
		}
		if result := <-paymentResults; result.Payment == nil {
			t.Fatal("retry lost the reserved attempt")
		}
	}
	latest := read(a.ID, owner)
	if latest.Payment.ID == firstID || len(fake.orders) != 2 {
		t.Fatalf("retry did not preserve the old attempt or created extra sessions: %+v", latest)
	}
	if target := redirect(owner, firstID); !strings.Contains(target, "/portal/requests") {
		t.Fatalf("superseded attempt returned to provider: %s", target)
	}
	redirect(owner, latest.Payment.ID)
	latest = read(a.ID, owner)
	if !latest.Payment.RedirectUntil.Equal(*latest.HoldUntil) {
		t.Fatalf("the gateway deadline outlived the hold: %+v", latest.Payment)
	}

	holdLeft(a.ID, -time.Second)
	if err := checkout.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	post(owner, requests+a.ID+"/payment-attempts", `{"previous_payment_attempt_id":"`+latest.Payment.ID+`"}`, 410)
	b := reserve(other, secondAtSameTime)
	if b.Status != calendar.PendingReview || b.DepositToman != 0 {
		t.Fatalf("released capacity was not allocated to the booklet request: %+v", b)
	}
	fake.pay("12001")
	exec(`UPDATE payment_attempts SET check_after=clock_timestamp() WHERE id=$1`, firstID)
	for range 2 {
		retries.Go(func() {
			_, err := checkout.Callback(ctx, "zibal", "12001", "")
			failures <- err
		})
	}
	retries.Wait()
	for range 2 {
		if err := <-failures; err != nil {
			t.Fatal(err)
		}
	}
	if expired := read(a.ID, owner); expired.Status != calendar.Expired || !expired.Paid || expired.CanRetry {
		t.Fatalf("late Verify consumed capacity or hid the payment: %+v", expired)
	}
	settings, err := payments.NewSettings(db, accounts, "", map[string]payments.ProviderSettings{
		"zibal": payments.ZibalSettings(sandboxCallbackURL),
	})
	if err != nil {
		t.Fatal(err)
	}
	if status, err := settings.Read(ctx, admin, "zibal"); err != nil || status.LastSandboxVerifiedAt != nil {
		t.Fatal("a verified payment without Sandbox evidence counted as a Sandbox check")
	}
	exec(`UPDATE payment_attempts SET sandbox_verified=true WHERE id=$1`, firstID)
	if status, err := settings.Read(ctx, admin, "zibal"); err != nil || status.LastSandboxVerifiedAt == nil {
		t.Fatal("verified Sandbox evidence was not reflected in settings")
	}
	var outcome string
	var tracked int
	if err := db.QueryRowContext(ctx, `SELECT status,(SELECT count(*) FROM payment_attempts
		WHERE appointment_request_id=$2 AND provider_id IS NOT NULL) FROM payment_attempts WHERE id=$1`, firstID, a.ID).
		Scan(&outcome, &tracked); err != nil || outcome != "needs_refund" || tracked != 2 || fake.checks["12001"] != 2 {
		t.Fatalf("lost payment evidence or verified a duplicate callback: %s / %d / %v / %v", outcome, tracked, fake.checks, err)
	}

	c := reserve(owner, summary(owner, ownerElig, 10, false))
	cp := start(owner, c.ID)
	redirect(owner, cp.Payment.ID)
	post(owner, requests+c.ID+"/cancel-payment", `{"confirmed":false}`, 422)
	if read(c.ID, owner).Status != calendar.PaymentHold {
		t.Fatal("unconfirmed cancellation released capacity")
	}
	if cancel := post(owner, requests+c.ID+"/cancel-payment", `{"confirmed":true}`, 200); cancel.Status != calendar.Cancelled {
		t.Fatalf("confirmed cancellation did not release capacity: %+v", cancel)
	}
	post(owner, requests+c.ID+"/cancel-payment", `{"confirmed":true}`, 200)
	fake.pay("12003")
	patient.do("GET", callback+"?trackId=12003", "", "", owner, 303)
	if cancelled := read(c.ID, owner); !cancelled.Paid || cancelled.Status != calendar.Cancelled {
		t.Fatalf("successful payment revived a cancelled request: %+v", cancelled)
	}

	d := reserve(owner, summary(owner, ownerElig, 11, false))
	dp := start(owner, d.ID)
	redirect(owner, dp.Payment.ID)
	exec(`UPDATE payment_attempts SET redirected_at=clock_timestamp()-interval '10 minutes' WHERE id=$1`, dp.Payment.ID)
	if target := redirect(owner, dp.Payment.ID); !strings.Contains(target, "/portal/requests") {
		t.Fatalf("expired gateway window reopened: %s", target)
	}
	if pending := read(d.ID, owner); !pending.CanRetry || pending.Status != calendar.PaymentHold {
		t.Fatalf("ending the gateway window released the 15 minute hold: %+v", pending)
	}
	dpRetry := post(owner, requests+d.ID+"/payment-attempts", `{"previous_payment_attempt_id":"`+dp.Payment.ID+`"}`, 200)
	redirect(owner, dpRetry.Payment.ID)
	fake.pay("12004")
	fake.pay("12005")
	exec(`UPDATE payment_attempts SET check_after=clock_timestamp() WHERE id IN ($1,$2)`, dp.Payment.ID, dpRetry.Payment.ID)
	if err := checkout.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	patient.do("GET", callback+"?trackId=12004", "", "", owner, 303)
	patient.do("GET", callback+"?trackId=12005", "", "", owner, 303)
	if paid := read(d.ID, owner); !paid.Paid || paid.Status != calendar.PendingReview || paid.CanRetry ||
		paid.RefundStatus != "pending_review" {
		t.Fatalf("valid payments did not produce one booking and one review: %+v", paid)
	}
	var applied, unapplied int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE status='applied'),
		count(*) FILTER (WHERE status='needs_refund') FROM payment_attempts WHERE appointment_request_id=$1`, d.ID).
		Scan(&applied, &unapplied); err != nil || applied != 1 || unapplied != 1 {
		t.Fatalf("double payment handling: applied=%d unapplied=%d err=%v", applied, unapplied, err)
	}
	items := readTestJSON[[]booking.ReviewRequest](t, staff.do("GET", "/staff/appointment-requests", "", "", helperHeaders, 200))
	if len(items) != 2 || items[0].ID != b.ID || items[1].ID != d.ID {
		t.Fatalf("staff queue did not include both eligible booking types: %+v", items)
	}
	extra := reserve(other, summary(other, eligibility(other, 22), 12, true))
	exec(`UPDATE calendar_claims SET expires_at=clock_timestamp()-interval '1 second' WHERE id=$1`, extra.ID)
	if expired := read(extra.ID, other); expired.Status != calendar.Expired {
		t.Fatal("an unreviewed booklet booking did not expire")
	}
	recordPathForPatient := "/staff/patients/" + otherID + "/appointment-requests"
	staff.do("GET", recordPathForPatient, "", "", helperHeaders, 403)
	history := readTestJSON[[]booking.BookingRecord](t, staff.do("GET", recordPathForPatient, "", "", doctorHeaders, 200))
	if len(history) != 2 || history[0].ID != extra.ID || history[0].Status != calendar.Expired ||
		history[0].ConversationID == "" || history[1].ID != b.ID {
		t.Fatalf("record did not preserve the expired request and its conversation: %+v", history)
	}
	active := readTestJSON[[]booking.ReviewRequest](t, staff.do("GET", "/staff/appointment-requests", "", "", doctorHeaders, 200))
	if len(active) != 2 {
		t.Fatalf("expired booking remained in the active queue: %+v", active)
	}

	staff.do("GET", "/staff/appointment-requests", "", "", adminHeaders, 200)
	staff.do("PUT", "/staff/patients/"+otherID+"/block-state", `{"blocked":true,"version":1}`, "block-payment-fixture", adminHeaders, 200)
	if blocked := read(b.ID, other); blocked.Status != calendar.Cancelled {
		t.Fatalf("account block did not release the pending booklet request: %+v", blocked)
	}
	staff.do("PUT", "/staff/patients/"+ownerID+"/block-state", `{"blocked":true,"version":1}`, "block-paid-request-fixture", adminHeaders, 200)
	if blocked := read(d.ID, owner); blocked.Status != calendar.Cancelled || blocked.RefundStatus != "pending_review" {
		t.Fatalf("account block did not record the paid request for refund: %+v", blocked)
	}
	reviews := readTestJSON[booking.PaymentReviewPage](t, staff.do("GET", "/staff/payment-reviews", "", "", doctorHeaders, 200))
	refunds := make(map[string]*booking.Refund)
	for _, item := range reviews.Items {
		if item.Refund == nil {
			continue
		}
		if item.AmountToman != 200000 || item.RequestID == b.ID || item.BankReference == "" {
			t.Fatalf("incorrect source for refund: %+v", item)
		}
		refunds[item.ProviderID] = item.Refund
	}
	if len(refunds) != 4 || refunds["12001"] == nil || refunds["12003"] == nil || refunds["12004"] == nil || refunds["12005"] == nil {
		t.Fatalf("late, extra and cancelled paid attempts must have exactly one refund each: %+v", reviews)
	}
	refund := refunds["12001"]
	staff.do("POST", "/staff/refund-requests/"+refund.ID+"/decisions",
		`{"version":1,"reason":"patient_will_attend"}`, "late-track-cannot-reinstate", doctorHeaders, 409)

	approvePath := "/staff/refund-requests/" + refund.ID + "/approve"
	recordPath := "/staff/refund-requests/" + refund.ID + "/manual-completion"
	const recordPayload = `{"date":"2026-12-03","time":"14:12","comment":"Synthetic manual record"}`
	staff.do("POST", recordPath, recordPayload, "refund-record-too-early", doctorHeaders, 409)
	staff.do("POST", approvePath, "{}", "refund-missing-csrf", map[string]string{"Cookie": doctorHeaders["Cookie"]}, 403)
	approved := readTestJSON[booking.Refund](t, staff.do("POST", approvePath, "{}", "refund-approve-test", helperHeaders, 200))
	if approved.Status != "approved_awaiting_manual_record" {
		t.Fatalf("refund was not approved: %+v", approved)
	}
	staff.do("POST", approvePath, "{}", "refund-approve-test", helperHeaders, 200)
	for track, headers := range map[string]map[string]string{"12003": doctorHeaders, "12004": secretaryHeaders, "12005": adminHeaders} {
		staff.do("POST", "/staff/refund-requests/"+refunds[track].ID+"/approve", "{}", "refund-role-approval-"+track, headers, 200)
	}
	staff.do("POST", recordPath, `{"date":"2026-12-03","time":"14:12","amount_toman":100}`, "refund-forged-amount", doctorHeaders, 400)
	staff.do("POST", recordPath, `{"date":"2026-12-03","time":"29:00"}`, "refund-invalid-time", doctorHeaders, 422)
	for _, key := range []string{"refund-manual-action-first", "refund-manual-action-second"} {
		retries.Go(func() {
			_, err := checkout.RecordRefund(ctx, doctorSession, refund.ID, key,
				booking.ManualRefund{Date: "2026-12-03", Time: "14:12", Comment: "Synthetic manual record"})
			failures <- err
		})
	}
	retries.Wait()
	var wrote, conflicted int
	for range 2 {
		switch err := <-failures; err {
		case nil:
			wrote++
		case identity.ErrConflict:
			conflicted++
		default:
			t.Fatal(err)
		}
	}
	if wrote != 1 || conflicted != 1 {
		t.Fatalf("manual record was not serialized: wrote %d conflict %d", wrote, conflicted)
	}
	var persistedKey string
	if err := db.QueryRowContext(ctx, `SELECT request_key FROM refund_request_actions
		WHERE refund_request_id=$1 AND action='manual_completion'`, refund.ID).Scan(&persistedKey); err != nil {
		t.Fatal(err)
	}
	completed := readTestJSON[booking.Refund](t, staff.do("POST", recordPath, recordPayload, persistedKey, doctorHeaders, 200))
	if completed.Status != "completed" || completed.RefundedAt == nil ||
		completed.RefundedAt.UTC().Format(time.RFC3339) != "2026-12-03T10:42:00Z" {
		t.Fatalf("manual report did not preserve the edited Tehran time: %+v", completed)
	}
	if disposed := read(a.ID, owner); disposed.Status != calendar.Expired || disposed.RefundStatus != "completed" {
		t.Fatalf("refund completion changed the booking or stayed hidden from the patient: %+v", disposed)
	}

	staff.do("PUT", "/staff/patients/"+ownerID+"/block-state", `{"blocked":false,"version":2}`, "unblock-sms-rejection-fixture", adminHeaders, 200)
	exec(`UPDATE patients SET locale='en' WHERE id=$1`, ownerID)
	toDecline := reserve(owner, summary(owner, eligibility(owner, 14), 16, true))
	staff.do("POST", "/staff/appointment-requests/"+toDecline.ID+"/decisions", fmt.Sprintf(
		`{"version":%d,"action":"reject_booking","reason":"doctor_cancelled"}`, toDecline.Version), "decline-booking-sms", helperHeaders, 200)
	now := time.Now()
	sms := &testSMS{now: now, accepted: map[int64]time.Time{}}
	drainTestSMS(t, notifications.NewWorker(db, sms), now)
	for _, statusText := range []string{"Your booking request was declined and cancelled.", "Your booking request was cancelled.", "درخواست رزرو شما لغو شد."} {
		if !containsSMS(sms.messages, statusText) {
			t.Fatalf("missing booking status SMS %q", statusText)
		}
	}
	if verifyBackup != nil {
		verifyBackup(db)
	}
}
