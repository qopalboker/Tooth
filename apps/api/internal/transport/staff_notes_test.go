package transport

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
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
	admin, adminSession, err := service.StaffLogin(ctx, "fixture-admin", password, "", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	sessions := map[identity.Role]string{identity.Superadmin: adminSession}
	for _, role := range []identity.Role{identity.Doctor, identity.Assistant, identity.Secretary} {
		username := "test-" + string(role)
		if _, err := createActiveStaffFixture(ctx, db, service, adminSession, identity.StaffAccountInput{Username: username, Password: password, Role: role}); err != nil {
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
	var doctorNote identity.Note
	for _, role := range []identity.Role{identity.Doctor, identity.Assistant, identity.Secretary, identity.Superadmin} {
		body := fmt.Sprintf(`{"text":%q}`, "private fixture: "+string(role))
		key := "note-fixture-" + string(role) + "-id"
		first := readTestJSON[identity.Note](t, staff.do("POST", path, body, key, headers(role), 201))
		retry := readTestJSON[identity.Note](t, staff.do("POST", path, body, key, headers(role), 201))
		if first != retry || first.AuthorUsername == "" || first.CreatedAt.IsZero() || first.Version != 1 {
			t.Fatal("missing note metadata or duplicate retry")
		}
		staff.do("POST", path, `{"text":"different fixture"}`, key, headers(role), 409)
		if role == identity.Doctor {
			doctorNote = first
		}
		if role != identity.Superadmin {
			staff.do("PATCH", path+"/"+first.ID, `{"text":"changed fixture","version":1}`, "note-edit-fixture-key", headers(role), 403)
			deleteHeaders := headers(role)
			deleteHeaders["If-Match"] = `"1"`
			staff.do("DELETE", path+"/"+first.ID, "", "note-delete-fixture-key", deleteHeaders, 403)
		}
	}
	for role := range sessions {
		page := readTestJSON[identity.NotePage](t, staff.do("GET", path, "", "", headers(role), 200))
		if len(page.Items) != 4 {
			t.Fatalf("%s cannot read all notes: %v", role, page.Items)
		}
	}
	patientHeaders := map[string]string{"Cookie": patientCookie + "=" + patient.Session}
	renamedCookie := map[string]string{"Cookie": staffCookie + "=" + patient.Session, "If-Match": `"1"`}
	public.do("GET", path, "", "", patientHeaders, 404)
	staff.do("GET", path, "", "", renamedCookie, 401)

	notePath := path + "/" + doctorNote.ID
	const editKey, deleteKey = "note-fixture-edit-key", "note-fixture-delete-key"
	const previousText, editedText = "private fixture: doctor", "private fixture: updated"
	editBody := fmt.Sprintf(`{"text":%q,"version":1}`, editedText)
	public.do("PATCH", notePath, editBody, editKey, patientHeaders, 404)
	public.do("DELETE", notePath, "", deleteKey, patientHeaders, 404)
	staff.do("PATCH", notePath, editBody, editKey, renamedCookie, 401)
	staff.do("DELETE", notePath, "", deleteKey, renamedCookie, 401)

	adminHeaders := headers(identity.Superadmin)
	deleteHeaders := headers(identity.Superadmin)
	deleteHeaders["If-Match"] = `"1"`
	staff.do("PATCH", notePath, editBody, editKey, map[string]string{"Cookie": adminHeaders["Cookie"]}, 403)
	staff.do("DELETE", notePath, "", deleteKey, adminHeaders, 400)
	staff.do("PATCH", notePath, editBody, "", adminHeaders, 400)
	staff.do("PATCH", notePath, `{"text":" ","version":1}`, editKey, adminHeaders, 422)

	var otherID string
	if err := db.QueryRowContext(ctx, `INSERT INTO patients (mobile,first_name,last_name)
		VALUES ('09000000082','Other','Fixture') RETURNING id`).Scan(&otherID); err != nil {
		t.Fatal(err)
	}
	otherPath := "/staff/patients/" + otherID + "/notes/" + doctorNote.ID
	staff.do("PATCH", otherPath, editBody, editKey, adminHeaders, 404)
	staff.do("DELETE", otherPath, "", deleteKey, deleteHeaders, 404)

	// Force audit insertion to fail and check that neither a change nor a retry
	// receipt survives. The same key must be usable once auditing works again.
	if _, err := db.ExecContext(ctx, `ALTER TABLE patient_internal_note_audit ADD CONSTRAINT fixture_fail CHECK (false) NOT VALID`); err != nil {
		t.Fatal(err)
	}
	staff.do("PATCH", notePath, editBody, editKey, adminHeaders, 503)
	staff.do("DELETE", notePath, "", deleteKey, deleteHeaders, 503)
	var savedText string
	var savedVersion int64
	if err := db.QueryRowContext(ctx, `SELECT body,version FROM patient_internal_notes WHERE id=$1`, doctorNote.ID).
		Scan(&savedText, &savedVersion); err != nil || savedText != previousText || savedVersion != 1 {
		t.Fatalf("failed audit did not roll back note change: version=%d, err=%v", savedVersion, err)
	}
	if _, err := db.ExecContext(ctx, `ALTER TABLE patient_internal_note_audit DROP CONSTRAINT fixture_fail`); err != nil {
		t.Fatal(err)
	}

	started := time.Now().Add(-time.Second)
	expected := doctorNote
	expected.Text = editedText
	expected.Version++
	t.Run("concurrent duplicate edits", func(t *testing.T) {
		for _, name := range []string{"first request", "duplicate request"} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				client := identityTestClient{t, router, testStaffOrigin}
				edited := readTestJSON[identity.Note](t, client.do("PATCH", notePath, editBody, editKey, adminHeaders, 200))
				if edited != expected {
					t.Fatal("edit or replay changed author metadata, returned wrong text, or incremented version twice")
				}
			})
		}
	})
	problem := func(response *httptest.ResponseRecorder, code string) {
		t.Helper()
		if data := readTestJSON[map[string]map[string]string](t, response); data["error"]["code"] != code {
			t.Fatalf("expected error %q", code)
		}
	}
	problem(staff.do("PATCH", notePath, `{"text":"different fixture","version":1}`, editKey, adminHeaders, 409), "idempotency_conflict")
	problem(staff.do("PATCH", notePath, editBody, "note-other-edit-key", adminHeaders, 409), "stale_version")
	problem(staff.do("DELETE", notePath, "", deleteKey, deleteHeaders, 409), "stale_version")
	page := readTestJSON[identity.NotePage](t, staff.do("GET", path, "", "", headers(identity.Doctor), 200))
	var found bool
	for _, note := range page.Items {
		found = found || note == expected
	}
	if !found {
		t.Fatal("edited note was not visible to staff")
	}

	deleteHeaders["If-Match"] = `"2"`
	if response := staff.do("DELETE", notePath, "", deleteKey, deleteHeaders, 204); response.Body.Len() != 0 {
		t.Fatal("delete returned a body")
	}
	staff.do("DELETE", notePath, "", deleteKey, deleteHeaders, 204)
	staff.do("DELETE", notePath, "", "note-other-delete-key", deleteHeaders, 404)
	staff.do("PATCH", notePath, editBody, editKey, adminHeaders, 404)
	staff.do("POST", path, fmt.Sprintf(`{"text":%q}`, previousText), "note-fixture-doctor-id", headers(identity.Doctor), 404)
	page = readTestJSON[identity.NotePage](t, staff.do("GET", path, "", "", headers(identity.Doctor), 200))
	if len(page.Items) != 3 {
		t.Fatalf("unexpected active note count after delete: %d", len(page.Items))
	}
	for _, note := range page.Items {
		if note.ID == doctorNote.ID {
			t.Fatal("deleted note remained visible")
		}
	}
	staff.do("GET", path+"?cursor="+doctorNote.ID, "", "", adminHeaders, 200)
	var deleted bool
	if err := db.QueryRowContext(ctx, `SELECT body IS NULL FROM patient_internal_notes WHERE id=$1`, doctorNote.ID).
		Scan(&deleted); err != nil || !deleted {
		t.Fatalf("deleted note body was not cleared: %v", err)
	}

	rows, err := db.QueryContext(ctx, `SELECT to_jsonb(e) FROM patient_internal_note_audit e ORDER BY occurred_at`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for _, operation := range []string{"Edit", "Delete"} {
		var raw []byte
		if !rows.Next() {
			t.Fatalf("missing %s audit record: %v", operation, rows.Err())
		}
		if err := rows.Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var fields map[string]string
		if err := json.Unmarshal(raw, &fields); err != nil {
			t.Fatal(err)
		}
		at, err := time.Parse(time.RFC3339Nano, fields["occurred_at"])
		if len(fields) != 3 || fields["operation"] != operation || fields["actor_id"] != admin.ID ||
			err != nil || at.Before(started) || at.After(time.Now().Add(time.Second)) {
			t.Fatalf("audit record does not match the three approved fields for %s", operation)
		}
	}
	if rows.Next() || rows.Err() != nil {
		t.Fatalf("unexpected extra audit record or query error: %v", rows.Err())
	}

	for _, response := range []string{
		public.do("GET", "/patient/me", "", "", patientHeaders, 200).Body.String(),
		staff.do("GET", "/staff/patients/"+id+"/timeline", "", "", adminHeaders, 200).Body.String(),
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
