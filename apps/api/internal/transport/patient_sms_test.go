package transport

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"bita.invalid/clinic/api/internal/chat"
	"bita.invalid/clinic/api/internal/database"
	"bita.invalid/clinic/api/internal/identity"
	"bita.invalid/clinic/api/internal/notifications"
)

type testSMS struct {
	mu           sync.Mutex
	now          time.Time
	calls        []int64
	messages     []string
	accepted     map[int64]time.Time
	loseResponse bool
	reject       bool
}

func (s *testSMS) SendEvent(_ context.Context, localID int64, _, body string) (time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, localID)
	if sent, ok := s.accepted[localID]; ok {
		return sent, nil
	}
	if s.reject {
		return time.Time{}, errors.New("mock provider unavailable")
	}
	s.messages = append(s.messages, body)
	s.accepted[localID] = s.now
	if s.loseResponse {
		s.loseResponse = false
		return time.Time{}, errors.New("mock timeout after acceptance")
	}
	return s.now, nil
}

func TestUnreadChatSMS(t *testing.T) {
	db, redis := identityTestStores(t)
	ctx := t.Context()
	accounts := identity.NewFixture(db, redis, t.Name()+time.Now().String(), testOTPCode, "synthetic-captcha")
	router := API(nil)
	RegisterIdentity(router, accounts, IdentityOptions{
		PatientOrigin: testPatientOrigin, StaffOrigin: testStaffOrigin, Chat: chat.New(db, accounts),
	})
	patient := identityTestClient{t, router, testPatientOrigin}
	staff := identityTestClient{t, router, testStaffOrigin}
	ownerID, owner := chatPatientFixture(t, accounts, "09000000381", "sms-owner")
	const secondToken = "0101010101010101010101010101010101010101010101010101010101010101"
	digest := sha256.Sum256([]byte(secondToken))
	if _, err := db.ExecContext(ctx, `INSERT INTO patient_sessions(token_hash,patient_id,expires_at)
		VALUES($1,$2,clock_timestamp()+interval '1 day')`, digest[:], ownerID); err != nil {
		t.Fatal(err)
	}
	secondDevice := map[string]string{
		"Cookie": patientCookie + "=" + secondToken, "X-CSRF-Token": accounts.CSRF("patient", secondToken),
	}
	const password = "synthetic-sms-staff-password"
	if err := identity.BootstrapStaff(ctx, db, "sms-admin", password); err != nil {
		t.Fatal(err)
	}
	_, admin, err := accounts.StaffLogin(ctx, "sms-admin", password, "", "192.0.2.31")
	if err != nil {
		t.Fatal(err)
	}
	doctor, err := createActiveStaffFixture(ctx, db, accounts, admin, identity.StaffAccountInput{
		Username: "sms-doctor", Password: password, Role: identity.Doctor,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, staffToken, err := accounts.StaffLogin(ctx, doctor.Username, password, "", "192.0.2.31")
	if err != nil {
		t.Fatal(err)
	}
	staffHeaders := map[string]string{
		"Cookie": staffCookie + "=" + staffToken, "X-CSRF-Token": accounts.CSRF("staff", staffToken),
	}
	id := readTestJSON[chat.ConsultationOutcome](t, patient.do("POST", "/patient/consultations",
		`{"tooth_selection":"unknown","tooth_ids":[],"issue_type":"tooth_pain",
		"consent_version":"consultation-v1","consent_locale":"en","consented":true}`, "sms-consultation-key", owner, 201)).ConversationID
	send := func(n int) int64 {
		t.Helper()
		out := staff.do("POST", "/staff/conversations/"+id+"/messages",
			fmt.Sprintf(`{"client_message_id":%q,"body":"synthetic private message"}`, chatCommandID(n)), chatCommandID(n), staffHeaders, 201)
		return readTestJSON[chat.MessageOutcome](t, out).Seq
	}
	read := func(seq int64) {
		t.Helper()
		patient.do("PUT", "/patient/conversations/"+id+"/read", fmt.Sprintf(`{"through_seq":%d}`, seq), "", secondDevice, 200)
	}
	pending := func(kind string) (time.Time, int) {
		t.Helper()
		var due time.Time
		var count int
		err := db.QueryRowContext(ctx, `SELECT COALESCE(min(due_at),'epoch'),count(*) FROM patient_sms_jobs
			WHERE patient_id=$1 AND kind=$2 AND state='pending'`, ownerID, kind).Scan(&due, &count)
		if err != nil {
			t.Fatal(err)
		}
		return due, count
	}
	const first = "chat_unread_first"
	const second = "chat_unread_second"
	expectOne := func(kind string) time.Time {
		t.Helper()
		due, count := pending(kind)
		if count != 1 {
			t.Fatalf("%s pending count = %d, want 1", kind, count)
		}
		return due
	}
	provider := &testSMS{accepted: map[int64]time.Time{}}
	worker := notifications.NewWorker(db, provider)
	process := func(now time.Time, wantJob, wantError bool) {
		t.Helper()
		provider.now = now
		got, err := worker.ProcessNext(ctx, now)
		if got != wantJob || (err != nil) != wantError {
			t.Fatalf("dispatch at %v: got (%v, %v), want job=%v error=%v", now, got, err, wantJob, wantError)
		}
	}

	patient.do("POST", "/patient/conversations/"+id+"/messages",
		fmt.Sprintf(`{"client_message_id":%q,"body":"synthetic patient message"}`, chatCommandID(100)),
		chatCommandID(100), owner, 201)
	if _, count := pending(first); count != 0 {
		t.Fatal("a patient message opened a patient reminder period")
	}
	before := time.Now()
	seq := send(101)
	due := expectOne(first)
	if due.Before(before.Add(20*time.Minute)) || due.After(time.Now().Add(20*time.Minute)) {
		t.Fatalf("incorrect first deadline: %v", due)
	}
	if send(101) != seq {
		t.Fatal("message replay changed sequence")
	}
	later := send(102)
	read(seq) // A partial read leaves the same continuous unread period active.
	if !expectOne(first).Equal(due) {
		t.Fatal("the additional message moved the first deadline")
	}
	process(due.Add(-time.Millisecond), false, false)
	read(later)
	process(due, false, false)

	send(103)
	due = expectOne(first)
	provider.now = due
	var peers sync.WaitGroup
	for range 8 {
		peers.Go(func() {
			if _, err := notifications.NewWorker(db, provider).ProcessNext(ctx, due); err != nil {
				t.Error(err)
			}
		})
	}
	peers.Wait()
	if len(provider.calls) != 1 || !expectOne(second).Equal(due.Add(time.Hour)) {
		t.Fatal("concurrent dispatch duplicated the first send or computed the wrong second deadline")
	}
	read(send(104))
	process(due.Add(time.Hour), false, false)

	send(105)
	due = expectOne(first)
	provider.loseResponse = true
	process(due, true, true)
	if _, count := pending(second); count != 0 {
		t.Fatal("second reminder scheduled before acceptance was known")
	}
	process(due.Add(time.Minute-time.Millisecond), false, false)
	process(due.Add(time.Minute), true, false)
	if provider.calls[1] != provider.calls[2] || !expectOne(second).Equal(due.Add(time.Hour)) {
		t.Fatal("retry must retain localid and schedule from original acceptance")
	}
	process(due.Add(time.Hour-time.Millisecond), false, false)
	process(due.Add(time.Hour), true, false)
	seq = send(106)
	process(due.Add(5*time.Hour), false, false)
	if len(provider.messages) != 3 {
		t.Fatalf("got %d accepted sends across periods, want 3", len(provider.messages))
	}
	for _, message := range provider.messages {
		if message != "شما یک پیام خوانده\u200cنشده از دکتر میرسلطانی دارید. برای مشاهده پیام، وارد حساب کاربری خود شوید." {
			t.Fatal("unexpected template or private chat data in SMS")
		}
	}

	read(seq)
	send(107)
	due = expectOne(first)
	provider.reject = true
	for _, offset := range []time.Duration{0, time.Minute, 3 * time.Minute, 7 * time.Minute, 15 * time.Minute} {
		process(due.Add(offset), true, true)
	}
	process(due.Add(time.Hour), false, false)
	if len(provider.messages) != 3 || len(provider.calls) != 9 {
		t.Fatal("failed dispatch retried beyond its budget or scheduled a second reminder")
	}
}

func drainTestSMS(t *testing.T, worker *notifications.Worker, now time.Time) {
	t.Helper()
	for range 50 {
		processed, err := worker.ProcessNext(t.Context(), now)
		if err != nil {
			t.Fatal(err)
		}
		if !processed {
			return
		}
	}
	t.Fatal("SMS queue did not drain")
}

func containsSMS(messages []string, text string) bool {
	for _, message := range messages {
		if strings.Contains(message, text) {
			return true
		}
	}
	return false
}

func TestPatientSMSMigrationUpgrade(t *testing.T) {
	db, _ := identityTestStoresAt(t, 26)
	ctx := t.Context()
	if _, err := db.ExecContext(ctx, `INSERT INTO staff_accounts (username,password_hash,role)
		VALUES ('sms-migration-admin', decode(repeat('00',49),'hex'), 'superadmin')`); err != nil {
		t.Fatal(err)
	}
	var patientID string
	if err := db.QueryRowContext(ctx, `INSERT INTO patients(mobile,first_name,last_name)
		VALUES('09000000391','Synthetic','Migration') RETURNING id`).Scan(&patientID); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	upcomingVisit := now.Add(48 * time.Hour)
	for _, visit := range []struct {
		start  time.Time
		status string
	}{
		{upcomingVisit, "confirmed"},
		{now.Add(time.Hour), "confirmed"},
		{now.Add(72 * time.Hour), "pending_review"},
	} {
		_, err := db.ExecContext(ctx, `WITH claim AS (
			INSERT INTO calendar_claims(id,doctor_id,service_code,starts_at,ends_at,status)
			SELECT gen_random_uuid(),id,'endodontics',$1,$1::timestamptz+interval '1 hour',$2
			FROM staff_accounts WHERE username='sms-migration-admin'
			RETURNING id
		)
		INSERT INTO appointments(id,patient_id,source) SELECT id,$3,'staff_manual' FROM claim`,
			visit.start, visit.status, patientID)
		if err != nil {
			t.Fatal(err)
		}
	}
	migrator, err := database.Migrator(db)
	if err != nil {
		t.Fatal(err)
	}
	result, err := migrator.UpTo(ctx, 27)
	if err != nil || len(result) != 1 {
		t.Fatalf("migration 26 to 27: %v / %v", result, err)
	}
	result, err = migrator.UpTo(ctx, 27)
	if err != nil || len(result) != 0 {
		t.Fatalf("migration replay: %v / %v", result, err)
	}
	var appointments, jobs int
	var due time.Time
	err = db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM appointments),count(*),min(due_at)
		FROM patient_sms_jobs WHERE patient_id=$1`, patientID).Scan(&appointments, &jobs, &due)
	if err != nil || appointments != 3 || jobs != 1 || !due.Equal(upcomingVisit.Add(-24*time.Hour)) {
		t.Fatalf("unexpected migration result: appointments=%d jobs=%d due=%v err=%v", appointments, jobs, due, err)
	}
}
