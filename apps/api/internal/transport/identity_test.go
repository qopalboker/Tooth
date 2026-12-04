package transport

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"bita.invalid/clinic/api/internal/database"
	"bita.invalid/clinic/api/internal/identity"
	"bita.invalid/clinic/api/internal/platform"
	"github.com/pressly/goose/v3"
	"github.com/redis/go-redis/v9"
)

func identityTestStores(t *testing.T) (*sql.DB, *redis.Client) {
	t.Helper()
	return identityTestStoresAt(t, 0)
}

func identityTestStoresAt(t *testing.T, version int64) (*sql.DB, *redis.Client) {
	t.Helper()
	dsn, redisURL := os.Getenv("BITA_TEST_IDENTITY_DB"), os.Getenv("BITA_TEST_IDENTITY_REDIS")
	if dsn == "" || redisURL == "" {
		t.Skip("set BITA_TEST_IDENTITY_DB and BITA_TEST_IDENTITY_REDIS for disposable loopback services")
	}
	dbURL, err := url.Parse(dsn)
	if err != nil || dbURL.Hostname() != "127.0.0.1" || dbURL.User.Username() != "bita_phase2" {
		t.Fatal("identity tests require the dedicated loopback PostgreSQL instance")
	}
	redisOptions, err := redis.ParseURL(redisURL)
	if err != nil || !strings.HasPrefix(redisOptions.Addr, "127.0.0.1:") {
		t.Fatal("identity tests require loopback Redis")
	}
	ctx := context.Background()
	admin, err := platform.OpenDatabase(dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	schema := "identity_test_" + strings.ReplaceAll(time.Now().Format("150405.000000000"), ".", "_")
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.ExecContext(ctx, "DROP SCHEMA "+schema+" CASCADE") })
	values := dbURL.Query()
	values.Set("search_path", schema)
	dbURL.RawQuery = values.Encode()
	db, err := platform.OpenDatabase(dbURL.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	migrator, err := database.Migrator(db)
	if err != nil {
		t.Fatal(err)
	}
	migrate := func() ([]*goose.MigrationResult, error) {
		if version > 0 {
			return migrator.UpTo(ctx, version)
		}
		return migrator.Up(ctx)
	}
	up, err := migrate()
	if err != nil || len(up) == 0 {
		t.Fatalf("migration failed: %v", err)
	}
	up, err = migrate()
	if err != nil || len(up) != 0 {
		t.Fatalf("migration retry failed: %v", err)
	}
	cache := redis.NewClient(redisOptions)
	t.Cleanup(func() { _ = cache.Close() })
	if err := cache.Ping(ctx).Err(); err != nil {
		t.Fatal(err)
	}
	return db, cache
}

const testPatientOrigin = "https://bita.invalid"
const testOTPCode = "428031"

type identityTestClient struct {
	t       *testing.T
	handler http.Handler
	origin  string
}

func (c identityTestClient) do(method, path, body, key string, headers map[string]string, status int) *httptest.ResponseRecorder {
	c.t.Helper()
	req := httptest.NewRequest(method, c.origin+"/api/v1"+path, strings.NewReader(body))
	req.Header.Set("Origin", c.origin)
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	w := httptest.NewRecorder()
	c.handler.ServeHTTP(w, req)
	if w.Code != status {
		c.t.Fatalf("%s %s: got %d, want %d (%s)", method, path, w.Code, status, w.Body)
	}
	return w
}

