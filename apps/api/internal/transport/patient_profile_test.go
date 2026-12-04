package transport

import (
	"context"
	"testing"
	"time"

	"bita.invalid/clinic/api/internal/identity"
)

func TestPatientProfileOwnershipAndReplay(t *testing.T) {
	db, redis := identityTestStores(t)
	ctx := context.Background()
	service := identity.NewFixture(db, redis, t.Name()+time.Now().String(), testOTPCode, "synthetic-captcha")
	router := API(nil)
	RegisterIdentity(router, service, IdentityOptions{PatientOrigin: testPatientOrigin})
	c := identityTestClient{t, router, testPatientOrigin}

	if _, err := db.ExecContext(ctx, `INSERT INTO patients (mobile, first_name, last_name)
		VALUES ('09000000051','First','Fixture'), ('09000000052','Other','Fixture')`); err != nil {
		t.Fatal(err)
	}
	challenge, err := service.BeginLogin(ctx, "09000000051", "127.0.0.1", "profile-login-first")
	if err != nil {
		t.Fatal(err)
	}
	login, err := service.VerifyLogin(ctx, challenge.ID, testOTPCode, "profile-verify-first")
	if err != nil {
		t.Fatal(err)
	}
	cookie := patientCookie + "=" + login.Session
	headers := map[string]string{"Cookie": cookie, "X-CSRF-Token": service.CSRF("patient", login.Session)}
	c.do("PATCH", "/patient/me", `{"version":1,"first_name":"Changed"}`, "edit-malicious-origin", map[string]string{"Cookie": cookie}, 403)
	c.do("PATCH", "/patient/me", `{"version":1,"patient_id":"other","first_name":"Changed"}`, "edit-foreign-field", headers, 400)
	patch := `{"version":1,"first_name":"Updated","locale":"en","has_booklet":true,"notifications_enabled":false}`
	c.do("PATCH", "/patient/me", patch, "profile-update-fixture", headers, 200)
	c.do("PATCH", "/patient/me", patch, "profile-update-fixture", headers, 200)
	c.do("PATCH", "/patient/me", `{"version":1,"first_name":"Wrong"}`, "profile-update-fixture", headers, 409)
	c.do("PATCH", "/patient/me", `{"version":1,"first_name":"Wrong"}`, "profile-stale-fixture", headers, 409)
	profile := readTestJSON[identity.Patient](t, c.do("GET", "/patient/me", "", "", headers, 200))
	if profile.FirstName != "Updated" || profile.Locale != "en" || !profile.HasBooklet || profile.NotificationsEnabled || profile.Version != 2 {
		t.Fatalf("profile settings did not persist: %+v", profile)
	}
	var other string
	if err := db.QueryRowContext(ctx, `SELECT first_name FROM patients WHERE mobile='09000000052'`).Scan(&other); err != nil || other != "Other" {
		t.Fatalf("another account changed: %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE patients SET blocked=true WHERE id=$1`, profile.ID); err != nil {
		t.Fatal(err)
	}
	c.do("PATCH", "/patient/me", patch, "profile-update-fixture", headers, 403)
	c.do("GET", "/patient/me", "", "", headers, 200)
}
