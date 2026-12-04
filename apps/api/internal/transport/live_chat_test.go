package transport

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"bita.invalid/clinic/api/internal/chat"
	"bita.invalid/clinic/api/internal/identity"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func chatCommandID(n int) string { return fmt.Sprintf("7f000000-0000-4000-8000-%012d", n) }

type testSocketAck struct {
	Type  string          `json:"type"`
	ID    string          `json:"command_id"`
	Data  json.RawMessage `json:"data"`
	Error string          `json:"error"`
}

func TestLiveChatAcrossRealms(t *testing.T) {
	db, redis := identityTestStores(t)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	service := identity.NewFixture(db, redis, t.Name()+time.Now().String(), testOTPCode, "synthetic-captcha")
	chatService := chat.New(db, service)
	router := API(nil)
	RegisterIdentity(router, service, IdentityOptions{PatientOrigin: testPatientOrigin, StaffOrigin: testStaffOrigin, Chat: chatService})
	server := httptest.NewServer(router)
	defer server.Close()
	patient := identityTestClient{t, router, testPatientOrigin}
	staff := identityTestClient{t, router, testStaffOrigin}
	patientID, owner := chatPatientFixture(t, service, "09000000371", "live-owner")
	_, other := chatPatientFixture(t, service, "09000000372", "live-other")
	const password = "local-chat-fixture"
	if err := identity.BootstrapStaff(ctx, db, "live-admin", password); err != nil {
		t.Fatal(err)
	}
	staffSession := func(name string) map[string]string {
		t.Helper()
		_, session, err := service.StaffLogin(ctx, name, password, "", "192.0.2.31")
		if err != nil {
			t.Fatal(err)
		}
		return map[string]string{"Cookie": staffCookie + "=" + session, "X-CSRF-Token": service.CSRF("staff", session)}
	}
	admin := staffSession("live-admin")
	createStaff := func(name string, role identity.Role) (identity.Staff, map[string]string) {
		t.Helper()
		account, err := createActiveStaffFixture(ctx, db, service, strings.TrimPrefix(admin["Cookie"], staffCookie+"="),
			identity.StaffAccountInput{Username: name, Password: password, Role: role})
		if err != nil {
			t.Fatal(err)
		}
		return account, staffSession(name)
	}
	assignee, _ := createStaff("live-assignee", identity.Doctor)
	_, doctor := createStaff("live-doctor", identity.Doctor)
	_, assistant := createStaff("live-assistant", identity.Assistant)
	_, secretary := createStaff("live-secretary", identity.Secretary)
	create := func(headers map[string]string, issue, key string) string {
		t.Helper()
		body := fmt.Sprintf(`{"tooth_selection":"unknown","tooth_ids":[],"issue_type":%q,"consent_version":"consultation-v1","consent_locale":"en","consented":true}`, issue)
		return readTestJSON[chat.ConsultationOutcome](t, patient.do("POST", "/patient/consultations", body, key, headers, 201)).ConversationID
	}
	id := create(owner, "tooth_pain", "live-fixture-first-key")
	oldWithWinner := create(owner, "after_root_canal", "live-fixture-second-key")
	foreign := create(other, "tooth_pain", "live-fixture-foreign-key")
	const notificationsPath = "/staff/notifications"
	notifications := func(headers map[string]string) []chat.StaffNotification {
		t.Helper()
		return readTestJSON[struct{ Items []chat.StaffNotification }](t,
			staff.do("GET", notificationsPath, "", "", headers, 200)).Items
	}
	if notices := readTestJSON[struct {
		Items []chat.StaffNotification `json:"items"`
	}](t,
		staff.do("GET", notificationsPath, "", "", admin, 200)); len(notices.Items) != 0 {
		t.Fatal("superadmin received conversation notifications")
	}
	staff.do("GET", notificationsPath, "", "", owner, 401)
	for _, headers := range []map[string]string{doctor, assistant, secretary} {
		items := notifications(headers)
		if len(items) != 3 || items[2].Type != "conversation.created" || items[2].ConversationID != id {
			t.Fatalf("unexpected staff consultation notifications: %+v", items)
		}
	}
	staff.do("PUT", "/staff/conversations/"+id+"/assignee", fmt.Sprintf(`{"assignee_id":%q}`, assignee.ID),
		"live-fixture-assign-key", admin, 204)
	patientMessages := "/patient/conversations/" + id + "/messages"
	staffMessages := "/staff/conversations/" + id + "/messages"

	dial := func(realm, origin string, headers map[string]string, status int) *websocket.Conn {
		t.Helper()
		host := strings.TrimPrefix(testPatientOrigin, "https://")
		if realm == "staff" {
			host = strings.TrimPrefix(testStaffOrigin, "https://")
		}
		conn, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/api/v1/"+realm+"/ws",
			&websocket.DialOptions{Host: host, HTTPHeader: http.Header{"Origin": {origin}, "Cookie": {headers["Cookie"]}}})
		if resp == nil || resp.StatusCode != status || (status == 101) != (err == nil) {
			t.Fatalf("unexpected socket handshake for %s: %v (status %v)", realm, err, resp)
		}
		if conn != nil {
			t.Cleanup(func() { _ = conn.CloseNow() })
		} else {
			_ = resp.Body.Close()
		}
		return conn
	}
	command := func(conn *websocket.Conn, input socketCommand) testSocketAck {
		t.Helper()
		if err := wsjson.Write(ctx, conn, input); err != nil {
			t.Fatal(err)
		}
		for {
			var ack testSocketAck
			if err := wsjson.Read(ctx, conn, &ack); err != nil {
				t.Fatal(err)
			}
			if ack.ID == input.ID && ack.Type == "ack" {
				return ack
			}
		}
	}
	subscribe := func(conn *websocket.Conn, n int, topic, resource, cursor string) testSocketAck {
		t.Helper()
		return command(conn, socketCommand{Type: "subscribe", ID: chatCommandID(n), Topic: topic, ResourceID: resource, Cursor: cursor})
	}
	encode := func(value any) json.RawMessage {
		t.Helper()
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	outcome := func(ack testSocketAck) chat.MessageOutcome {
		t.Helper()
		var result chat.MessageOutcome
		if ack.Error != "" || json.Unmarshal(ack.Data, &result) != nil {
			t.Fatalf("unexpected message ack: %+v", ack)
		}
		return result
	}
	sendREST := func(client identityTestClient, path string, headers map[string]string, input chat.MessageInput, status int) chat.MessageOutcome {
		t.Helper()
		resp := client.do("POST", path, string(encode(input)), input.ClientID, headers, status)
		return readTestJSON[chat.MessageOutcome](t, resp)
	}
	sendWS := func(conn *websocket.Conn, resource string, number int, input chat.MessageInput) testSocketAck {
		t.Helper()
		return command(conn, socketCommand{Type: "message.send", ID: chatCommandID(number),
			ConversationID: resource, Data: encode(input)})
	}

	dial("patient", testStaffOrigin, owner, 403)
	dial("patient", "", owner, 403)
	dial("patient", testPatientOrigin, admin, 401)
	adminWS := dial("staff", testStaffOrigin, admin, 101)
	if ack := subscribe(adminWS, 48, "inbox", "", ""); ack.Error != "forbidden" {
		t.Fatalf("appointment access opened the conversation inbox: %+v", ack)
	}
	if ack := subscribe(adminWS, 49, "requests", "", ""); ack.Error != "" {
		t.Fatalf("superadmin could not subscribe to requests: %+v", ack)
	}
	otherWS := dial("patient", testPatientOrigin, other, 101)
	if ack := subscribe(otherWS, 1, "conversation", id, ""); ack.Error != "not_found" {
		t.Fatalf("other patient subscribed: %+v", ack)
	}
	ownerWS := dial("patient", testPatientOrigin, owner, 101)
	initial := subscribe(ownerWS, 2, "conversation", id, "")
	var start struct{ Cursor string }
	if initial.Error != "" || json.Unmarshal(initial.Data, &start) != nil || start.Cursor == "" {
		t.Fatalf("unexpected subscribe ack: %+v", initial)
	}
	assistantWS := dial("staff", testStaffOrigin, assistant, 101)
	if ack := subscribe(assistantWS, 3, "conversation", id, ""); ack.Error != "" {
		t.Fatalf("assistant could not subscribe: %+v", ack)
	}
	input := chat.MessageInput{ClientID: chatCommandID(10), Body: "Synthetic doctor's non-assignee reply"}
	first := sendREST(staff, staffMessages, doctor, input, 201)
	secondInput := chat.MessageInput{ClientID: chatCommandID(11), Body: "Synthetic assistant's non-assignee reply", ReplyTo: first.MessageID}
	second := outcome(sendWS(assistantWS, id, 4, secondInput))
	repeat := sendREST(staff, staffMessages, assistant, secondInput, 201)
	if second != repeat || second.Seq != first.Seq+1 {
		t.Fatalf("WS/REST replay or sequence mismatch: %+v %+v", second, repeat)
	}
	secondInput.Body = "Changed synthetic payload"
	sendREST(staff, staffMessages, assistant, secondInput, 409)
	_ = ownerWS.CloseNow()
	third := sendREST(staff, staffMessages, secretary, chat.MessageInput{ClientID: chatCommandID(12), Body: "Secretary reply while owner was offline"}, 201)
	sendREST(staff, staffMessages, admin, chat.MessageInput{ClientID: chatCommandID(13), Body: "Unauthorized synthetic reply"}, 403)
	staff.do("GET", staffMessages, "", "", admin, 403)
	patient.do("GET", patientMessages, "", "", other, 404)
	for _, headers := range []map[string]string{doctor, assistant, secretary} {
		history := readTestJSON[chat.MessagePage](t, staff.do("GET", staffMessages, "", "", headers, 200))
		if len(history.Items) != 3 || history.Items[0].ID != third.MessageID || history.Items[1].ReplyTo != first.MessageID {
			t.Fatalf("incorrect independent message history: %+v", history)
		}
	}
	patient.do("GET", "/patient/sync?topic=conversation&resource_id="+id+"&cursor="+start.Cursor, "", "", owner, 200)
	patient.do("GET", "/patient/sync?topic=conversation&resource_id="+foreign+"&cursor="+start.Cursor, "", "", other, 422)

	ownerWS = dial("patient", testPatientOrigin, owner, 101)
	if ack := subscribe(ownerWS, 5, "conversation", id, start.Cursor); ack.Error != "" {
		t.Fatalf("could not resume: %+v", ack)
	}
	for _, message := range []chat.MessageOutcome{first, second, third} {
		var event chat.Event
		if err := wsjson.Read(ctx, ownerWS, &event); err != nil {
			t.Fatal(err)
		}
		var payload map[string]any
		if err := json.Unmarshal(event.Data, &payload); err != nil {
			t.Fatal(err)
		}
		if event.Type != "message.created" || event.ID == "" || payload["message_id"] != message.MessageID ||
			payload["seq"] != float64(message.Seq) || len(payload) != 3 {
			t.Fatalf("unexpected resumed event: %+v", event)
		}
	}
	patient.do("PUT", "/patient/conversations/"+id+"/read", fmt.Sprintf(`{"through_seq":%d}`, third.Seq), "", owner, 200)
	ownerReply := chat.MessageInput{ClientID: chatCommandID(14), Body: "Synthetic patient response"}
	if result := outcome(sendWS(ownerWS, id, 6, ownerReply)); result.Seq != third.Seq+1 {
		t.Fatalf("patient reply sequence: %+v", result)
	}
	startFeed := func(client identityTestClient, headers map[string]string, realm, topic string) chat.EventPage {
		return readTestJSON[chat.EventPage](t, client.do("GET", "/"+realm+
			"/sync?topic="+topic, "", "", headers, 200))
	}
	readCursor := startFeed(staff, assistant, "staff", "inbox").Cursor
	doctorCursor := startFeed(staff, doctor, "staff", "inbox").Cursor
	readAck := command(assistantWS, socketCommand{Type: "conversation.read", ID: chatCommandID(7), ConversationID: id,
		Data: encode(readCommand{ThroughSeq: third.Seq + 1})})
	if readAck.Error != "" {
		t.Fatalf("read ack: %+v", readAck)
	}
	receipt := readTestJSON[chat.EventPage](t, staff.do("GET", "/staff/sync?cursor="+readCursor, "", "", assistant, 200))
	otherFeed := readTestJSON[chat.EventPage](t, staff.do("GET", "/staff/sync?cursor="+doctorCursor, "", "", doctor, 200))
	if len(receipt.Items) != 1 || receipt.Items[0].Type != "conversation.read.changed" || len(otherFeed.Items) != 0 {
		t.Fatalf("read receipt was not private: %+v %+v", receipt, otherFeed)
	}

	blockPath := "/staff/patients/" + patientID + "/block-state"
	staff.do("PUT", blockPath, `{"blocked":true,"version":1}`, "chat-live-block-fixture", secretary, 200)
	reopening := chat.MessageInput{ClientID: chatCommandID(15), Body: "Synthetic reopening message"}
	if ack := sendWS(ownerWS, id, 8, reopening); ack.Error != "account_blocked" {
		t.Fatalf("old socket was not denied: %+v", ack)
	}
	sendREST(patient, patientMessages, owner, reopening, 403)
	patient.do("GET", patientMessages, "", "", owner, 200)
	staff.do("PUT", blockPath, `{"blocked":false,"version":2}`, "chat-live-unblock-fixture", assistant, 200)
	if len(notifications(doctor)) != 3 {
		t.Fatal("ordinary messages or the block state change sent a notification")
	}
	reopened := outcome(sendWS(ownerWS, id, 9, reopening))
	if reopened.Outcome != "reopened" || reopened.ConversationID != id ||
		reopened != sendREST(patient, patientMessages, owner, reopening, 201) {
		t.Fatalf("non-idempotent reopen: %+v", reopened)
	}

	winner := create(owner, "after_root_canal", "chat-live-new-winner")
	redirected := sendREST(patient, "/patient/conversations/"+oldWithWinner+"/messages", owner,
		chat.MessageInput{ClientID: chatCommandID(16), Body: "Draft must not be stored in either conversation"}, 200)
	if redirected.Outcome != "redirected" || redirected.ConversationID != winner || redirected.MessageID != "" {
		t.Fatalf("unexpected redirect: %+v", redirected)
	}
	closed := readTestJSON[chat.Conversation](t, patient.do("GET", "/patient/conversations/"+oldWithWinner, "", "", owner, 200))
	if closed.Status != "closed" {
		t.Fatal("redirect reactivated the closed chat")
	}
	var reopens, messageCount int
	if err := db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM outbox_events WHERE kind='conversation.reopened'),
		(SELECT count(*) FROM chat_messages WHERE conversation_id IN ($1,$2))`, oldWithWinner, winner).
		Scan(&reopens, &messageCount); err != nil || reopens != 1 || messageCount != 0 {
		t.Fatalf("non-atomic redirect/reopen: %d %d %v", reopens, messageCount, err)
	}
	for _, headers := range []map[string]string{doctor, assistant, secretary} {
		items := notifications(headers)
		if len(items) != 5 || items[1].Type != "conversation.reopened" || items[1].ConversationID != id || items[1].ReadAt != nil {
			t.Fatalf("expected one notice for the original reopened conversation: %+v", items)
		}
	}
	noticeID := notifications(doctor)[1].ID
	readNotice := notificationsPath + "/" + noticeID + "/read"
	staff.do("PUT", readNotice, "", "", map[string]string{"Cookie": doctor["Cookie"]}, 403)
	readOnce := staff.do("PUT", readNotice, "", "", doctor, 200)
	readAgain := staff.do("PUT", readNotice, "", "", doctor, 200)
	if readOnce.Body.String() != readAgain.Body.String() ||
		notifications(doctor)[1].ReadAt == nil || notifications(assistant)[1].ReadAt != nil {
		t.Fatal("notification read was not idempotent or recipient-scoped")
	}
	staff.do("PUT", notificationsPath+"/"+chatCommandID(99)+"/read", "", "", doctor, 404)
	encoded := staff.do("GET", notificationsPath, "", "", doctor, 200).Body.String()
	if strings.Contains(encoded, patientID) || strings.Contains(encoded, reopening.Body) {
		t.Fatal("notification list exposed private chat data")
	}

	requestCursor := startFeed(patient, owner, "patient", "requests").Cursor
	otherRequestCursor := startFeed(patient, other, "patient", "requests").Cursor
	staffRequestCursor := startFeed(staff, doctor, "staff", "requests").Cursor
	staff.do("GET", "/staff/sync?topic=requests", "", "", secretary, 200)
	requestWS := dial("staff", testStaffOrigin, doctor, 101)
	if ack := subscribe(requestWS, 17, "requests", "", staffRequestCursor); ack.Error != "" {
		t.Fatalf("request subscription failed: %+v", ack)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO outbox_events (dedupe_key,kind,payload) VALUES (
		'synthetic-request-status', 'appointment_request.changed', jsonb_build_object(
		'patient_id',$1::uuid,'request_id',$2::uuid,'version',2,'status','approved','internal_comment','Synthetic private field'))`,
		patientID, chatCommandID(30)); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range []struct {
		client   identityTestClient
		headers  map[string]string
		cursor   string
		path     string
		expected int
	}{
		{patient, owner, requestCursor, "/patient/sync", 1},
		{patient, other, otherRequestCursor, "/patient/sync", 0},
		{staff, doctor, staffRequestCursor, "/staff/sync", 1},
	} {
		page := readTestJSON[chat.EventPage](t, fixture.client.do("GET", fixture.path+"?topic=requests&cursor="+fixture.cursor,
			"", "", fixture.headers, 200))
		if len(page.Items) != fixture.expected {
			t.Fatalf("incorrect request audience: %+v", page)
		}
		for _, event := range page.Items {
			if event.Type != "appointment_request.changed" || strings.Contains(string(event.Data), "internal_comment") ||
				strings.Contains(string(event.Data), "patient_id") {
				t.Fatalf("invalid request projection: %s", event.Data)
			}
		}
	}

	var requestEvent chat.Event
	if err := wsjson.Read(ctx, requestWS, &requestEvent); err != nil || requestEvent.Type != "appointment_request.changed" {
		t.Fatalf("live request event: %+v %v", requestEvent, err)
	}

	if err := service.StaffLogout(ctx, strings.TrimPrefix(assistant["Cookie"], staffCookie+"=")); err != nil {
		t.Fatal(err)
	}
	for {
		var event chat.Event
		err := wsjson.Read(ctx, assistantWS, &event)
		if err == nil {
			continue
		}
		if websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
			t.Fatalf("revoked socket remained open: %v", err)
		}
		break
	}
}

