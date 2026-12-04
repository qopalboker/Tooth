package transport

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"bita.invalid/clinic/api/internal/chat"
	"bita.invalid/clinic/api/internal/identity"
	"bita.invalid/clinic/api/internal/media"
)

func TestLiveMessageAttachments(t *testing.T) {
	storage, bucket := mediaTestStorage(t)
	db, redis := identityTestStores(t)
	ctx := context.Background()
	service := identity.NewFixture(db, redis, t.Name()+time.Now().String(), testOTPCode, "synthetic-captcha")
	router := API(nil)
	RegisterIdentity(router, service, IdentityOptions{
		PatientOrigin: testPatientOrigin, StaffOrigin: testStaffOrigin, Chat: chat.New(db, service),
		Media: media.New(db, service, storage, bucket),
	})
	patient := identityTestClient{t, router, testPatientOrigin}
	staff := identityTestClient{t, router, testStaffOrigin}
	patientID, owner := chatPatientFixture(t, service, "09000000571", "message-owner")
	_, other := chatPatientFixture(t, service, "09000000572", "message-other")
	const password = "local-message-media-fixture"
	if err := identity.BootstrapStaff(ctx, db, "media-message-admin", password); err != nil {
		t.Fatal(err)
	}
	staffLogin := func(name string) (string, map[string]string) {
		t.Helper()
		_, session, err := service.StaffLogin(ctx, name, password, "", "192.0.2.21")
		if err != nil {
			t.Fatal(err)
		}
		return session, map[string]string{"Cookie": staffCookie + "=" + session, "X-CSRF-Token": service.CSRF("staff", session)}
	}
	adminSession, admin := staffLogin("media-message-admin")
	for name, role := range map[string]identity.Role{"media-message-doctor": identity.Doctor, "media-message-assistant": identity.Assistant} {
		if _, err := createActiveStaffFixture(ctx, db, service, adminSession, identity.StaffAccountInput{Username: name, Password: password, Role: role}); err != nil {
			t.Fatal(err)
		}
	}
	_, doctor := staffLogin("media-message-doctor")
	_, assistant := staffLogin("media-message-assistant")

	const createKey = "message-media-consultation"
	create := func(issues, key string, headers map[string]string) string {
		t.Helper()
		body := fmt.Sprintf(`{"tooth_selection":"unknown","tooth_ids":[],"issue_type":%q,"consent_version":"consultation-v1","consent_locale":"en","consented":true}`, issues)
		return readTestJSON[chat.ConsultationOutcome](t, patient.do("POST", "/patient/consultations", body, key, headers, 201)).ConversationID
	}
	id := create("tooth_pain", createKey, owner)
	foreignID := create("other", "media-message-foreign-consultation", other)
	patientScope := "/patient/conversations/" + id
	staffScope := "/staff/conversations/" + id
	grantPayload := func(length int, mime, purpose string) string {
		return fmt.Sprintf(`{"filename":"synthetic-media","byte_size":%d,"mime_hint":%q,"purpose":%q}`, length, mime, purpose)
	}
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGNQCjAFAAE/AKjVnUqoAAAAAElFTkSuQmCC")
	if err != nil {
		t.Fatal(err)
	}
	grant := func(client identityTestClient, scope string, headers map[string]string, key, purpose string) string {
		t.Helper()
		resp := client.do("POST", scope+"/uploads", grantPayload(len(png), "image/png", purpose), key, headers, 201)
		return readTestJSON[media.Upload](t, resp).ID
	}
	upload := func(client identityTestClient, realm, uploadID string, headers map[string]string, data []byte, expected int) {
		t.Helper()
		req := httptest.NewRequest("PUT", client.origin+"/api/v1/"+realm+"/uploads/"+uploadID+"/content", bytes.NewReader(data))
		req.Header.Set("Origin", client.origin)
		for name, value := range headers {
			req.Header.Set(name, value)
		}
		resp := httptest.NewRecorder()
		client.handler.ServeHTTP(resp, req)
		if resp.Code != expected {
			t.Fatalf("upload status %d, want %d: %s", resp.Code, expected, resp.Body)
		}
	}
	send := func(client identityTestClient, scope string, headers map[string]string, number, status int, ids ...string) chat.MessageOutcome {
		t.Helper()
		input := chat.MessageInput{ClientID: chatCommandID(number), AttachmentIDs: ids}
		body, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		return readTestJSON[chat.MessageOutcome](t, client.do("POST", scope+"/messages", string(body), input.ClientID, headers, status))
	}

	staff.do("POST", staffScope+"/uploads", grantPayload(len(png), "image/png", "message"), "message-media-denied-grant", assistant, 403)
	staff.do("POST", staffScope+"/uploads", grantPayload(len(png), "image/png", "message"), "message-media-denied-grant", admin, 403)
	foreign := grant(patient, "/patient/conversations/"+foreignID, other, "message-media-foreign-grant", "message")
	upload(patient, "patient", foreign, other, png, 202)
	send(patient, patientScope, owner, 101, 409, foreign)

	initial := grant(patient, patientScope, owner, "message-media-initial-grant", "")
	upload(patient, "patient", initial, owner, png, 202)
	send(patient, patientScope, owner, 102, 409, initial)
	ids := make([]string, 10)
	for index := range ids {
		ids[index] = grant(patient, patientScope, owner, fmt.Sprintf("message-media-grant-fixture-%d", index), "message")
		if index < len(ids)-1 {
			upload(patient, "patient", ids[index], owner, png, 202)
		}
	}
	if ids[0] != grant(patient, patientScope, owner, "message-media-grant-fixture-0", "message") {
		t.Fatal("retry allocated a second upload")
	}
	patient.do("POST", patientScope+"/initial-attachments", fmt.Sprintf(`{"attachment_ids":[%q]}`, ids[0]), createKey, owner, 422)
	patient.do("GET", "/patient/attachments/"+ids[0]+"/content", "", "", owner, 404)
	send(staff, staffScope, doctor, 103, 409, ids[0])
	send(staff, staffScope, assistant, 104, 403, ids[0])
	send(patient, patientScope, owner, 105, 422, append(append([]string{}, ids...), foreign)...)
	send(patient, patientScope, owner, 106, 422, ids[0], ids[0])
	send(patient, patientScope, owner, 107, 409, ids...)
	history := readTestJSON[chat.MessagePage](t, patient.do("GET", patientScope+"/messages", "", "", owner, 200))
	if len(history.Items) != 0 {
		t.Fatal("partial attachment linkage created a message")
	}
	upload(patient, "patient", ids[9], owner, png, 202)
	sent := send(patient, patientScope, owner, 107, 201, ids...)
	if sent.Seq != 2 || sent.Outcome != "created" {
		t.Fatalf("bad photo message outcome: %+v", sent)
	}
	send(patient, patientScope, owner, 108, 409, ids[0])
	if _, err := db.ExecContext(ctx, `UPDATE attachments SET expires_at=now()-interval '1 minute' WHERE id=$1`, ids[0]); err != nil {
		t.Fatal(err)
	}
	if replay := send(patient, patientScope, owner, 107, 201, ids...); replay != sent {
		t.Fatalf("idempotent send changed after upload expiry: %+v", replay)
	}
	history = readTestJSON[chat.MessagePage](t, staff.do("GET", staffScope+"/messages", "", "", assistant, 200))
	if len(history.Items) != 1 || len(history.Items[0].Attachments) != len(ids) {
		t.Fatalf("authorized message history did not include all attachments: %+v", history)
	}
	for i, attachment := range history.Items[0].Attachments {
		if attachment.ID != ids[i] || attachment.ContentType != "image/png" || attachment.ByteSize != int64(len(png)) {
			t.Fatalf("attachment metadata order or type mismatch: %+v", attachment)
		}
	}
	staff.do("GET", "/staff/attachments/"+ids[0]+"/content", "", "", admin, 403)
	patient.do("GET", "/patient/attachments/"+ids[0]+"/content", "", "", other, 404)
	saved := staff.do("GET", "/staff/attachments/"+ids[0]+"/content", "", "", assistant, 200)
	if !bytes.Equal(saved.Body.Bytes(), png) {
		t.Fatal("authorized staff got incorrect object content")
	}
	record := readTestJSON[media.Attachments](t, staff.do("GET", "/staff/patients/"+patientID+"/attachments", "", "", doctor, 200))
	if len(record.Items) != len(ids) {
		t.Fatal("patient record missed attachments from a message")
	}
	staffUpload := grant(staff, staffScope, doctor, "doctor-message-media-grant", "message")
	upload(staff, "staff", staffUpload, doctor, png, 202)
	send(staff, staffScope, doctor, 109, 201, staffUpload)

	blockPath := "/staff/patients/" + patientID + "/block-state"
	existingUpload := grant(patient, patientScope, owner, "message-media-before-block", "message")
	upload(patient, "patient", existingUpload, owner, png, 202)
	staff.do("PUT", blockPath, `{"blocked":true,"version":1}`, "media-message-block-fixture", admin, 200)
	send(patient, patientScope, owner, 110, 403, existingUpload)
	patient.do("POST", patientScope+"/uploads", grantPayload(len(png), "image/png", "message"), "media-message-blocked-grant", owner, 403)
	staff.do("PUT", blockPath, `{"blocked":false,"version":2}`, "media-message-unblock-fixture", admin, 200)
	newUpload := grant(patient, patientScope, owner, "message-media-after-unblock", "message")
	upload(patient, "patient", newUpload, owner, png, 202)
	reopened := send(patient, patientScope, owner, 111, 201, newUpload)
	if reopened.Outcome != "reopened" || reopened.ConversationID != id {
		t.Fatalf("media-only message did not reopen its conversation: %+v", reopened)
	}

	var eventCount int
	var publicMetadata bool
	err = db.QueryRowContext(ctx, `SELECT count(*), bool_or(payload ?| ARRAY['attachment_ids','storage_id','body','filename'])
		FROM outbox_events WHERE kind='message.created'`).Scan(&eventCount, &publicMetadata)
	if err != nil || eventCount != 3 || publicMetadata {
		t.Fatalf("message events did not match committed messages: %d %v %v", eventCount, publicMetadata, err)
	}
	details := patient.do("GET", patientScope+"/messages", "", "", owner, 200)
	if strings.Contains(details.Body.String(), "storage_id") || strings.Contains(details.Body.String(), "http://") {
		t.Fatal("message history exposed storage information")
	}
}