func readTestJSON[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(w.Body.Bytes(), &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func TestPatientIdentity(t *testing.T) {
	db, redis := identityTestStores(t)
	ctx := context.Background()
	service := identity.NewFixture(db, redis, t.Name()+time.Now().String(), testOTPCode, "synthetic-captcha")
	router := API(nil)
	RegisterIdentity(router, service, IdentityOptions{PatientOrigin: testPatientOrigin, ConsultationDrafts: true})
	c := identityTestClient{t, router, testPatientOrigin}
	c.do("POST", "/public/login/otp", `{"mobile":"09000000001"}`, "csrf-test-idem-key", map[string]string{"Origin": "https://other.invalid"}, 403)
	begin := func(mobile, key string, status int) *httptest.ResponseRecorder {
		return c.do("POST", "/public/login/otp", `{"mobile":"`+mobile+`"}`, key, nil, status)
	}
	first := readTestJSON[identity.Challenge](t, begin("+۹۸ ۹۰۰-۰۰۰۰۰۰۱", "login-otp-synthetic-1", 202))
	replay := readTestJSON[identity.Challenge](t, begin("09000000001", "login-otp-synthetic-1", 202))
	if first != replay {
		t.Fatal("duplicate send returned a different challenge")
	}
	begin("09000000002", "login-otp-synthetic-1", 409)
	begin("09000000001", "login-otp-synthetic-2", 429)
	otp := func(id, code string) string { return `{"challenge_id":"` + id + `","otp":"` + code + `"}` }
	c.do("POST", "/public/login/verify", otp(first.ID, "123456"), "incorrect-otp-test-1", nil, 422)
	login := readTestJSON[identity.PatientLogin](t, c.do("POST", "/public/login/verify", otp(first.ID, testOTPCode), "correct-otp-test-1", nil, 200))
	if login.ProfileProof == "" || login.Patient != nil {
		t.Fatal("new patient should need profile completion")
	}
	c.do("POST", "/public/login/verify", otp(first.ID, testOTPCode), "different-correct-1", nil, 422)
	profile := `{"proof":"` + login.ProfileProof + `","first_name":"مینا","last_name":"آزمایشی"}`
	response := c.do("POST", "/public/login/profile", profile, "new-profile-idem-1", nil, 200)
	cookie := response.Result().Cookies()[0]
	if !cookie.HttpOnly || !cookie.Secure || cookie.Domain != "" || cookie.SameSite != http.SameSiteLaxMode {
		t.Fatal("insecure session cookie")
	}
	c.do("POST", "/public/login/profile", profile, "different-profile-key", nil, 409)
	info := readTestJSON[struct {
		identity.Patient
		CSRF string `json:"csrf_token"`
	}](t, c.do("GET", "/patient/me", "", "", map[string]string{"Cookie": cookie.String()}, 200))
	if info.FirstName != "مینا" || info.Blocked || info.CSRF == "" {
		t.Fatal("incorrect patient account")
	}
	if _, err := db.ExecContext(ctx, "UPDATE patients SET blocked = true WHERE id = $1", info.ID); err != nil {
		t.Fatal(err)
	}
	c.do("DELETE", "/patient/session", "", "", map[string]string{"Cookie": cookie.String()}, 403)
	c.do("DELETE", "/patient/session", "", "", map[string]string{"Cookie": cookie.String(), "X-CSRF-Token": info.CSRF}, 204)
	c.do("GET", "/patient/me", "", "", map[string]string{"Cookie": cookie.String()}, 401)

	expiring := readTestJSON[identity.Challenge](t, begin("09000000002", "login-expired-demo-1", 202))
	if err := redis.PExpire(ctx, "identity:otp:"+expiring.ID, time.Millisecond).Err(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	c.do("POST", "/public/login/verify", otp(expiring.ID, testOTPCode), "expired-otp-fixture-1", nil, 410)
	throttled := readTestJSON[identity.Challenge](t, begin("09000000003", "login-rate-demo-1", 202))
	for range 5 {
		c.do("POST", "/public/login/verify", otp(throttled.ID, "000000"), "bad-otp-fixture-000", nil, 422)
	}
	c.do("POST", "/public/login/verify", otp(throttled.ID, testOTPCode), "rate-otp-fixture-1", nil, 429)

	var blockedID string
	if err := db.QueryRowContext(ctx, `INSERT INTO patients (mobile, first_name, last_name, blocked)
		VALUES ('09000000004', 'مینا', 'آزمایشی', true) RETURNING id`).Scan(&blockedID); err != nil {
		t.Fatal(err)
	}
	c.do("POST", "/public/consultation-drafts", `{"mobile":"09000000004","first_name":"نام دیگر"}`, "draft-reject-details", nil, 400)
	draft := readTestJSON[identity.Draft](t, c.do("POST", "/public/consultation-drafts", `{}`, "draft-create-demo-key", nil, 201))
	replayedDraft := readTestJSON[identity.Draft](t, c.do("POST", "/public/consultation-drafts", `{}`, "draft-create-demo-key", nil, 201))
	if draft != replayedDraft {
		t.Fatal("draft retry changed the credential or expiry")
	}
	if _, err := redis.Get(ctx, "identity:draft-expiry:"+draft.ID).Int64(); err != nil {
		t.Fatal("expected only numeric draft expiry")
	}
	if n, err := redis.Exists(ctx, "identity:draft:"+draft.ID).Result(); err != nil || n != 0 {
		t.Fatal("draft must not persist patient details")
	}
	draftPath := "/public/consultation-drafts/" + draft.ID
	headers := map[string]string{draftTokenHeader: draft.Credential}
	number := `{"mobile":"09000000004"}`
	c.do("POST", draftPath+"/otp", number, "no-captcha-demo-key", headers, 422)
	c.do("POST", draftPath+"/captcha", `{"confirmed":false,"version":1,"mobile":"09000000004","captcha_token":"synthetic-captcha"}`, "unconfirmed-draft-key", headers, 422)
	c.do("POST", draftPath+"/captcha", `{"confirmed":true,"version":1,"mobile":"09000000004","captcha_token":"wrong"}`, "wrong-captcha-demo-key", headers, 422)
	c.do("POST", draftPath+"/captcha", `{"confirmed":true,"version":1,"mobile":"09000000004","captcha_token":"synthetic-captcha"}`, "captcha-approved-demo-key", headers, 200)
	c.do("POST", draftPath+"/otp", `{"mobile":"09000000005"}`, "draft-wrong-mobile-0001", headers, 422)
	draftOTP := readTestJSON[identity.Challenge](t, c.do("POST", draftPath+"/otp", number, "draft-send-demo-0001", headers, 202))
	data, err := redis.HGetAll(ctx, "identity:otp:"+draftOTP.ID).Result()
	if err != nil || data["mobile"] != "" || !identity.ValidToken(data["subject"]) {
		t.Fatal("landing OTP must contain a derived binding and no stored number")
	}
	c.do("POST", draftPath+"/otp", number, "draft-send-demo-0002", headers, 422)
	c.do("POST", "/public/login/verify", otp(draftOTP.ID, testOTPCode), "otp-wrong-purpose-key", nil, 410)
	details := func(code, mobile string) string {
		return `{"challenge_id":"` + draftOTP.ID + `","otp":"` + code + `","mobile":"` + mobile +
			`","first_name":"نام دیگر","last_name":"آزمایشی"}`
	}
	c.do("POST", draftPath+"/complete", details(testOTPCode, "09000000005"), "verify-wrong-mobile-1", headers, 410)
	c.do("POST", draftPath+"/complete", details("000000", "09000000004"), "verify-wrong-code-001", headers, 422)
	blockedLogin := readTestJSON[identity.PatientLogin](t, c.do("POST", draftPath+"/complete", details(testOTPCode, "09000000004"), "draft-complete-test-1", headers, 200))
	c.do("POST", draftPath+"/complete", details(testOTPCode, "09000000004"), "draft-complete-test-1", headers, 200)
	if blockedLogin.Patient == nil || !blockedLogin.Patient.Blocked || blockedLogin.Patient.ID != blockedID || blockedLogin.Patient.FirstName != "مینا" {
		t.Fatal("landing identity did not preserve the existing blocked account")
	}

	defaultRouter := API(nil)
	RegisterIdentity(defaultRouter, service, IdentityOptions{PatientOrigin: testPatientOrigin})
	defaultClient := identityTestClient{t, defaultRouter, testPatientOrigin}
	defaultClient.do("POST", "/public/consultation-drafts", `{}`, "draft-disabled-by-default", nil, 404)
}

// Most domain tests exercise staff who have already passed onboarding. Keep
// their original profile fields, including legacy doctors without a display name.
func createActiveStaffFixture(ctx context.Context, db *sql.DB, service *identity.Service, session string, input identity.StaffAccountInput) (identity.Staff, error) {
	account, err := service.CreateStaff(ctx, session, input)
	if err != nil {
		return identity.Staff{}, err
	}
	_, err = db.ExecContext(ctx, `UPDATE staff_accounts SET onboarding_required=false WHERE id=$1`, account.ID)
	return account, err
}
