package transport

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"bita.invalid/clinic/api/internal/chat"
	"bita.invalid/clinic/api/internal/identity"
)

func TestConsultations(t *testing.T) {
	db, redis := identityTestStores(t)
	ctx := context.Background()
	service := identity.NewFixture(db, redis, t.Name()+time.Now().String(), testOTPCode, "synthetic-captcha")
	router := API(nil)
	RegisterIdentity(router, service, IdentityOptions{
		PatientOrigin: testPatientOrigin, StaffOrigin: testStaffOrigin, ConsultationDrafts: true,
		Chat: chat.New(db, service),
	})
	c := identityTestClient{t, router, testPatientOrigin}
	var ownerID string
	if err := db.QueryRowContext(ctx, `INSERT INTO patients (mobile, first_name, last_name)
		VALUES ('09000000095','Existing','Profile') RETURNING id`).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	draft := readTestJSON[identity.Draft](t, c.do("POST", "/public/consultation-drafts", "{}", "chat-draft-idempotency", nil, 201))
	draftPath := "/public/consultation-drafts/" + draft.ID
	draftHeaders := map[string]string{draftTokenHeader: draft.Credential}
	c.do("POST", draftPath+"/captcha", `{"confirmed":true,"version":1,"mobile":"09000000095","captcha_token":"synthetic-captcha"}`,
		"chat-captcha-verification", draftHeaders, 200)
	challenge := readTestJSON[identity.Challenge](t, c.do("POST", draftPath+"/otp", `{"mobile":"09000000095"}`, "chat-otp-begin-idempotency", draftHeaders, 202))
	complete := fmt.Sprintf(`{"challenge_id":%q,"otp":%q,"mobile":"09000000095","first_name":"New","last_name":"Name"}`, challenge.ID, testOTPCode)
	verified := c.do("POST", draftPath+"/complete", complete, "chat-otp-complete-key", draftHeaders, 200)
	login := readTestJSON[identity.PatientLogin](t, verified)
	if login.Patient == nil || login.Patient.ID != ownerID || login.Patient.FirstName != "Existing" {
		t.Fatal("landing identity replaced the existing account")
	}
	cookie := verified.Result().Cookies()[0]
	headers := map[string]string{
		"Cookie": cookie.Name + "=" + cookie.Value, "X-CSRF-Token": service.CSRF("patient", cookie.Value),
	}

	const endpoint = "/patient/consultations"
	body := func(selection, teeth, issue, description string) string {
		return fmt.Sprintf(`{"tooth_selection":%q,"tooth_ids":%s,"issue_type":%q,"description":%q,
			"consent_version":"consultation-v1","consent_locale":"en","consented":true}`, selection, teeth, issue, description)
	}
	original := body("selected", "[21,11,11]", "tooth_pain", "Original synthetic concern")
	c.do("POST", endpoint, original, "chat-unauthenticated", nil, 401)
	c.do("POST", endpoint, original, "chat-missing-csrf", map[string]string{"Cookie": headers["Cookie"]}, 403)
	for _, invalid := range []string{
		`{}`, body("unknown", "null", "tooth_pain", ""), body("unknown", "[11]", "tooth_pain", ""),
		body("selected", "[]", "tooth_pain", ""), body("selected", "[51]", "tooth_pain", ""), body("selected", "[10]", "tooth_pain", ""),
		strings.Replace(original, `"consented":true`, `"consented":false`, 1),
		body("unknown", "[]", "fixtured-unrecognized-issue", ""),
	} {
		c.do("POST", endpoint, invalid, "chat-invalid-input-reuse", headers, 422)
	}

	post := func(input, key string, status int) chat.ConsultationOutcome {
		return readTestJSON[chat.ConsultationOutcome](t, c.do("POST", endpoint, input, key, headers, status))
	}
	first := post(original, "chat-consultation-first", 201)
	if first.Outcome != "created" || !identity.ValidID(first.ConversationID) {
		t.Fatalf("unexpected creation outcome: %+v", first)
	}
	replay := post(body("selected", "[11,21]", "tooth_pain", "Original synthetic concern"), "chat-consultation-first", 201)
	if replay != first {
		t.Fatal("canonical retry returned a different outcome")
	}
	different := body("selected", "[11,21]", "tooth_pain", "Another synthetic concern")
	c.do("POST", endpoint, different, "chat-consultation-first", headers, 409)
	redirect := post(different, "chat-consultation-next", 200)
	if redirect.Outcome != "redirected" || redirect.ConversationID != first.ConversationID {
		t.Fatalf("unexpected redirection: %+v", redirect)
	}
	path := "/patient/conversations/" + first.ConversationID
	saved := readTestJSON[chat.Conversation](t, c.do("GET", path, "", "", headers, 200))
	if saved.Description != "Original synthetic concern" || saved.Title != "Tooth pain" ||
		saved.ToothIDs == nil || fmt.Sprint(*saved.ToothIDs) != "[11 21]" {
		t.Fatal("duplicate changed details or tooth normalization")
	}
	c.do("GET", path, "", "", nil, 401)
	otherChallenge, err := service.BeginLogin(ctx, "09000000096", "192.0.2.96", "chat-other-login-otp")
	if err != nil {
		t.Fatal(err)
	}
	otherProof, err := service.VerifyLogin(ctx, otherChallenge.ID, testOTPCode, "chat-other-verify-key")
	if err != nil {
		t.Fatal(err)
	}
	other, err := service.CompleteProfile(ctx, otherProof.ProfileProof, "Other", "Fixture", "chat-other-profile-key")
	if err != nil {
		t.Fatal(err)
	}
	otherHeaders := map[string]string{"Cookie": patientCookie + "=" + other.Session}
	c.do("GET", path, "", "", otherHeaders, 404)
	ownerSummary := readTestJSON[chat.PatientConversationSummary](t, c.do("GET", "/patient/conversations/summary", "", "", headers, 200))
	if ownerSummary.Latest == nil || ownerSummary.Latest.ID != first.ConversationID ||
		ownerSummary.Latest.Description != "" || ownerSummary.HasUnread {
		t.Fatal("patient conversation summary did not return the expected safe projection")
	}
	otherSummary := readTestJSON[chat.PatientConversationSummary](t, c.do("GET", "/patient/conversations/summary", "", "", otherHeaders, 200))
	if otherSummary.Latest != nil || otherSummary.HasUnread {
		t.Fatal("another patient saw a conversation summary")
	}
	otherList := readTestJSON[chat.Conversations](t, c.do("GET", "/patient/conversations", "", "", otherHeaders, 200))
	if len(otherList.Items) != 0 {
		t.Fatal("another patient saw a conversation")
	}

	unknown := body("unknown", "[]", "tooth_pain", "")
	priorUnknown := post(unknown, "chat-unknown-selection", 201)
	if priorUnknown.ConversationID == first.ConversationID {
		t.Fatal("unknown teeth were conflated with selected teeth")
	}
	distinct := post(body("selected", "[21,11]", "other", ""), "chat-different-issue", 201)
	if distinct.ConversationID == first.ConversationID {
		t.Fatal("different issues were conflated")
	}

	if _, err := db.ExecContext(ctx, `UPDATE conversations SET status='closed',closed_reason='patient' WHERE id=$1`, first.ConversationID); err != nil {
		t.Fatal(err)
	}
	const concurrent = 12
	type outcome struct {
		Status int
		chat.ConsultationOutcome
	}
	done := make(chan outcome, concurrent)
	var writers sync.WaitGroup
	for index := range concurrent {
		writers.Go(func() {
			req := httptest.NewRequest("POST", testPatientOrigin+"/api/v1"+endpoint, strings.NewReader(original))
			req.Header.Set("Origin", testPatientOrigin)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Idempotency-Key", fmt.Sprintf("chat-concurrent-writer-%d", index))
			for name, value := range headers {
				req.Header.Set(name, value)
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			value := outcome{Status: response.Code}
			_ = json.Unmarshal(response.Body.Bytes(), &value.ConsultationOutcome)
			done <- value
		})
	}
	writers.Wait()
	close(done)
	winnerID := ""
	created := 0
	for result := range done {
		if result.Status != 200 && result.Status != 201 {
			t.Fatalf("unexpected concurrent response: %+v", result)
		}
		if result.Outcome == "created" {
			created++
		}
		if winnerID == "" {
			winnerID = result.ConversationID
		}
		if result.ConversationID != winnerID || winnerID == first.ConversationID {
			t.Fatal("concurrent writers did not agree on the new conversation")
		}
	}
	if created != 1 {
		t.Fatalf("concurrent writers reported %d creations", created)
	}
	if got := post(original, "chat-consultation-first", 201); got != first {
		t.Fatal("retry after closing did not replay the original submission")
	}

	if _, err := db.ExecContext(ctx, `UPDATE patients SET blocked=true WHERE id=$1`, ownerID); err != nil {
		t.Fatal(err)
	}
	c.do("POST", endpoint, unknown, "chat-blocked-creation", headers, 403)
	c.do("POST", endpoint, original, "chat-consultation-first", headers, 403)
	c.do("GET", path, "", "", headers, 200)
	var conversations, events, appointments int
	if err := db.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM conversations),
		(SELECT count(*) FROM outbox_events WHERE kind='conversation.created'),
		(SELECT count(*) FROM outbox_events WHERE kind LIKE 'appointment%')`).Scan(&conversations, &events, &appointments); err != nil {
		t.Fatal(err)
	}
	if conversations != 4 || events != 4 || appointments != 0 {
		t.Fatalf("unexpected data: conversations=%d events=%d appointments=%d", conversations, events, appointments)
	}
}
