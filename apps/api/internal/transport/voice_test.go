package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bita.invalid/clinic/api/internal/chat"
	"bita.invalid/clinic/api/internal/identity"
	"bita.invalid/clinic/api/internal/media"
)

func TestVoiceMessageAttachments(t *testing.T) {
	storage, bucket := mediaTestStorage(t)
	db, redis := identityTestStores(t)
	ctx := context.Background()
	service := identity.NewFixture(db, redis, t.Name()+time.Now().String(), testOTPCode, "synthetic-captcha")
	router := API(nil)
	RegisterIdentity(router, service, IdentityOptions{
		PatientOrigin: testPatientOrigin, StaffOrigin: testStaffOrigin,
		Chat: chat.New(db, service), Media: media.New(db, service, storage, bucket),
	})
	patient := identityTestClient{t, router, testPatientOrigin}
	staff := identityTestClient{t, router, testStaffOrigin}
	_, owner := chatPatientFixture(t, service, "09000000573", "voice-owner")
	_, other := chatPatientFixture(t, service, "09000000574", "voice-other")
	const password = "local-voice-fixture"
	if err := identity.BootstrapStaff(ctx, db, "voice-admin", password); err != nil {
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
	adminSession, admin := staffLogin("voice-admin")
	if _, err := createActiveStaffFixture(ctx, db, service, adminSession, identity.StaffAccountInput{
		Username: "voice-doctor", Password: password, Role: identity.Doctor,
	}); err != nil {
		t.Fatal(err)
	}
	_, doctor := staffLogin("voice-doctor")
	const consultation = `{"tooth_selection":"unknown","tooth_ids":[],"issue_type":"tooth_pain","consent_version":"consultation-v1","consent_locale":"en","consented":true}`
	id := readTestJSON[chat.ConsultationOutcome](t, patient.do("POST", "/patient/consultations",
		consultation, "voice-consultation-fixture", owner, 201)).ConversationID
	patientPath, staffPath := "/patient/conversations/"+id, "/staff/conversations/"+id

	grant := func(client identityTestClient, scope, mime, key, purpose string, headers map[string]string, size, status int) string {
		t.Helper()
		payload := fmt.Sprintf(`{"filename":"synthetic-voice","byte_size":%d,"mime_hint":%q,"purpose":%q}`, size, mime, purpose)
		result := client.do("POST", scope+"/uploads", payload, key, headers, status)
		return readTestJSON[media.Upload](t, result).ID
	}
	put := func(client identityTestClient, realm, uploadID string, headers map[string]string, data []byte, expected int) string {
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
		return resp.Body.String()
	}
	send := func(client identityTestClient, scope string, headers map[string]string, number, status int, uploadID string) chat.MessageOutcome {
		t.Helper()
		input := chat.MessageInput{ClientID: chatCommandID(number), AttachmentIDs: []string{uploadID}}
		body, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		return readTestJSON[chat.MessageOutcome](t, client.do("POST", scope+"/messages", string(body), input.ClientID, headers, status))
	}

	// A browser WebM often has no duration in its container header.
	webm := syntheticVoice(t, "libopus", "webm", "300", "-live", "1")
	mp4 := syntheticVoice(t, "aac", "mp4", "300", "-movflags", "+faststart")
	tooLong := syntheticVoice(t, "libopus", "webm", "300.1", "-live", "1")
	wrongCodec := syntheticVoice(t, "libvorbis", "webm", "1")
	longID := grant(patient, patientPath, "video/webm", "voice-long-disguised-video", "message", owner, len(tooLong), 201)
	if body := put(patient, "patient", longID, owner, tooLong, 422); !strings.Contains(body, "voice_too_long") {
		t.Fatalf("duration limit did not return its public error: %s", body)
	}
	send(patient, patientPath, owner, 219, 409, longID)
	badID := grant(patient, patientPath, "audio/webm", "voice-wrong-codec-grant", "message", owner, len(wrongCodec), 201)
	put(patient, "patient", badID, owner, wrongCodec, 415)
	grant(patient, patientPath, "audio/mp4", "voice-denied-initial-grant", "initial", owner, len(mp4), 415)
	hiddenInitial := grant(patient, patientPath, "application/octet-stream", "voice-hidden-initial-grant", "initial", owner, len(mp4), 201)
	put(patient, "patient", hiddenInitial, owner, mp4, 415)

	webmID := grant(patient, patientPath, "audio/webm", "voice-opus-upload-grant", "message", owner, len(webm), 201)
	put(patient, "patient", webmID, owner, webm, 202)
	put(patient, "patient", webmID, owner, webm, 202)
	mp4ID := grant(staff, staffPath, "audio/mp4", "voice-aac-upload-grant", "message", doctor, len(mp4), 201)
	put(staff, "staff", mp4ID, doctor, mp4, 202)
	originalPath := "/patient/attachments/" + webmID + "/content"
	staffVoice := "/staff/attachments/" + mp4ID + "/content"
	const variant = "?variant=playback"
	patient.do("GET", originalPath, "", "", owner, 404)
	patient.do("GET", originalPath+variant, "", "", owner, 404)
	original := send(patient, patientPath, owner, 220, 201, webmID)
	if replay := send(patient, patientPath, owner, 220, 201, webmID); original != replay {
		t.Fatal("voice command replay changed the message")
	}
	send(staff, staffPath, doctor, 221, 201, mp4ID)
	pending := patient.do("GET", originalPath+variant, "", "", owner, 503)
	if pending.Header().Get("Retry-After") == "" {
		t.Fatal("missing conversion retry hint")
	}
	staff.do("GET", staffVoice+variant, "", "", admin, 403)
	patient.do("GET", originalPath+variant, "", "", other, 404)
	page := readTestJSON[chat.MessagePage](t, staff.do("GET", staffPath+"/messages", "", "", doctor, 200))
	if len(page.Items) != 2 || len(page.Items[0].Attachments) != 1 || len(page.Items[1].Attachments) != 1 {
		t.Fatalf("voice messages were not attached: %+v", page)
	}
	byID := make(map[string]media.Attachment)
	for _, message := range page.Items {
		file := message.Attachments[0]
		byID[file.ID] = file
	}
	for _, spec := range []struct {
		id, mime string
		duration int
	}{
		{webmID, "audio/webm", 300000},
		{mp4ID, "audio/mp4", 300000},
	} {
		file := byID[spec.id]
		if file.ContentType != spec.mime || file.DurationMS != spec.duration {
			t.Fatalf("voice attachment metadata mismatch: %+v", file)
		}
	}
	workerContext, stopWorker := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		media.NewVoiceWorker(db, storage, bucket).Run(workerContext, slog.New(slog.NewTextHandler(io.Discard, nil)))
	}()
	defer func() { stopWorker(); <-done }()
	deadline := time.Now().Add(20 * time.Second)
	for {
		var count int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM attachments WHERE voice_playback_bytes IS NOT NULL`).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("worker did not produce both compatible versions: %d", count)
		}
		time.Sleep(50 * time.Millisecond)
	}
	for _, spec := range []struct {
		client   identityTestClient
		path     string
		headers  map[string]string
		original []byte
		mime     string
		codec    string
	}{
		{patient, originalPath, owner, webm, "audio/mp4", "aac"},
		{staff, staffVoice, doctor, mp4, "audio/webm", "opus"},
	} {
		result := spec.client.do("GET", spec.path, "", "", spec.headers, 200)
		if !bytes.Equal(result.Body.Bytes(), spec.original) {
			t.Fatal("worker changed original bytes")
		}
		converted := spec.client.do("GET", spec.path+variant, "", "", spec.headers, 200)
		if converted.Header().Get("Content-Type") != spec.mime || converted.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("unexpected converted headers: %v", converted.Header())
		}
		file := filepath.Join(t.TempDir(), "playback")
		if err := os.WriteFile(file, converted.Body.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		stream, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_name,channels",
			"-of", "csv=p=0", file).Output()
		if err != nil || strings.TrimSpace(string(stream)) != spec.codec+",1" {
			t.Fatalf("unexpected converted codec and channels: %q, %v", stream, err)
		}
		ranged := map[string]string{"Cookie": spec.headers["Cookie"], "Range": "bytes=0-1"}
		partial := spec.client.do("GET", spec.path+variant, "", "", ranged, 206)
		if !bytes.Equal(partial.Body.Bytes(), converted.Body.Bytes()[:2]) {
			t.Fatal("converted Range response did not match the stored copy")
		}
	}
	staff.do("GET", staffVoice+variant, "", "", admin, 403)
	patient.do("GET", originalPath+variant, "", "", other, 404)
}

func syntheticVoice(t *testing.T, codec, format, duration string, options ...string) []byte {
	t.Helper()
	filename := filepath.Join(t.TempDir(), "synthetic-voice")
	args := []string{"-v", "error", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000", "-t", duration,
		"-ac", "1", "-c:a", codec, "-b:a", "32k", "-f", format}
	args = append(args, options...)
	if output, err := exec.Command("ffmpeg", append(args, filename)...).CombinedOutput(); err != nil {
		t.Fatalf("generate synthetic voice fixture: %v: %s", err, output)
	}
	data, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
