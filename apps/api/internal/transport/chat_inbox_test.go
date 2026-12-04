package transport

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"bita.invalid/clinic/api/internal/chat"
	"bita.invalid/clinic/api/internal/identity"
)

func chatPatientFixture(t *testing.T, service *identity.Service, mobile, suffix string) (string, map[string]string) {
	t.Helper()
	ctx := context.Background()
	challenge, err := service.BeginLogin(ctx, mobile, "192.0.2.41", "inbox-patient-otp-"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	proof, err := service.VerifyLogin(ctx, challenge.ID, testOTPCode, "inbox-patient-verify-"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	login, err := service.CompleteProfile(ctx, proof.ProfileProof, "Inbox", "Fixture", "inbox-patient-profile-"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	return login.Patient.ID, map[string]string{
		"Cookie": patientCookie + "=" + login.Session, "X-CSRF-Token": service.CSRF("patient", login.Session),
	}
}

func TestConversationInboxAndBlock(t *testing.T) {
	db, redis := identityTestStores(t)
	ctx := context.Background()
	service := identity.NewFixture(db, redis, t.Name()+time.Now().String(), testOTPCode, "synthetic-captcha")
	router := API(nil)
	RegisterIdentity(router, service, IdentityOptions{
		PatientOrigin: testPatientOrigin, StaffOrigin: testStaffOrigin, Chat: chat.New(db, service),
	})
	patient := identityTestClient{t, router, testPatientOrigin}
	staff := identityTestClient{t, router, testStaffOrigin}
	id, patientHeaders := chatPatientFixture(t, service, "09000000171", "owner")
	_, otherPatient := chatPatientFixture(t, service, "09000000172", "other")

	const password = "local-inbox-fixture"
	if err := identity.BootstrapStaff(ctx, db, "fixture-admin", password); err != nil {
		t.Fatal(err)
	}
	_, adminSession, err := service.StaffLogin(ctx, "fixture-admin", password, "", "192.0.2.11")
	if err != nil {
		t.Fatal(err)
	}
	staffHeaders := func(session string) map[string]string {
		return map[string]string{"Cookie": staffCookie + "=" + session, "X-CSRF-Token": service.CSRF("staff", session)}
	}
	staffLogin := func(username string, role identity.Role) map[string]string {
		if _, err := createActiveStaffFixture(ctx, db, service, adminSession, identity.StaffAccountInput{Username: username, Password: password, Role: role}); err != nil {
			t.Fatal(err)
		}
		_, session, err := service.StaffLogin(ctx, username, password, "", "192.0.2.11")
		if err != nil {
			t.Fatal(err)
		}
		return staffHeaders(session)
	}
	doctor := staffLogin("inbox-doctor-one", identity.Doctor)
	secondDoctor := staffLogin("inbox-doctor-two", identity.Doctor)
	assistant := staffLogin("inbox-assistant", identity.Assistant)
	secretary := staffLogin("inbox-secretary", identity.Secretary)
	admin := staffHeaders(adminSession)

	create := func(issue, key string, headers map[string]string) string {
		input := fmt.Sprintf(`{"tooth_selection":"unknown","tooth_ids":[],"issue_type":%q,"description":"Synthetic inbox detail",
			"consent_version":"consultation-v1","consent_locale":"en","consented":true}`, issue)
		return readTestJSON[chat.ConsultationOutcome](t, patient.do("POST", "/patient/consultations", input, key, headers, 201)).ConversationID
	}
	first := create("tooth_pain", "inbox-patient-first-chat", patientHeaders)
	second := create("other", "inbox-patient-second-chat", patientHeaders)
	third := create("after_root_canal", "inbox-patient-third-chat", patientHeaders)
	create("tooth_pain", "inbox-patient-other-chat", otherPatient)

	const inbox = "/staff/conversations"
	firstStaff := inbox + "/" + first
	staff.do("GET", inbox, "", "", admin, 403)
	staff.do("GET", inbox+"?recent=true", "", "", admin, 403)
	recent := readTestJSON[chat.Conversations](t, staff.do("GET", inbox+"?recent=true", "", "", assistant, 200))
	if len(recent.Items) != 4 || recent.NextCursor != "" {
		t.Fatal("unexpected dashboard conversation summary")
	}
	staff.do("GET", firstStaff, "", "", admin, 403)
	staff.do("GET", inbox+"/unread-count", "", "", admin, 403)
	staff.do("PUT", firstStaff+"/read", `{"through_seq":1}`, "", admin, 403)
	for _, headers := range []map[string]string{assistant, secretary, admin} {
		staff.do("POST", firstStaff+"/close", `{"version":1}`, "inbox-reject-staff-close-key", headers, 403)
	}
	patient.do("GET", "/patient/conversations/"+first, "", "", otherPatient, 404)
	patient.do("POST", "/patient/conversations/"+first+"/close", `{"version":1}`, "inbox-reject-patient-close-key", otherPatient, 404)
	filtered := readTestJSON[chat.Conversations](t, staff.do("GET", inbox+"?patient_id="+id+"&status=active&q=tooth_pain", "", "", doctor, 200))
	if len(filtered.Items) != 1 || filtered.Items[0].ID != first || !filtered.Items[0].Unread {
		t.Fatalf("unexpected staff inbox projection: %+v", filtered)
	}
	detail := staff.do("GET", firstStaff, "", "", doctor, 200)
	if strings.Contains(detail.Body.String(), "consent_version") || strings.Contains(detail.Body.String(), "notes") {
		t.Fatal("unrelated patient fields appeared in the conversation")
	}
	unread := func(headers map[string]string) int {
		return readTestJSON[map[string]int](t, staff.do("GET", inbox+"/unread-count", "", "", headers, 200))["unread_conversations"]
	}
	if unread(doctor) != 4 || unread(secondDoctor) != 4 {
		t.Fatal("new conversations were absent from the unread counters")
	}
	staff.do("PUT", firstStaff+"/read", `{"through_seq":2}`, "", doctor, 422)
	for range 2 {
		read := readTestJSON[chat.ReadOutcome](t, staff.do("PUT", firstStaff+"/read", `{"through_seq":1}`, "", doctor, 200))
		if read.UnreadConversations != 3 || read.ThroughSeq != 1 {
			t.Fatalf("unexpected read cursor: %+v", read)
		}
	}
	if unread(doctor) != 3 || unread(secondDoctor) != 4 {
		t.Fatal("reading one staff member's conversation changed another's count")
	}
	var readEvents int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM outbox_events WHERE kind='conversation.read.changed'`).Scan(&readEvents); err != nil || readEvents != 1 {
		t.Fatalf("unexpected read events: %d %v", readEvents, err)
	}

	assignees := readTestJSON[struct{ Items []chat.Assignee }](t, staff.do("GET", inbox+"/assignees", "", "", admin, 200))
	if len(assignees.Items) != 4 {
		t.Fatalf("unexpected eligible staff count: %d", len(assignees.Items))
	}
	staffIDs := map[string]string{}
	for _, item := range assignees.Items {
		staffIDs[item.Username] = item.ID
	}
	var adminID string
	if err := db.QueryRowContext(ctx, `SELECT id FROM staff_accounts WHERE role='superadmin'`).Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	doctorID, assistantID, secretaryID := staffIDs["inbox-doctor-one"], staffIDs["inbox-assistant"], staffIDs["inbox-secretary"]
	assign := func(path, target, key string, headers map[string]string, status int) {
		t.Helper()
		result := staff.do("PUT", path+"/assignee", fmt.Sprintf(`{"assignee_id":%q}`, target), key, headers, status)
		if status == 204 && result.Body.Len() != 0 {
			t.Fatal("assignment exposed a conversation projection")
		}
	}
	assign(firstStaff, adminID, "inbox-invalid-assignee", doctor, 422)
	assign(firstStaff, id, "inbox-patient-assignee", doctor, 422)
	assign(firstStaff, assistantID, "inbox-no-staff-session", patientHeaders, 401)
	actors := []struct {
		headers    map[string]string
		actorID    string
		assignment string
		next       string
	}{
		{doctor, doctorID, first, assistantID},
		{assistant, assistantID, second, secretaryID},
		{secretary, secretaryID, third, assistantID},
		{admin, adminID, first, secretaryID},
	}
	for _, actor := range actors {
		path := inbox + "/" + actor.assignment
		initial := "inbox-assign-initial-" + actor.actorID
		assign(path, doctorID, initial, actor.headers, 204)
		assign(path, actor.next, "inbox-assign-change-"+actor.actorID, actor.headers, 204)
		assign(path, doctorID, initial, actor.headers, 204)
		assign(path, actor.next, initial, actor.headers, 409)
		var before, after string
		var occurred time.Time
		if err := db.QueryRowContext(ctx, `SELECT previous_assignee_id, assignee_id, occurred_at
			FROM conversation_assignment_history WHERE conversation_id=$1 AND actor_id=$2 ORDER BY id DESC LIMIT 1`,
			actor.assignment, actor.actorID).Scan(&before, &after, &occurred); err != nil ||
			before != doctorID || after != actor.next || occurred.IsZero() {
			t.Fatalf("invalid assignment history: %q %q %s %v", before, after, occurred, err)
		}
	}
	var changes int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM conversation_assignment_history`).Scan(&changes); err != nil || changes != 8 {
		t.Fatalf("unexpected assignment history length: %d %v", changes, err)
	}
	var initial *string
	if err := db.QueryRowContext(ctx, `SELECT previous_assignee_id FROM conversation_assignment_history
		WHERE conversation_id=$1 ORDER BY id LIMIT 1`, first).Scan(&initial); err != nil || initial != nil {
		t.Fatalf("initial assignment should have no previous owner: %v %v", initial, err)
	}
	for _, headers := range []map[string]string{doctor, assistant, secretary} {
		list := readTestJSON[chat.Conversations](t, staff.do("GET", inbox, "", "", headers, 200))
		if len(list.Items) != 4 {
			t.Fatal("assignment restricted the staff inbox")
		}
		for _, item := range list.Items {
			if item.ID == first && (item.AssigneeID != secretaryID || item.AssigneeName != "inbox-secretary") {
				t.Fatalf("incorrect assignee in inbox: %+v", item)
			}
		}
		detail := readTestJSON[chat.Conversation](t, staff.do("GET", firstStaff, "", "", headers, 200))
		if detail.AssigneeID != secretaryID || detail.Description == "" {
			t.Fatal("staff detail is missing the assignee or consultation content")
		}
	}
	if unread(doctor) != 3 || unread(assistant) != 4 || unread(secretary) != 4 {
		t.Fatal("assignment changed a staff member's read state")
	}
	staff.do("PUT", firstStaff+"/read", `{"through_seq":1}`, "", assistant, 200)
	if unread(assistant) != 3 || unread(secretary) != 4 || unread(secondDoctor) != 4 {
		t.Fatal("reading as an assistant changed another staff member's cursor")
	}
	patientDetail := patient.do("GET", "/patient/conversations/"+first, "", "", patientHeaders, 200)
	if strings.Contains(patientDetail.Body.String(), "assignee") {
		t.Fatal("assignment data appeared in a patient response")
	}

	for range 2 {
		closed := readTestJSON[chat.CloseOutcome](t, staff.do("POST", firstStaff+"/close", `{"version":1}`, "inbox-doctor-first-close", doctor, 200))
		if closed.Status != "closed" || closed.Version != 2 {
			t.Fatalf("unexpected close outcome: %+v", closed)
		}
	}
	staff.do("POST", firstStaff+"/close", `{"version":1}`, "inbox-doctor-stale-close", doctor, 409)
	patient.do("POST", "/patient/conversations/"+second+"/close", `{"version":1}`, "inbox-patient-second-close", patientHeaders, 200)

	state := "/staff/patients/" + id + "/block-state"
	staff.do("PUT", state, `{"blocked":true,"version":1}`, "inbox-block-by-secretary", secretary, 200)
	listPath := "/patient/conversations?status=closed"
	for _, blocked := range []bool{true, false} {
		if !blocked {
			staff.do("PUT", state, `{"blocked":false,"version":2}`, "inbox-unblock-by-assistant", assistant, 200)
		}
		list := readTestJSON[chat.Conversations](t, patient.do("GET", listPath, "", "", patientHeaders, 200))
		if len(list.Items) != 3 {
			t.Fatalf("expected all three conversations to remain closed: %+v", list)
		}
		closed := readTestJSON[chat.Conversation](t, patient.do("GET", "/patient/conversations/"+third, "", "", patientHeaders, 200))
		if closed.Status != "closed" || closed.Version != 2 {
			t.Fatalf("unexpected conversation after block or unblock: %+v", closed)
		}
	}

	timeline := "/staff/patients/" + id + "/timeline"
	doctorTimeline := readTestJSON[struct{ Items []identity.ActivityItem }](t, staff.do("GET", timeline, "", "", doctor, 200))
	adminTimeline := readTestJSON[struct{ Items []identity.ActivityItem }](t, staff.do("GET", timeline, "", "", admin, 200))
	if len(doctorTimeline.Items) != 1 || doctorTimeline.Items[0].Action != "conversation_closed" || len(adminTimeline.Items) != 0 {
		t.Fatalf("unexpected staff timeline projections: %+v %+v", doctorTimeline, adminTimeline)
	}
	var changedEvents int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM outbox_events WHERE kind='conversation.changed'`).Scan(&changedEvents); err != nil || changedEvents != 3 {
		t.Fatalf("unexpected closure events: %d %v", changedEvents, err)
	}
}
