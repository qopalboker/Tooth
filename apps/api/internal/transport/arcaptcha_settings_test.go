package transport

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"bita.invalid/clinic/api/internal/identity"
)

type captchaRoundTripper func(*http.Request) (*http.Response, error)

func (roundTrip captchaRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return roundTrip(request)
}

func TestArCaptchaSettings(t *testing.T) {
	const settingsPath = "/staff/settings/arcaptcha"
	const publicPath = "/public/consultation-captcha"
	const draftPath = "/public/consultation-drafts"
	const password = "synthetic-arcaptcha-admin-password"
	const changeKey = "fixture-captcha-settings-update"
	const mobile = "09000000953"
	db, cache := identityTestStores(t)
	ctx := t.Context()
	settings := identity.NewArCaptchaSettings(db, strings.Repeat("ee", 32), identity.ArCaptcha{})
	accounts := identity.NewWithFixtureOTP(db, cache, t.Name(), testOTPCode, settings)
	if err := identity.BootstrapStaff(ctx, db, "captcha-admin", password); err != nil {
		t.Fatal(err)
	}
	admin, headers := loginPaymentStaff(t, accounts, "captcha-admin", password)
	router := API(nil)
	RegisterIdentity(router, accounts, IdentityOptions{
		PatientOrigin: testPatientOrigin, StaffOrigin: testStaffOrigin, ArCaptcha: settings,
	})
	staff := identityTestClient{t, router, testStaffOrigin}
	patient := identityTestClient{t, router, testPatientOrigin}

	staff.do("GET", settingsPath, "", "", nil, 401)
	staff.do("PUT", settingsPath, `{"version":0,"clear":true}`, changeKey, map[string]string{"Cookie": headers["Cookie"]}, 403)
	patient.do("GET", settingsPath, "", "", headers, 404)
	for _, role := range []identity.Role{identity.Doctor, identity.Assistant, identity.Secretary} {
		user, err := createActiveStaffFixture(ctx, db, accounts, admin, identity.StaffAccountInput{
			Username: "captcha-" + string(role), Role: role, Password: password,
		})
		if err != nil {
			t.Fatal(err)
		}
		_, denied := loginPaymentStaff(t, accounts, user.Username, password)
		staff.do("GET", settingsPath, "", "", denied, 403)
		staff.do("PUT", settingsPath, `{"version":0,"clear":true}`, changeKey, denied, 403)
		staff.do("POST", settingsPath+"/check", `{"version":0,"captcha_token":"ignored"}`, changeKey, denied, 403)
	}
	response := staff.do("GET", settingsPath, "", "", headers, 200)
	if status := readTestJSON[identity.ArCaptchaStatus](t, response); status.Status != "unconfigured" || !status.KeyAvailable {
		t.Fatalf("unexpected default settings: %+v", status)
	}
	patient.do("POST", draftPath, "{}", changeKey, nil, 503)
	patient.do("POST", "/public/login/otp", `{"mobile":"09000000954"}`, changeKey, nil, 202)
	staff.do("PUT", settingsPath, `{"version":0,"site_key":"synthetic-site-a"}`, changeKey, headers, 422)

	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	expectedSite, expectedSecret := "synthetic-site-a", "synthetic-secret-a"
	calls := 0
	http.DefaultTransport = captchaRoundTripper(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != "POST" || req.URL.String() != "https://api.arcaptcha.ir/arcaptcha/api/verify" {
			t.Fatal("unexpected CAPTCHA endpoint")
		}
		var payload map[string]string
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			t.Fatal("invalid provider request")
		}
		if len(payload) != 3 || payload["site_key"] != expectedSite || payload["secret_key"] != expectedSecret {
			t.Fatal("CAPTCHA verify did not use the current keys")
		}
		if payload["challenge_id"] == "synthetic-unavailable" {
			return nil, errors.New("synthetic transport failure")
		}
		body := `{"success":false}`
		if payload["challenge_id"] == "synthetic-provider-success" || payload["challenge_id"] == "synthetic-draft-success" {
			body = `{"success":true}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})

	save := func(input string) identity.ArCaptchaStatus {
		t.Helper()
		out := staff.do("PUT", settingsPath, input, changeKey, headers, 200)
		for _, result := range []*bytes.Buffer{out.Body, staff.do("GET", settingsPath, "", "", headers, 200).Body} {
			if strings.Contains(result.String(), "synthetic-site") || strings.Contains(result.String(), "synthetic-secret") {
				t.Fatal("the admin API exposed a credential")
			}
		}
		return readTestJSON[identity.ArCaptchaStatus](t, out)
	}
	verifyPublic := func(expected string) {
		t.Helper()
		out := patient.do("GET", publicPath, "", "", nil, 200)
		fields := readTestJSON[map[string]string](t, out)
		if len(fields) != 1 || fields["site_key"] != expected || out.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("public config must expose only the current Site Key")
		}
	}

	saved := save(`{"version":0,"site_key":"synthetic-site-a","secret_key":"synthetic-secret-a"}`)
	if saved.Status != "configured" || saved.Verification != "unchecked" || saved.Version != 1 {
		t.Fatalf("unexpected saved settings: %+v", saved)
	}
	verifyPublic(expectedSite)
	staff.do("PUT", settingsPath, `{"version":0,"clear":true}`, changeKey, headers, 409)

	var ciphertext []byte
	if err := db.QueryRowContext(ctx, `SELECT secret_key FROM arcaptcha_settings`).Scan(&ciphertext); err != nil ||
		len(ciphertext) <= len(expectedSecret) || bytes.Contains(ciphertext, []byte(expectedSecret)) {
		t.Fatal("ArCaptcha Secret Key was not encrypted at rest")
	}

	for _, check := range []struct{ token, want string }{
		{"synthetic-provider-rejection", "challenge_rejected"},
		{"synthetic-unavailable", "provider_unavailable"},
		{"synthetic-provider-success", "verified"},
	} {
		body := `{"version":1,"captcha_token":"` + check.token + `"}`
		out := staff.do("POST", settingsPath+"/check", body, changeKey, headers, 200)
		if status := readTestJSON[identity.ArCaptchaStatus](t, out); status.Verification != check.want {
			t.Fatalf("unexpected provider check: %+v", status)
		}
	}
	if status := readTestJSON[identity.ArCaptchaStatus](t, staff.do("GET", settingsPath, "", "", headers, 200)); status.Verification != "verified" {
		t.Fatal("successful check was not retained")
	}

	expectedSite, expectedSecret = "synthetic-site-b", "synthetic-secret-b"
	saved = save(`{"version":1,"site_key":"synthetic-site-b","secret_key":"synthetic-secret-b"}`)
	if saved.Verification != "unchecked" {
		t.Fatal("rotation did not reset verification")
	}
	verifyPublic(expectedSite)
	draft := readTestJSON[identity.Draft](t, patient.do("POST", draftPath, "{}", "fixture-managed-captcha-draft", nil, 201))
	draftHeaders := map[string]string{draftTokenHeader: draft.Credential}
	otp := `{"mobile":"` + mobile + `"}`
	draftOTP := draftPath + "/" + draft.ID + "/otp"
	draftVerify := draftPath + "/" + draft.ID + "/captcha"
	patient.do("POST", draftOTP, otp, "fixture-managed-draft-otp", draftHeaders, 422)
	patient.do("POST", draftVerify, `{"version":1,"confirmed":true,"mobile":"`+mobile+
		`","captcha_token":"synthetic-draft-rejected"}`, "fixture-managed-draft-captcha-1", draftHeaders, 422)
	patient.do("POST", draftOTP, otp, "fixture-managed-draft-otp", draftHeaders, 422)
	patient.do("POST", draftVerify, `{"version":1,"confirmed":true,"mobile":"`+mobile+
		`","captcha_token":"synthetic-draft-success"}`, "fixture-managed-draft-captcha-2", draftHeaders, 200)
	patient.do("POST", draftOTP, otp, "fixture-managed-draft-otp", draftHeaders, 202)

	badKey := identity.NewArCaptchaSettings(db, strings.Repeat("ef", 32), identity.ArCaptcha{})
	if status, err := badKey.Read(ctx, accounts, admin); err != nil || status.Status != "validation_error" {
		t.Fatal("unreadable settings did not surface a validation error")
	}
	save(`{"version":2,"clear":true}`)
	verifyPublic("")
	patient.do("POST", draftOTP, otp, "fixture-managed-draft-otp", draftHeaders, 503)
	var auditCount int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM arcaptcha_settings_audit
		WHERE actor_id=(SELECT id FROM staff_accounts WHERE username='captcha-admin')`).Scan(&auditCount); err != nil || auditCount != 3 {
		t.Fatal("settings changes were not audited")
	}
	if calls != 5 {
		t.Fatal("unexpected CAPTCHA provider call count")
	}
}
