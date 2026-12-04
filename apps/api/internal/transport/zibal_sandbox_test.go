package transport

import (
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"bita.invalid/clinic/api/internal/booking"
	"bita.invalid/clinic/api/internal/calendar"
	"bita.invalid/clinic/api/internal/chat"
	"bita.invalid/clinic/api/internal/identity"
	"bita.invalid/clinic/api/internal/payments"
)

const zibalSandboxOrigin = "https://gateway.zibal.ir"

var sandboxAction = regexp.MustCompile(`<a href="(https://gateway\.zibal\.ir/redirect/[0-9a-f]+(?:\?cancel=1)?)">\s*<button[^>]*>\s*<span>(پرداخت تستی موفق|پرداخت تستی ناموفق)</span>`)
var sandboxReturn = regexp.MustCompile(`["'](` + regexp.QuoteMeta(sandboxCallbackURL) + `\?[^"']+)["']`)

// The ordinary CI suite skips external calls. Every outbound request in this
// opt-in test uses the documented test Merchant or a verified sandbox button.
func TestRealZibalSandboxCheckout(t *testing.T) {
	if os.Getenv("BITA_TEST_REAL_ZIBAL_SANDBOX") != "1" {
		t.Skip("set BITA_TEST_REAL_ZIBAL_SANDBOX=1 for approved external Sandbox testing")
	}
	db, redis := identityTestStores(t)
	ctx := t.Context()
	accounts := identity.NewFixture(db, redis, t.Name()+time.Now().String(), testOTPCode, "synthetic-captcha")
	schedule, err := calendar.New(db, accounts)
	if err != nil {
		t.Fatal(err)
	}
	domain := booking.New(db, accounts, schedule)
	settings, err := payments.NewSettings(db, accounts, strings.Repeat("a3", 32),
		map[string]payments.ProviderSettings{"zibal": payments.ZibalSettings(sandboxCallbackURL)})
	if err != nil {
		t.Fatal(err)
	}
	checkout := booking.NewCheckout(domain, "zibal", map[string]payments.Gateway{"zibal": settings.Gateway("zibal")})
	router := API(nil)
	RegisterIdentity(router, accounts, IdentityOptions{
		PatientOrigin: testPatientOrigin, StaffOrigin: testStaffOrigin, Chat: chat.New(db, accounts),
		Calendar: schedule, Booking: domain, Checkout: checkout, PaymentSettings: settings,
	})
	staff := identityTestClient{t, router, testStaffOrigin}
	patient := identityTestClient{t, router, testPatientOrigin}
	const password = "synthetic-sandbox-test-password"
	const key = "live-sandbox-checkout"
	if err := identity.BootstrapStaff(ctx, db, "sandbox-fixture-admin", password); err != nil {
		t.Fatal(err)
	}
	admin, adminHeaders := loginPaymentStaff(t, accounts, "sandbox-fixture-admin", password)
	staff.do("PUT", gatewayPath, `{"version":1,"enabled":true,"sandbox_merchant":"zibal"}`, key, adminHeaders, 200)
	doctor, err := createActiveStaffFixture(ctx, db, accounts, admin, identity.StaffAccountInput{
		Username: "sandbox-fixture-doctor", Password: password, Role: identity.Doctor,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, doctorHeaders := loginPaymentStaff(t, accounts, doctor.Username, password)
	tehran, err := time.LoadLocation("Asia/Tehran")
	if err != nil {
		t.Fatal(err)
	}
	date := time.Now().In(tehran).AddDate(0, 0, 1)
	_, err = schedule.Save(ctx, admin, "sandbox-fixture-schedule", calendar.Update{
		Version: 1, DefaultDurationMinutes: 60, Rules: []calendar.Rule{},
		Exceptions: []calendar.Exception{{Date: date.Format(time.DateOnly), Windows: []calendar.Window{{Start: "09:00", End: "15:00"}}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	adapter, err := payments.NewZibalSandbox("zibal", sandboxCallbackURL)
	if err != nil {
		t.Fatal(err)
	}
	browser := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	book := func(patientHeaders map[string]string, tooth, hour int, booklet bool) booking.Request {
		t.Helper()
		requestKey := fmt.Sprintf("sandbox-fixture-%d", tooth)
		body := fmt.Sprintf(`{"tooth_selection":"selected","tooth_ids":[%d],
			"issue_type":"tooth_pain","description":"","consent_version":"consultation-v1","consent_locale":"en","consented":true}`, tooth)
		thread := readTestJSON[chat.ConsultationOutcome](t, patient.do("POST", "/patient/consultations", body, requestKey, patientHeaders, 201))
		eligible := readTestJSON[booking.Eligibility](t, staff.do("PUT", "/staff/conversations/"+thread.ConversationID+"/visit-eligibility",
			fmt.Sprintf(`{"version":1,"doctor_id":%q}`, doctor.ID), requestKey, doctorHeaders, 200))
		slot := time.Date(date.Year(), date.Month(), date.Day(), hour, 0, 0, 0, tehran).Format(time.RFC3339)
		data := fmt.Sprintf(`{"eligibility_id":%q,"slot_id":%q,"has_booklet":%t}`, eligible.ID, slot, booklet)
		summary := readTestJSON[booking.Attempt](t, patient.do("POST", "/patient/booking-attempts", data, requestKey, patientHeaders, 200))
		return readTestJSON[booking.Request](t, patient.do("POST", "/patient/booking-attempts/"+summary.ID+"/finalize", "{}", requestKey, patientHeaders, 200))
	}
	const requests = "/patient/appointment-requests/"
	_, original := chatPatientFixture(t, accounts, "09000000321", "sandbox-fixture-original")
	_, replacement := chatPatientFixture(t, accounts, "09000000322", "sandbox-fixture-replacement")
	trackIDs := make(map[int64]bool)
	for _, scenario := range []struct {
		name    string
		tooth   int
		hour    int
		success bool
		late    bool
		status  calendar.ClaimStatus
		payment string
		inquiry int
	}{
		{"success", 11, 9, true, false, calendar.PendingReview, "applied", 1},
		{"failure", 12, 10, false, false, calendar.PaymentHold, "unresolved", 3},
		{"paid_after_reallocation", 13, 11, true, true, calendar.Expired, "needs_refund", 1},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			request := book(original, scenario.tooth, scenario.hour, false)
			attempt := readTestJSON[booking.Request](t, patient.do("POST", requests+request.ID+"/payment-attempts", "{}", key, original, 200))
			if attempt.Payment == nil || attempt.Payment.Status != "ready" {
				t.Fatal("BITA did not persist a Sandbox payment session")
			}
			attemptID := attempt.Payment.ID
			res := patient.do("GET", "/patient/payment-attempts/"+attemptID+"/redirect", "", "", original, 303)
			start := res.Header().Get("Location")
			if !strings.HasPrefix(start, zibalSandboxOrigin+"/start/") {
				t.Fatal("unexpected Sandbox Start URL")
			}
			track, err := strconv.ParseInt(strings.TrimPrefix(start, zibalSandboxOrigin+"/start/"), 10, 64)
			if err != nil || track <= 0 || trackIDs[track] || strconv.FormatInt(track, 10) == attemptID {
				t.Fatal("provider TrackId missing, duplicated, or confused with internal attempt")
			}
			trackIDs[track] = true
			status, err := adapter.Inquiry(ctx, track, attemptID, 200000)
			if err != nil || status != -1 {
				t.Fatalf("pre-payment Inquiry status %d: %v", status, err)
			}
			if scenario.late {
				// Move only the local test hold past its deadline. The actual
				// gateway session remains open while the slot is reallocated.
				expiry := time.Now().Add(-time.Second).Truncate(time.Microsecond)
				if _, err := db.ExecContext(ctx, `UPDATE appointment_requests SET created_at=$2,hold_expires_at=$3 WHERE id=$1`,
					request.ID, expiry.Add(-15*time.Minute), expiry); err != nil {
					t.Fatal(err)
				}
				if _, err := db.ExecContext(ctx, `UPDATE calendar_claims SET expires_at=$2 WHERE id=$1`, request.ID, expiry); err != nil {
					t.Fatal(err)
				}
				if later := book(replacement, 21, scenario.hour, true); later.Status != calendar.PendingReview {
					t.Fatal("expired capacity could not be reallocated")
				}
			}

			callback := collectZibalSandboxCallback(t, browser, start, scenario.success)
			callbackStatus := "0"
			if scenario.success {
				callbackStatus = "1"
			}
			if callback.Query().Get("trackId") != strconv.FormatInt(track, 10) ||
				callback.Query().Get("orderId") != attemptID || callback.Query().Get("success") != callbackStatus {
				t.Fatal("provider callback failed to identify the persisted attempt")
			}
			beforeVerify, err := adapter.Inquiry(ctx, track, attemptID, 200000)
			expectedStatus := 3
			if scenario.success {
				expectedStatus = 2
			}
			if err != nil || beforeVerify != expectedStatus {
				t.Fatalf("pre-Verify Inquiry status %d: %v", beforeVerify, err)
			}
			callbackPath := strings.TrimPrefix(callback.Path, "/api/v1") + "?" + callback.RawQuery
			for range 2 {
				patient.do("GET", callbackPath, "", "", original, 303)
			}
			observed, err := adapter.Inquiry(ctx, track, attemptID, 200000)
			if err != nil || observed != scenario.inquiry {
				t.Fatalf("post-callback Inquiry status %d, want %d: %v", observed, scenario.inquiry, err)
			}
			detail := readTestJSON[booking.Request](t, patient.do("GET", requests+request.ID, "", "", original, 200))
			if detail.Status != scenario.status || detail.Paid != scenario.success || detail.Unresolved == scenario.success ||
				detail.Payment == nil || detail.Payment.Status != scenario.payment {
				t.Fatal("BITA checkout state disagrees with verified or unresolved Sandbox payment")
			}
			var refunds, appointments, attempts int
			var sandboxVerified, bankReferencePresent bool
			err = db.QueryRowContext(ctx, `SELECT p.sandbox_verified,p.bank_reference IS NOT NULL,
				(SELECT count(*) FROM refund_requests f WHERE f.payment_attempt_id=p.id),
				(SELECT count(*) FROM appointments a WHERE a.booking_request_id=p.appointment_request_id),
				(SELECT count(*) FROM payment_attempts other WHERE other.appointment_request_id=p.appointment_request_id)
				FROM payment_attempts p WHERE p.id=$1`, attemptID).
				Scan(&sandboxVerified, &bankReferencePresent, &refunds, &appointments, &attempts)
			if err != nil || sandboxVerified != scenario.success || bankReferencePresent || attempts != 1 || appointments != 0 ||
				(scenario.late && refunds != 1) || (!scenario.late && refunds != 0) {
				t.Fatal("unexpected stored verification evidence, refund count, or appointment duplication")
			}
			t.Logf("Request assigned unique TrackId; Sandbox Start and matching Callback worked; Inquiry -1 → %d → %d; BITA payment %s, appointments %d, refunds %d",
				beforeVerify, observed, detail.Payment.Status, appointments, refunds)
		})
	}
}

func collectZibalSandboxCallback(t *testing.T, client *http.Client, start string, success bool) *url.URL {
	t.Helper()
	get := func(address string) ([]byte, string) {
		t.Helper()
		request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, address, nil)
		if err != nil {
			t.Fatal("invalid Sandbox URL")
		}
		request.Header.Set("User-Agent", "Mozilla/5.0")
		request.Header.Set("Referer", "https://localhost:25440/")
		response, err := client.Do(request)
		if err != nil {
			t.Fatal("Sandbox page unavailable")
		}
		defer response.Body.Close()
		body, err := io.ReadAll(io.LimitReader(response.Body, 128000))
		if err != nil || response.StatusCode != 200 && response.StatusCode != 302 && response.StatusCode != 303 {
			t.Fatalf("unexpected Sandbox HTTP response: %d", response.StatusCode)
		}
		return body, response.Header.Get("Location")
	}
	body, _ := get(start)
	actions := sandboxAction.FindAllSubmatch(body, -1)
	if len(actions) != 2 {
		t.Fatal("the gateway did not expose both explicit Sandbox actions")
	}
	label := "پرداخت تستی ناموفق"
	if success {
		label = "پرداخت تستی موفق"
	}
	for _, action := range actions {
		if string(action[2]) != label {
			continue
		}
		result, location := get(string(action[1]))
		if location == "" {
			match := sandboxReturn.FindSubmatch(result)
			if len(match) != 2 {
				t.Fatal("expected a Sandbox callback redirect")
			}
			location = html.UnescapeString(string(match[1]))
		}
		callback, err := url.Parse(location)
		if err != nil || callback.Scheme+"://"+callback.Host+callback.Path != sandboxCallbackURL || callback.User != nil {
			t.Fatal("unexpected Sandbox return address")
		}
		return callback
	}
	t.Fatal("requested Sandbox action missing")
	return nil
}
