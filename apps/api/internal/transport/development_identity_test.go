//go:build foundationdev

package transport

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"bita.invalid/clinic/api/internal/chat"
	"bita.invalid/clinic/api/internal/database"
	"bita.invalid/clinic/api/internal/identity"
)

func TestDevelopmentAccountsAndMockProviders(t *testing.T) {
	db, redis := identityTestStores(t)
	ctx := t.Context()
	seed := func(environment string) error {
		return identity.SeedDevelopmentAccounts(ctx, environment, db)
	}
	if err := seed("production"); err != identity.ErrForbidden {
		t.Fatalf("unexpected production seed result: %v", err)
	}
	count := func(table string, expected int) {
		t.Helper()
		var result int
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&result); err != nil || result != expected {
			t.Fatalf("%s has %d rows, expected %d: %v", table, result, expected, err)
		}
	}
	count("staff_accounts", 0)
	count("patients", 0)
	if err := database.CheckReleaseIdentity(ctx, db); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := seed("test"); err != nil {
			t.Fatal(err)
		}
	}
	count("staff_accounts", 4)
	count("patients", 1)
	count("conversations", 1)
	count("chat_messages", 1)
	if err := database.CheckReleaseIdentity(ctx, db); err == nil {
		t.Fatal("release accepted a seeded development database")
	}

	secret := t.Name() + time.Now().String()
	mockCaptcha := identity.NewDevelopmentCaptcha(secret)
	service := identity.NewWithDevelopmentSMS(db, redis, secret, testOTPCode, mockCaptcha)
	router := API(nil)
	RegisterIdentity(router, service, IdentityOptions{
		PatientOrigin: testPatientOrigin, StaffOrigin: testStaffOrigin, Chat: chat.New(db, service),
		DevelopmentStaff: identity.DevelopmentStaffAccounts(), DevelopmentCaptcha: mockCaptcha.Challenge, ConsultationDrafts: true,
		DevelopmentPatient: map[string]string{"mobile": identity.DevelopmentPatientMobile, "otp": testOTPCode},
	})
	staff := identityTestClient{t, router, testStaffOrigin}
	patient := identityTestClient{t, router, testPatientOrigin}
	patient.do("GET", "/public/development-access", "", "", nil, 200)
	patient.do("GET", "/staff/development-access", "", "", nil, 404)
	staff.do("GET", "/staff/development-access", "", "", nil, 200)
	staff.do("GET", "/public/development-access", "", "", nil, 404)

	login := func(username, password string, status int) map[string]string {
		t.Helper()
		response := staff.do("POST", "/staff/session", fmt.Sprintf(`{"username":%q,"password":%q}`, username, password), "", nil, status)
		if status != 200 {
			return nil
		}
		headers := map[string]string{"Cookie": response.Result().Cookies()[0].String()}
		session := readTestJSON[struct {
			CSRF string `json:"csrf_token"`
		}](t, staff.do("GET", "/staff/me", "", "", headers, 200))
		headers["X-CSRF-Token"] = session.CSRF
		return headers
	}
	var admin map[string]string
	for _, fixture := range identity.DevelopmentStaffAccounts() {
		headers := login(fixture.Username, fixture.Password, 200)
		if fixture.Role == identity.Superadmin {
			admin = headers
			staff.do("GET", "/staff/accounts", "", "", headers, 403)
			staff.do("GET", "/staff/profile", "", "", headers, 403)
		} else {
			staff.do("GET", "/staff/conversations", "", "", headers, 200)
			staff.do("GET", "/staff/accounts", "", "", headers, 403)
		}
	}
	staff.do("PUT", "/staff/password", `{"current_password":"123456789","new_password":"123456789"}`, "", admin, 422)
	staff.do("PUT", "/staff/password", `{"current_password":"123456789","new_password":"fixture-admin-updated"}`, "", admin, 204)
	staff.do("GET", "/staff/me", "", "", admin, 401)
	login("admin", "123456789", 401)
	admin = login("admin", "fixture-admin-updated", 200)
	page := readTestJSON[identity.StaffAccountPage](t, staff.do("GET", "/staff/accounts?role=superadmin", "", "", admin, 200))
	id := page.Items[0].ID
	staff.do("PATCH", "/staff/accounts/"+id, `{"username":"fixture-renamed-admin"}`, "", admin, 200)
	if err := seed("development"); err != nil {
		t.Fatal(err)
	}
	count("staff_accounts", 4)
	count("conversations", 1)
	login("admin", "123456789", 401)
	login("fixture-renamed-admin", "123456789", 401)
	admin = login("fixture-renamed-admin", "fixture-admin-updated", 200)
	staff.do("GET", "/staff/accounts", "", "", admin, 200)

	if _, err := db.ExecContext(ctx, `INSERT INTO patients (mobile,first_name,last_name) VALUES ('09000000001','Other','Fixture')`); err != nil {
		t.Fatal(err)
	}
	patient.do("POST", "/public/login/otp", `{"mobile":"09000000001"}`, "mock-foreign-otp1", nil, 403)
	mobileBody := fmt.Sprintf(`{"mobile":%q}`, identity.DevelopmentPatientMobile)
	otp := readTestJSON[identity.Challenge](t, patient.do("POST", "/public/login/otp", mobileBody, "mock-issued-code-1", nil, 202))
	patient.do("POST", "/public/login/otp", mobileBody, "mock-resend-code-2", nil, 429)
	otpBody := func(id, code string) string { return fmt.Sprintf(`{"challenge_id":%q,"otp":%q}`, id, code) }
	patient.do("POST", "/public/login/verify", otpBody(otp.ID, "000000"), "mock-invalid-code", nil, 422)
	response := patient.do("POST", "/public/login/verify", otpBody(otp.ID, testOTPCode), "mock-correct-code", nil, 200)
	patientHeaders := map[string]string{"Cookie": response.Result().Cookies()[0].String()}
	if !strings.Contains(patient.do("GET", "/patient/me", "", "", patientHeaders, 200).Body.String(), "Demo") {
		t.Fatal("mock code did not sign in the synthetic patient")
	}
	patient.do("GET", "/patient/conversations", "", "", patientHeaders, 200)

	release := API(nil)
	RegisterIdentity(release, service, IdentityOptions{PatientOrigin: testPatientOrigin, StaffOrigin: testStaffOrigin})
	identityTestClient{t, release, testPatientOrigin}.do("GET", "/public/development-access", "", "", nil, 404)
	identityTestClient{t, release, testPatientOrigin}.do("GET", "/public/development-captcha", "", "", nil, 404)
	identityTestClient{t, release, testStaffOrigin}.do("GET", "/staff/development-access", "", "", nil, 404)

	draft := readTestJSON[identity.Draft](t, patient.do("POST", "/public/consultation-drafts", "{}", "mock-draft-create", nil, 201))
	path := "/public/consultation-drafts/" + draft.ID
	draftHeaders := map[string]string{"X-Draft-Token": draft.Credential}
	token := func(value string) string {
		return fmt.Sprintf(`{"captcha_token":%q,"mobile":%q,"confirmed":true,"version":1}`, value, identity.DevelopmentPatientMobile)
	}
	patient.do("POST", path+"/otp", mobileBody, "mock-draft-send-before", draftHeaders, 422)
	patient.do("POST", path+"/captcha", token("invented-token"), "mock-draft-wrong-captcha", draftHeaders, 422)
	challenge := readTestJSON[map[string]string](t, patient.do("GET", "/public/development-captcha?challenge=1", "", "", nil, 200))
	patient.do("POST", path+"/captcha", token(challenge["challenge"]), "mock-draft-captcha", draftHeaders, 200)
	// Clear this test's resend window to exercise both login intents without a 30s sleep.
	keys, err := redis.Keys(ctx, "identity:resend:*").Result()
	if err != nil {
		t.Fatal(err)
	}
	if err := redis.Del(ctx, keys...).Err(); err != nil {
		t.Fatal(err)
	}
	otp = readTestJSON[identity.Challenge](t, patient.do("POST", path+"/otp", mobileBody, "mock-draft-send-code", draftHeaders, 202))
	for attempt := range 5 {
		patient.do("POST", path+"/complete", fmt.Sprintf(`{"challenge_id":%q,"otp":"000000","mobile":%q,"first_name":"Demo","last_name":"Patient"}`,
			otp.ID, identity.DevelopmentPatientMobile), fmt.Sprintf("mock-invalid-draft-%d", attempt), draftHeaders, 422)
	}
	patient.do("POST", path+"/complete", fmt.Sprintf(`{"challenge_id":%q,"otp":%q,"mobile":%q,"first_name":"Demo","last_name":"Patient"}`,
		otp.ID, testOTPCode, identity.DevelopmentPatientMobile), "mock-draft-exhausted", draftHeaders, 429)
	if err := redis.Del(ctx, "identity:otp:"+otp.ID).Err(); err != nil {
		t.Fatal(err)
	}
	patient.do("POST", path+"/complete", fmt.Sprintf(`{"challenge_id":%q,"otp":%q,"mobile":%q,"first_name":"Demo","last_name":"Patient"}`,
		otp.ID, testOTPCode, identity.DevelopmentPatientMobile), "mock-draft-expired", draftHeaders, 410)
}

func TestDevelopmentMockRejectsPatientWithMatchingNumber(t *testing.T) {
	db, redis := identityTestStores(t)
	ctx := t.Context()
	if _, err := db.ExecContext(ctx, `INSERT INTO patients (mobile,first_name,last_name) VALUES ($1,'Existing','Fixture')`,
		identity.DevelopmentPatientMobile); err != nil {
		t.Fatal(err)
	}
	if err := identity.SeedDevelopmentAccounts(ctx, "test", db); err != nil {
		t.Fatal(err)
	}
	mock := identity.NewWithDevelopmentSMS(db, redis, t.Name(), testOTPCode, identity.NewDevelopmentCaptcha(t.Name()))
	if _, err := mock.BeginLogin(ctx, identity.DevelopmentPatientMobile, "192.0.2.10", "mock-number-collision"); err != identity.ErrForbidden {
		t.Fatalf("existing non-demo patient could use mock authentication: %v", err)
	}
}
