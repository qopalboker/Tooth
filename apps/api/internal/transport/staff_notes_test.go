package transport

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"bita.invalid/clinic/api/internal/identity"
)

func TestInternalNotesDoNotCrossRealms(t *testing.T) {
	db, redis := identityTestStores(t)
	ctx := context.Background()
	service := identity.NewFixture(db, redis, t.Name()+time.Now().String(), testOTPCode, "synthetic-captcha")
	const password = "staff-fixture-only"
	if err := identity.BootstrapStaff(ctx, db, "fixture-admin", password); err != nil {
		t.Fatal(err)
	}
	_, adminSession, err := service.StaffLogin(ctx, "fixture-admin", password, "", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	sessions := map[identity.Role]string{identity.Superadmin: adminSession}
	for _, role := range []identity.Role{identity.Doctor, identity.Assistant, identity.Secretary} {
		username := "test-" + string(role)
		if _, err := service.CreateStaff(ctx, adminSession, identity.StaffAccountInput{Username: username, Password: password, Role: role}); err != nil {
			t.Fatal(err)
		}
		_, session, err := service.StaffLogin(ctx, username, password, "", "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		sessions[role] = session
	}
	var id string
	if err := db.QueryRowContext(ctx, `INSERT INTO patients (mobile,first_name,last_name)
		VALUES ('09000000081','Note','Fixture') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	challenge, err := service.BeginLogin(ctx, "09000000081", "127.0.0.1", "notes-fixture-patient")
	if err != nil {
		t.Fatal(err)
	}
	patient, err := service.VerifyLogin(ctx, challenge.ID, testOTPCode, "notes-fixture-login")
	if err != nil {
		t.Fatal(err)
	}
	router := API(nil)
	RegisterIdentity(router, service, IdentityOptions{PatientOrigin: testPatientOrigin, StaffOrigin: testStaffOrigin})
	staff := identityTestClient{t, router, testStaffOrigin}
	public := identityTestClient{t, router, testPatientOrigin}
	headers := func(role identity.Role) map[string]string {
		return map[string]string{
			"Cookie": staffCookie + "=" + sessions[role], "X-CSRF-Token": service.CSRF("staff", sessions[role]),
		}
	}
	path := "/staff/patients/" + id + "/notes"
	for _, role := range []identity.Role{identity.Doctor, identity.Assistant, identity.Secretary, identity.Superadmin} {
		body := fmt.Sprintf(`{"text":%q}`, "private fixture: "+string(role))
		key := "note-fixture-" + string(role) + "-id"
		first := readTestJSON[identity.Note](t, staff.do("POST", path, body, key, headers(role), 201))
		retry := readTestJSON[identity.Note](t, staff.do("POST", path, body, key, headers(role), 201))
		if first != retry || first.AuthorUsername == "" || first.CreatedAt.IsZero() {
			t.Fatal("missing note metadata or duplicate retry")
		}
		staff.do("POST", path, `{"text":"different fixture"}`, key, headers(role), 409)
		status := 403
		if role == identity.Superadmin {
			status = 409
		}
		staff.do("PATCH", path+"/"+first.ID, `{"text":"changed fixture","version":1}`, "note-edit-fixture-key", headers(role), status)
		staff.do("DELETE", path+"/"+first.ID, "", "note-delete-fixture-key", headers(role), status)
	}
	for role := range sessions {
		page := readTestJSON[identity.NotePage](t, staff.do("GET", path, "", "", headers(role), 200))
		if len(page.Items) != 4 {
			t.Fatalf("%s cannot read all notes: %v", role, page.Items)
		}
	}
	public.do("GET", path, "", "", map[string]string{"Cookie": patientCookie + "=" + patient.Session}, 404)
	staff.do("GET", path, "", "", map[string]string{"Cookie": staffCookie + "=" + patient.Session}, 401)
	for _, response := range []string{
		public.do("GET", "/patient/me", "", "", map[string]string{"Cookie": patientCookie + "=" + patient.Session}, 200).Body.String(),
		staff.do("GET", "/staff/patients/"+id+"/timeline", "", "", headers(identity.Superadmin), 200).Body.String(),
	} {
		if strings.Contains(response, "private fixture:") {
			t.Fatal("note text leaked outside the private endpoint")
		}
	}
	var events int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM outbox_events").Scan(&events); err != nil || events != 0 {
		t.Fatalf("private note produced a public event: %d %v", events, err)
	}
}
