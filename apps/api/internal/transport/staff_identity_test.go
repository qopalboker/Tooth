package transport

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"bita.invalid/clinic/api/internal/chat"
	"bita.invalid/clinic/api/internal/database"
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

func TestStaffManagementAndOnboarding(t *testing.T) {
	db, redis := identityTestStores(t)
	ctx := t.Context()
	const password = "synthetic-initial-pass"
	const replacement = "synthetic-replacement-pass"
	if err := identity.BootstrapStaff(ctx, db, "fixture-admin", password); err != nil {
		t.Fatal(err)
	}
	service := identity.NewFixture(db, redis, t.Name()+time.Now().String(), testOTPCode, "synthetic-captcha")
	router := API(nil)
	RegisterIdentity(router, service, IdentityOptions{
		PatientOrigin: testPatientOrigin, StaffOrigin: testStaffOrigin, Chat: chat.New(db, service),
	})
	staff := identityTestClient{t, router, testStaffOrigin}
	patient := identityTestClient{t, router, testPatientOrigin}
	login := func(username, password string, status int) map[string]string {
		t.Helper()
		w := staff.do("POST", "/staff/session", fmt.Sprintf(`{"username":%q,"password":%q}`, username, password), "", nil, status)
		if status != 200 {
			return nil
		}
		headers := map[string]string{"Cookie": w.Result().Cookies()[0].String()}
		session := readTestJSON[struct {
			CSRF string `json:"csrf_token"`
		}](t, staff.do("GET", "/staff/me", "", "", headers, 200))
		headers["X-CSRF-Token"] = session.CSRF
		return headers
	}
	admin := login("fixture-admin", password, 200)
	patientAccount, patientHeaders := chatPatientFixture(t, service, "09000000777", "staff-public-display")
	var thread string
	if err := db.QueryRowContext(ctx, `INSERT INTO conversations (patient_id,tooth_selection,tooth_ids,issue_type,
		title,description,consent_version,consent_locale) VALUES ($1,'unknown','{}','other','Fixture','Fixture','v1','en') RETURNING id`,
		patientAccount).Scan(&thread); err != nil {
		t.Fatal(err)
	}
	var doctorID string
	for _, role := range []identity.Role{identity.Doctor, identity.Assistant, identity.Secretary} {
		username := "fixture-" + string(role)
		body := fmt.Sprintf(`{"username":%q,"password":%q,"role":%q}`, username, password, role)
		created := readTestJSON[identity.Staff](t, staff.do("POST", "/staff/accounts", body, "", admin, 201))
		if !created.ProfileRequired || created.ProfileComplete {
			t.Fatalf("new %s skipped onboarding", role)
		}
		staff.do("POST", "/staff/accounts", strings.Replace(body, username, strings.ToUpper(username), 1), "", admin, 409)
		headers := login(username, password, 200)
		staff.do("GET", "/staff/conversations", "", "", headers, 403)
		staff.do("GET", "/staff/sync?topic=inbox", "", "", headers, 403)
		staff.do("GET", "/staff/accounts", "", "", headers, 403)
		staff.do("PUT", "/staff/profile", `{"first_name":"Internal","finish":true}`, "", headers, 422)
		staff.do("PUT", "/staff/profile", `{"first_name":"Internal","finish":false}`, "", headers, 200)
		draft := readTestJSON[identity.StaffProfile](t, staff.do("GET", "/staff/profile", "", "", headers, 200))
		if draft.FirstName != "Internal" || draft.Complete {
			t.Fatalf("%s onboarding draft was not preserved", role)
		}
		staff.do("GET", "/staff/conversations", "", "", headers, 403)
		base := fmt.Sprintf(`"first_name":"Internal","last_name":"Fixture","display_name":%q,"contact_email":"private@example.invalid","finish":true`, "Public "+string(role))
		if role == identity.Doctor {
			doctorID = created.ID
			staff.do("PUT", "/staff/profile", "{"+base+"}", "", headers, 422)
			base += `,"specialty":"Synthetic endodontics"`
		} else {
			staff.do("PUT", "/staff/profile", "{"+base+`,"specialty":"not allowed"}`, "", headers, 422)
		}
		staff.do("PUT", "/staff/profile", "{"+base+"}", "", headers, 200)
		staff.do("GET", "/staff/conversations", "", "", headers, 200)
		result := readTestJSON[identity.StaffAccountPage](t, staff.do("GET",
			"/staff/accounts?role="+string(role)+"&status=active&profile=complete", "", "", admin, 200))
		if len(result.Items) != 1 || result.Items[0].ID != created.ID || !result.Items[0].ProfileComplete {
			t.Fatalf("filtered directory returned the wrong account for %s", role)
		}
		message := fmt.Sprintf(`{"client_message_id":%q,"body":"Fixture reply"}`, created.ID)
		staff.do("POST", "/staff/conversations/"+thread+"/messages", message, created.ID, headers, 201)
	}
	messages := patient.do("GET", "/patient/conversations/"+thread+"/messages", "", "", patientHeaders, 200)
	for _, name := range []string{"Public doctor", "Public assistant", "Public secretary"} {
		if !strings.Contains(messages.Body.String(), name) {
			t.Fatalf("patient chat omitted %s", name)
		}
	}
	for _, internal := range []string{"private@example.invalid", "Internal", "fixture-doctor", "specialty"} {
		if strings.Contains(messages.Body.String(), internal) {
			t.Fatal("patient chat disclosed an internal staff field")
		}
	}

	doctor := login("fixture-doctor", password, 200)
	path := "/staff/accounts/" + doctorID
	staff.do("PATCH", path, `{"username":"fixture-assistant"}`, "", admin, 409)
	staff.do("PATCH", path, `{"username":"TEAM-DOCTOR"}`, "", admin, 200)
	staff.do("GET", "/staff/me", "", "", doctor, 401)
	login("fixture-doctor", password, 401)
	doctor = login("team-doctor", password, 200)
	staff.do("PATCH", path, `{"password":"`+replacement+`"}`, "", admin, 200)
	staff.do("GET", "/staff/me", "", "", doctor, 401)
	login("team-doctor", password, 401)
	doctor = login("team-doctor", replacement, 200)
	staff.do("PATCH", path, `{"role":"secretary","enabled":false}`, "", admin, 200)
	staff.do("GET", "/staff/me", "", "", doctor, 401)
	staff.do("GET", "/staff/accounts?role=secretary&status=inactive", "", "", admin, 200)
	staff.do("PATCH", path, `{"enabled":true}`, "", admin, 200)
	doctor = login("team-doctor", replacement, 200)
	staff.do("GET", "/staff/accounts", "", "", doctor, 403)

	for _, action := range []string{"username_changed", "role_changed", "password_reset", "profile_updated", "display_name_changed"} {
		var count int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM staff_security_events WHERE target_id=$1 AND action=$2`,
			doctorID, action).Scan(&count); err != nil || count == 0 {
			t.Fatalf("missing audit action %s: %v", action, err)
		}
	}
}

func TestStaffOnboardingMigrationPreservesLegacyAccounts(t *testing.T) {
	db, _ := identityTestStoresAt(t, 30)
	ctx := t.Context()
	_, err := db.ExecContext(ctx, `WITH legacy AS (
		INSERT INTO staff_accounts (username,password_hash,role,doctor_display_name)
		VALUES ('legacy-doctor',decode(repeat('00',49),'hex'),'doctor','Legacy public name')
		RETURNING id
	) INSERT INTO staff_security_events (actor_id,action) SELECT id,'login_succeeded' FROM legacy`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO staff_accounts (username,password_hash,role)
		VALUES ('unused-secretary',decode(repeat('00',49),'hex'),'secretary')`)
	if err != nil {
		t.Fatal(err)
	}
	if count, err := database.ApplyMigrations(ctx, db); err != nil || count != 1 {
		t.Fatalf("migration 30 to 31 failed: %d / %v", count, err)
	}
	var display string
	var onboarding, complete bool
	if err := db.QueryRowContext(ctx, `SELECT display_name,onboarding_required,profile_complete FROM staff_accounts
		WHERE username='legacy-doctor'`).Scan(&display, &onboarding, &complete); err != nil || display != "Legacy public name" || onboarding || complete {
		t.Fatalf("legacy profile changed during migration: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT onboarding_required FROM staff_accounts
		WHERE username='unused-secretary'`).Scan(&onboarding); err != nil || !onboarding {
		t.Fatalf("existing staff who never signed in skipped onboarding: %v", err)
	}
}
