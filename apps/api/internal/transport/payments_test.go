package transport

import (
	"context"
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
	doctor, err := accounts.CreateStaff(ctx, admin, identity.StaffAccountInput{
		Username: "payments-doctor", Password: password, Role: identity.Doctor,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, doctorHeaders := login(doctor.Username)
	helper, err := accounts.CreateStaff(ctx, admin, identity.StaffAccountInput{
		Username: "payments-assistant", Password: password, Role: identity.Assistant,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, helperHeaders := login(helper.Username)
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
	_, owner := chatPatientFixture(t, accounts, "09000000321", "payments-owner")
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
	fake.pay("12004")
	exec(`UPDATE payment_attempts SET check_after=clock_timestamp() WHERE id=$1`, dp.Payment.ID)
	if err := checkout.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	patient.do("GET", callback+"?trackId=12004", "", "", owner, 303)
	if paid := read(d.ID, owner); !paid.Paid || paid.Status != calendar.PendingReview || paid.CanRetry {
		t.Fatalf("valid payment did not enter the staff queue: %+v", paid)
	}
	items := readTestJSON[[]booking.ReviewRequest](t, staff.do("GET", "/staff/appointment-requests", "", "", helperHeaders, 200))
	if len(items) != 2 || items[0].ID != b.ID || items[1].ID != d.ID {
		t.Fatalf("staff queue did not include both eligible booking types: %+v", items)
	}
	staff.do("GET", "/staff/appointment-requests", "", "", adminHeaders, 403)
	staff.do("PUT", "/staff/patients/"+otherID+"/block-state", `{"blocked":true,"version":1}`, "block-payment-fixture", adminHeaders, 200)
	if blocked := read(b.ID, other); blocked.Status != calendar.Cancelled {
		t.Fatalf("account block did not release the pending booklet request: %+v", blocked)
	}
}
