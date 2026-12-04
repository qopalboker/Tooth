package transport

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"bita.invalid/clinic/api/internal/chat"
	"bita.invalid/clinic/api/internal/identity"
	"bita.invalid/clinic/api/internal/media"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

func mediaTestStorage(t *testing.T) (*s3.Client, string) {
	t.Helper()
	endpoint := os.Getenv("BITA_TEST_MEDIA_S3_ENDPOINT")
	if endpoint == "" {
		t.Skip("set BITA_TEST_MEDIA_S3_ENDPOINT for disposable loopback MinIO")
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Scheme != "http" || parsed.Hostname() != "127.0.0.1" || parsed.User != nil {
		t.Fatal("media tests require loopback MinIO")
	}
	ctx := context.Background()
	storage := s3.New(s3.Options{
		Region: "us-east-1", BaseEndpoint: aws.String(endpoint), UsePathStyle: true,
		Credentials:                credentials.NewStaticCredentialsProvider("bita-fixture-local", "synthetic-fixture-only-key", ""),
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
	})
	bucket := "bita-media-test-" + fmt.Sprint(time.Now().UnixNano())
	if _, err := storage.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: &bucket}); err != nil {
		t.Fatal(err)
	}
	return storage, bucket
}

func TestPrivateAttachments(t *testing.T) {
	storage, bucket := mediaTestStorage(t)
	db, redis := identityTestStores(t)
	ctx := context.Background()
	service := identity.NewFixture(db, redis, t.Name()+time.Now().String(), testOTPCode, "synthetic-captcha")
	router := API(nil)
	RegisterIdentity(router, service, IdentityOptions{
		PatientOrigin: testPatientOrigin, StaffOrigin: testStaffOrigin, Chat: chat.New(db, service),
		Media: media.New(db, service, storage, bucket),
	})
	c := identityTestClient{t, router, testPatientOrigin}
	staff := identityTestClient{t, router, testStaffOrigin}
	patientID, owner := chatPatientFixture(t, service, "09000000271", "media-owner")
	_, other := chatPatientFixture(t, service, "09000000272", "media-other")
	const password = "local-media-fixture"
	if err := identity.BootstrapStaff(ctx, db, "fixture-admin", password); err != nil {
		t.Fatal(err)
	}
	_, adminSession, err := service.StaffLogin(ctx, "fixture-admin", password, "", "192.0.2.21")
	if err != nil {
		t.Fatal(err)
	}
	staffHeaders := func(username string, role identity.Role) map[string]string {
		if _, err := createActiveStaffFixture(ctx, db, service, adminSession, identity.StaffAccountInput{Username: username, Password: password, Role: role}); err != nil {
			t.Fatal(err)
		}
		_, session, err := service.StaffLogin(ctx, username, password, "", "192.0.2.21")
		if err != nil {
			t.Fatal(err)
		}
		return map[string]string{"Cookie": staffCookie + "=" + session, "X-CSRF-Token": service.CSRF("staff", session)}
	}
	doctor := staffHeaders("media-doctor", identity.Doctor)
	assistant := staffHeaders("media-assistant", identity.Assistant)
	secretary := staffHeaders("media-secretary", identity.Secretary)

	const creationKey = "media-consultation-original"
	create := func(issue, key string, headers map[string]string, status int) string {
		body := fmt.Sprintf(`{"tooth_selection":"unknown","tooth_ids":[],"issue_type":%q,"consent_version":"consultation-v1","consent_locale":"en","consented":true}`, issue)
		return readTestJSON[chat.ConsultationOutcome](t, c.do("POST", "/patient/consultations", body, key, headers, status)).ConversationID
	}
	conversation := create("tooth_pain", creationKey, owner, 201)
	create("tooth_pain", "media-redirected-consultation", owner, 200)
	otherID := create("other", "media-other-consultation", other, 201)
	patientScope := "/patient/conversations/" + conversation
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGNQCjAFAAE/AKjVnUqoAAAAAElFTkSuQmCC")
	if err != nil {
		t.Fatal(err)
	}
	grantInput := func(size int, mimeHint string) string {
		return fmt.Sprintf(`{"filename":"fixture.png","byte_size":%d,"mime_hint":%q}`, size, mimeHint)
	}
	grant := func(scope, key string, size int, headers map[string]string) media.Upload {
		return readTestJSON[media.Upload](t, c.do("POST", scope+"/uploads", grantInput(size, "image/png"), key, headers, 201))
	}
	put := func(id string, payload []byte, headers map[string]string, status int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPut, testPatientOrigin+"/api/v1/patient/uploads/"+id+"/content", bytes.NewReader(payload))
		req.Header.Set("Origin", testPatientOrigin)
		req.Header.Set("Content-Type", "image/png")
		for name, value := range headers {
			req.Header.Set(name, value)
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		if response.Code != status {
			t.Fatalf("put attachment returned %d, want %d: %s", response.Code, status, response.Body)
		}
	}
	link := func(ids []string, key string, status int) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(map[string][]string{"attachment_ids": ids})
		if err != nil {
			t.Fatal(err)
		}
		return c.do("POST", patientScope+"/initial-attachments", string(body), key, owner, status)
	}

	c.do("POST", patientScope+"/uploads", grantInput(len(png), "image/png"), "media-before-authentication", nil, 401)
	c.do("POST", patientScope+"/uploads", grantInput(len(png), "image/png"), "media-cross-owner", other, 404)
	c.do("POST", patientScope+"/uploads", grantInput(int(media.MaxBytes)+1, "image/png"), "media-oversized-upload-key", owner, 413)
	c.do("POST", patientScope+"/uploads", grantInput(len(png), "image/svg+xml"), "media-unapproved-format-key", owner, 415)
	initial := grant(patientScope, "media-attachment-grant-first", len(png), owner)
	if replay := grant(patientScope, "media-attachment-grant-first", len(png), owner); replay.ID != initial.ID {
		t.Fatal("grant retry returned a different upload")
	}
	c.do("POST", patientScope+"/uploads", grantInput(len(png)+1, "image/png"), "media-attachment-grant-first", owner, 409)
	c.do("GET", "/patient/uploads/"+initial.ID, "", "", other, 404)
	c.do("GET", "/patient/attachments/"+initial.ID+"/content", "", "", owner, 404)
	put(initial.ID, png, other, 404)
	put(initial.ID, bytes.Repeat([]byte("X"), len(png)), owner, 415)
	put(initial.ID, png, owner, 202)
	put(initial.ID, png, owner, 202)
	changed := bytes.Clone(png)
	changed[len(changed)-1] ^= 1
	put(initial.ID, changed, owner, 409)
	if got := readTestJSON[media.Upload](t, c.do("GET", "/patient/uploads/"+initial.ID, "", "", owner, 200)); got.State != "ready" {
		t.Fatal("stored upload did not become ready")
	}
	c.do("GET", "/patient/attachments/"+initial.ID+"/content", "", "", owner, 404)

	foreign := grant("/patient/conversations/"+otherID, "media-foreign-attachment-key", len(png), other)
	put(foreign.ID, png, other, 202)
	link([]string{initial.ID, foreign.ID}, creationKey, 422)
	list := func(scope string, headers map[string]string) []media.Attachment {
		return readTestJSON[media.Attachments](t, c.do("GET", scope+"/attachments", "", "", headers, 200)).Items
	}
	if len(list(patientScope, owner)) != 0 {
		t.Fatal("failed linking attempt made a partial batch visible")
	}
	link([]string{initial.ID}, "media-redirected-consultation", 404)

	expiring := grant(patientScope, "media-lease-expiry-fixture", len(png), owner)
	if _, err := db.ExecContext(ctx, `UPDATE attachments SET expires_at=now()-INTERVAL '1 second' WHERE id=$1`, expiring.ID); err != nil {
		t.Fatal(err)
	}
	put(expiring.ID, png, owner, 410)
	c.do("GET", "/patient/uploads/"+expiring.ID, "", "", owner, 410)

	overLimit := make([]byte, int(media.MaxBytes)+1)
	imageBytes := overLimit[:media.MaxBytes]
	copy(imageBytes, png)
	maximum := grant(patientScope, "media-exact-size-boundary", len(imageBytes), owner)
	put(maximum.ID, overLimit, owner, 413)
	put(maximum.ID, imageBytes, owner, 202)
	ids := []string{initial.ID, maximum.ID}
	for len(ids) < 11 {
		upload := grant(patientScope, fmt.Sprintf("media-batch-upload-%02d", len(ids)), len(png), owner)
		put(upload.ID, png, owner, 202)
		ids = append(ids, upload.ID)
	}
	link(ids, creationKey, 422)
	link([]string{initial.ID, initial.ID}, creationKey, 422)
	for range 2 {
		link(ids[:10], creationKey, 200)
	}
	if len(list(patientScope, owner)) != 10 {
		t.Fatal("ten linked files were not visible")
	}
	link([]string{initial.ID}, creationKey, 409)
	c.do("GET", "/patient/attachments/"+ids[10]+"/content", "", "", owner, 404)

	content := "/patient/attachments/" + initial.ID + "/content"
	saved := c.do("GET", content, "", "", owner, 200)
	if !bytes.Equal(saved.Body.Bytes(), png) || saved.Header().Get("Content-Type") != "image/png" ||
		saved.Header().Get("Cache-Control") != "private, no-store" || saved.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("private proxy returned incorrect content or headers")
	}
	c.do("GET", content, "", "", nil, 401)
	c.do("GET", content, "", "", other, 404)
	c.do("GET", patientScope+"/attachments", "", "", other, 404)
	c.do("GET", content, "", "", map[string]string{"Cookie": owner["Cookie"], "Range": "bytes=0-7"}, 206)
	c.do("GET", content, "", "", map[string]string{"Cookie": owner["Cookie"], "Range": "bytes=0-7,8-12"}, 416)
	for _, headers := range []map[string]string{assistant, secretary} {
		staff.do("GET", "/staff/conversations/"+conversation+"/attachments", "", "", headers, 200)
		staff.do("GET", "/staff/attachments/"+initial.ID+"/content", "", "", headers, 200)
	}
	admin := map[string]string{"Cookie": staffCookie + "=" + adminSession}
	staff.do("GET", "/staff/conversations/"+conversation+"/attachments", "", "", admin, 403)
	staff.do("GET", "/staff/attachments/"+initial.ID+"/content", "", "", admin, 403)
	staff.do("GET", "/staff/attachments/"+initial.ID+"/content", "", "", doctor, 200)
	record := "/staff/patients/" + patientID + "/attachments"
	staff.do("GET", record, "", "", assistant, 403)
	items := readTestJSON[media.Attachments](t, staff.do("GET", record, "", "", doctor, 200))
	if len(items.Items) != 10 || items.Items[0].ConversationID != conversation {
		t.Fatal("authorized patient record did not show the linked files")
	}
	var downloads int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM patient_staff_activity WHERE action='attachment_downloaded'`).Scan(&downloads); err != nil || downloads != 3 {
		t.Fatal("authorized staff downloads did not create their audit entries")
	}

	var object string
	if err := db.QueryRowContext(ctx, `SELECT storage_id FROM attachments WHERE id=$1`, initial.ID).Scan(&object); err != nil {
		t.Fatal(err)
	}
	direct, err := http.Get(aws.ToString(storage.Options().BaseEndpoint) + "/" + bucket + "/private-chat/" + object)
	if err != nil {
		t.Fatal(err)
	}
	_ = direct.Body.Close()
	if direct.StatusCode != 403 {
		t.Fatalf("anonymous storage status = %d, want 403", direct.StatusCode)
	}

	pending := grant(patientScope, "media-pending-before-block", len(png), owner)
	staff.do("PUT", "/staff/patients/"+patientID+"/block-state", `{"blocked":true,"version":1}`, "media-block-before-upload", secretary, 200)
	put(pending.ID, png, owner, 403)
	c.do("POST", patientScope+"/uploads", grantInput(len(png), "image/png"), "media-new-grant-blocked", owner, 403)
	link(ids[:10], creationKey, 403)
	c.do("GET", content, "", "", owner, 200)
}
