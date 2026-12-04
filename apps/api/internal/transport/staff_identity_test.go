package transport

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"bita.invalid/clinic/api/internal/identity"
)

const testStaffOrigin = "https://panel.bita.invalid"

func TestStaffIdentity(t *testing.T) {
	db, redis := identityTestStores(t)
	ctx := context.Background()
	const adminPassword = "synthetic-staff-password"
	if err := identity.BootstrapStaff(ctx, db, "fixture-admin", adminPassword); err != nil {
		t.Fatal(err)
	}
	if err := identity.BootstrapStaff(ctx, db, "fixture-extra", adminPassword); err != identity.ErrStaffConflict {
		t.Fatal("first-account bootstrap was not single use")
	}
	service := identity.NewFixture(db, redis, t.Name()+time.Now().String(), testOTPCode, "synthetic-captcha")
	router := API(nil)
	RegisterIdentity(router, service, IdentityOptions{PatientOrigin: testPatientOrigin, StaffOrigin: testStaffOrigin})
	c := identityTestClient{t, router, testStaffOrigin}
	patientHost := identityTestClient{t, router, testPatientOrigin}
	body := func(username, password string) string {
		return fmt.Sprintf(`{"username":%q,"password":%q}`, username, password)
	}
	patientHost.do("POST", "/staff/session", body("fixture-admin", adminPassword), "", nil, 404)
	c.do("POST", "/staff/session", body("fixture-admin", adminPassword), "", map[string]string{"Origin": testPatientOrigin}, 403)
	c.do("POST", "/staff/session", body("fixture-missing", adminPassword), "", nil, 401)
	response := c.do("POST", "/staff/session", body("Fixture-Admin", adminPassword), "", nil, 200)
	oldCookie := response.Result().Cookies()[0]
	if !oldCookie.HttpOnly || !oldCookie.Secure || oldCookie.Domain != "" || oldCookie.Name != staffCookie || bytes.Contains(response.Body.Bytes(), []byte(adminPassword)) {
		t.Fatal("insecure staff session response")
	}
	response = c.do("POST", "/staff/session", body("fixture-admin", adminPassword), "", map[string]string{"Cookie": oldCookie.String()}, 200)
	cookie := response.Result().Cookies()[0]
	if cookie.Value == oldCookie.Value {
		t.Fatal("login did not rotate the staff session")
	}
	c.do("GET", "/staff/me", "", "", map[string]string{"Cookie": oldCookie.String()}, 401)
	patientHost.do("GET", "/patient/me", "", "", map[string]string{"Cookie": patientCookie + "=" + cookie.Value}, 401)
	c.do("GET", "/staff/me", "", "", map[string]string{"Cookie": patientCookie + "=" + cookie.Value}, 401)
	me := func(cookie *http.Cookie) map[string]string {
		w := c.do("GET", "/staff/me", "", "", map[string]string{"Cookie": cookie.String()}, 200)
		account := readTestJSON[struct {
			CSRF string `json:"csrf_token"`
		}](t, w)
		return map[string]string{"Cookie": cookie.String(), "X-CSRF-Token": account.CSRF}
	}
	admin := me(cookie)
	newAccount := `{"username":"fixture-doctor","password":"synthetic-doctor-password","role":"doctor"}`
	c.do("POST", "/staff/accounts", newAccount, "", map[string]string{"Cookie": cookie.String()}, 403)
	doctor := readTestJSON[identity.Staff](t, c.do("POST", "/staff/accounts", newAccount, "", admin, 201))
	var hash []byte
	if err := db.QueryRowContext(ctx, "SELECT password_hash FROM staff_accounts WHERE id=$1", doctor.ID).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if len(hash) != 49 || bytes.Contains(hash, []byte("synthetic-doctor-password")) {
		t.Fatal("password was not safely stored")
	}
	x := c.do("POST", "/staff/session", body("fixture-doctor", "synthetic-doctor-password"), "", nil, 200).Result().Cookies()[0]
	doctorHeaders := me(x)
	c.do("GET", "/staff/accounts", "", "", nil, 401)
	c.do("GET", "/staff/accounts?q=doctor", "", "", doctorHeaders, 403)
	directory := c.do("GET", "/staff/accounts?q=DOCTOR", "", "", admin, 200)
	found := readTestJSON[identity.StaffAccountPage](t, directory)
	if len(found.Items) != 1 || found.Items[0].ID != doctor.ID || bytes.Contains(directory.Body.Bytes(), []byte("password")) {
		t.Fatal("account search returned an unexpected or unsafe projection")
	}
	c.do("POST", "/staff/accounts", newAccount, "", doctorHeaders, 403)
	c.do("PATCH", "/staff/accounts/"+doctor.ID, `{"password":"synthetic-replacement-password"}`, "", admin, 200)
	c.do("GET", "/staff/me", "", "", doctorHeaders, 401)
	c.do("POST", "/staff/session", body("fixture-doctor", "synthetic-doctor-password"), "", nil, 401)
	y := c.do("POST", "/staff/session", body("fixture-doctor", "synthetic-replacement-password"), "", nil, 200).Result().Cookies()[0]
	c.do("PATCH", "/staff/accounts/"+doctor.ID, `{"enabled":false}`, "", admin, 200)
	c.do("GET", "/staff/me", "", "", map[string]string{"Cookie": y.String()}, 401)
	c.do("POST", "/staff/session", body("fixture-doctor", "synthetic-replacement-password"), "", nil, 401)
	c.do("DELETE", "/staff/session", "", "", admin, 204)
	c.do("GET", "/staff/me", "", "", admin, 401)
	for range 5 {
		c.do("POST", "/staff/session", body("fixture-rate", "incorrect-password"), "", nil, 401)
	}
	c.do("POST", "/staff/session", body("fixture-rate", "incorrect-password"), "", nil, 429)
}