func TestLiveChatSimultaneousCreateAndReopen(t *testing.T) {
	db, redis := identityTestStores(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	service := identity.NewFixture(db, redis, t.Name()+time.Now().String(), testOTPCode, "synthetic-captcha")
	domain := chat.New(db, service)
	patientID, owner := chatPatientFixture(t, service, "09000000471", "race-owner")
	patientSession := strings.TrimPrefix(owner["Cookie"], patientCookie+"=")
	const password = "local-chat-race-fixture"
	if err := identity.BootstrapStaff(ctx, db, "race-admin", password); err != nil {
		t.Fatal(err)
	}
	_, admin, err := service.StaffLogin(ctx, "race-admin", password, "", "192.0.2.31")
	if err != nil {
		t.Fatal(err)
	}
	type existing struct {
		id    string
		tooth int
	}
	var previous []existing
	consultation := func(tooth int) chat.ConsultationInput {
		return chat.ConsultationInput{ToothSelection: "selected", ToothIDs: []int{tooth}, IssueType: "tooth_pain",
			ConsentVersion: "consultation-v1", ConsentLocale: "en", Consented: true}
	}
	for i := 11; i <= 18; i++ {
		result, err := domain.CreateConsultation(ctx, patientSession, chatCommandID(i), consultation(i))
		if err != nil {
			t.Fatal(err)
		}
		previous = append(previous, existing{result.ConversationID, i})
	}
	blocked := true
	if _, err := service.UpdatePatientBlock(ctx, admin, patientID, "race-block-fixture", identity.BlockUpdate{
		Blocked: &blocked, Version: 1,
	}, domain.CloseForBlock); err != nil {
		t.Fatal(err)
	}
	blocked = false
	if _, err := service.UpdatePatientBlock(ctx, admin, patientID, "race-unblock-fixture", identity.BlockUpdate{
		Blocked: &blocked, Version: 2,
	}, domain.CloseForBlock); err != nil {
		t.Fatal(err)
	}

	for _, old := range previous {
		type outcome struct {
			kind string
			id   string
			err  error
		}
		createResults := make(chan outcome, 1)
		sendResults := make(chan outcome, 2)
		start := make(chan struct{})
		go func() {
			<-start
			result, err := domain.CreateConsultation(ctx, patientSession, chatCommandID(old.tooth+100), consultation(old.tooth))
			createResults <- outcome{result.Outcome, result.ConversationID, err}
		}()
		for range 2 {
			go func() {
				<-start
				result, err := domain.Send(ctx, "patient", patientSession, old.id, chat.MessageInput{
					ClientID: chatCommandID(old.tooth + 200), Body: "Synthetic concurrent message",
				})
				sendResults <- outcome{result.Outcome, result.ConversationID, err}
			}()
		}
		close(start)
		create, sent, replay := <-createResults, <-sendResults, <-sendResults
		if create.err != nil || sent.err != nil || replay.err != nil || sent != replay ||
			create.id != sent.id || (sent.kind != "reopened" && sent.kind != "redirected") ||
			(sent.kind == "reopened") != (create.kind == "redirected") {
			t.Fatalf("inconsistent race results: %+v %+v %+v", create, sent, replay)
		}
		var active, messages int
		err := db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM conversations
			WHERE patient_id=$1 AND tooth_ids=ARRAY[$2::integer] AND status='active'),
			(SELECT count(*) FROM chat_messages WHERE conversation_id=$3)`, patientID, old.tooth, old.id).
			Scan(&active, &messages)
		if err != nil || active != 1 || (sent.kind == "reopened" && messages != 1) ||
			(sent.kind == "redirected" && messages != 0) {
			t.Fatalf("race stored inconsistent rows: %d %d %v", active, messages, err)
		}
	}
}

func TestLiveChatCursorTracksCommitOrder(t *testing.T) {
	db, redis := identityTestStores(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	service := identity.NewFixture(db, redis, t.Name()+time.Now().String(), testOTPCode, "synthetic-captcha")
	domain := chat.New(db, service)
	patient, owner := chatPatientFixture(t, service, "09000000481", "order-owner")
	session := strings.TrimPrefix(owner["Cookie"], patientCookie+"=")
	scope := chat.FeedScope{Topic: "requests"}
	start, err := domain.Sync(ctx, "patient", session, scope, "")
	if err != nil {
		t.Fatal(err)
	}
	const event = `INSERT INTO outbox_events (dedupe_key,kind,payload) VALUES ($1,'appointment_request.changed',
		jsonb_build_object('patient_id',$2::uuid,'request_id',$3::uuid,'version',1,'status','pending_review'))`
	first, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Rollback()
	if _, err := first.ExecContext(ctx, event, "ordering-first-fixture", patient, chatCommandID(50)); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := db.ExecContext(ctx, event, "ordering-second-fixture", patient, chatCommandID(51))
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("second event advanced past the open transaction: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	pending, err := domain.Sync(ctx, "patient", session, scope, start.Cursor)
	if err != nil || pending.Cursor != start.Cursor || len(pending.Items) != 0 {
		t.Fatalf("uncommitted events became visible: %+v %v", pending, err)
	}
	if err := first.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	committed, err := domain.Sync(ctx, "patient", session, scope, pending.Cursor)
	if err != nil || len(committed.Items) != 2 || !strings.Contains(string(committed.Items[0].Data), chatCommandID(50)) ||
		!strings.Contains(string(committed.Items[1].Data), chatCommandID(51)) {
		t.Fatalf("ordered replay skipped or reordered an event: %+v %v", committed, err)
	}
}
