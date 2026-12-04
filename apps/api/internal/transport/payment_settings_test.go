package transport

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"bita.invalid/clinic/api/internal/identity"
	"bita.invalid/clinic/api/internal/payments"
)

const gatewayPath = "/staff/settings/payment-gateways/zibal"
const sandboxCallbackURL = "https://localhost:25440/api/v1/patient/payments/zibal/callback"

func loginPaymentStaff(t *testing.T, accounts *identity.Service, username, password string) (string, map[string]string) {
	t.Helper()
	_, session, err := accounts.StaffLogin(t.Context(), username, password, "", "192.0.2.31")
	if err != nil {
		t.Fatal(err)
	}
	return session, map[string]string{"Cookie": staffCookie + "=" + session, "X-CSRF-Token": accounts.CSRF("staff", session)}
}

func TestPaymentGatewaySettings(t *testing.T) {
	db, redis := identityTestStores(t)
	ctx := t.Context()
	accounts := identity.NewFixture(db, redis, t.Name()+time.Now().String(), testOTPCode, "synthetic-captcha")
	const password = "synthetic-payment-settings-password"
	if err := identity.BootstrapStaff(ctx, db, "settings-admin", password); err != nil {
		t.Fatal(err)
	}
	admin, headers := loginPaymentStaff(t, accounts, "settings-admin", password)
	fake := &fakePaymentGateway{orders: map[string]string{}, received: map[string]bool{}, checks: map[string]int{}}
	spec := payments.ZibalSettings(sandboxCallbackURL)
	spec.SandboxGateway = func(merchant string) (payments.Gateway, error) {
		if merchant != "zibal" {
			t.Fatal("adapter received a credential outside Sandbox")
		}
		return fake, nil
	}
	newSettings := func(key string) *payments.Settings {
		t.Helper()
		settings, err := payments.NewSettings(db, accounts, key, map[string]payments.ProviderSettings{"zibal": spec})
		if err != nil {
			t.Fatal(err)
		}
		return settings
	}
	settings := newSettings(strings.Repeat("cf", 32))
	gateway := settings.Gateway("zibal")
	router := API(nil)
	RegisterIdentity(router, accounts, IdentityOptions{StaffOrigin: testStaffOrigin, PaymentSettings: settings})
	staff := identityTestClient{t, router, testStaffOrigin}

	for _, role := range []identity.Role{identity.Doctor, identity.Assistant, identity.Secretary} {
		user, err := createActiveStaffFixture(ctx, db, accounts, admin, identity.StaffAccountInput{
			Username: "settings-" + string(role), Role: role, Password: password,
		})
		if err != nil {
			t.Fatal(err)
		}
		_, denied := loginPaymentStaff(t, accounts, user.Username, password)
		staff.do("GET", gatewayPath, "", "", denied, 403)
		staff.do("PUT", gatewayPath, `{"version":1,"enabled":false}`, "fixture-update-key", denied, 403)
	}
	staff.do("GET", gatewayPath, "", "", nil, 401)
	staff.do("PUT", gatewayPath, `{"version":1,"enabled":false}`, "fixture-update-key", map[string]string{"Cookie": headers["Cookie"]}, 403)

	verifyUnavailable := func(g *payments.ConfiguredGateway, check bool) {
		t.Helper()
		if _, err := g.Create(ctx, "synthetic-order", 200000); !errors.Is(err, payments.ErrGatewayUnavailable) {
			t.Fatalf("checkout didn't fail closed: %v", err)
		}
		if check {
			if _, err := g.Check(ctx, "12001", "synthetic-order", 200000); !errors.Is(err, payments.ErrGatewayUnavailable) {
				t.Fatalf("verification didn't fail closed: %v", err)
			}
		}
	}
	verifyUnavailable(gateway, true)
	initial := readTestJSON[payments.SettingsStatus](t, staff.do("GET", gatewayPath, "", "", headers, 200))
	if initial.Enabled || initial.SandboxConfigured || initial.ProductionConfigured || initial.ProductionAllowed ||
		initial.ActiveEnvironment != "sandbox" || !initial.KeyAvailable || initial.SandboxStatus != "unconfigured" ||
		initial.ProductionStatus != "unconfigured" || initial.LastSandboxVerifiedAt != nil {
		t.Fatalf("unexpected default settings: %+v", initial)
	}

	put := func(body string, status int) *payments.SettingsStatus {
		t.Helper()
		output := staff.do("PUT", gatewayPath, body, "fixture-update-key", headers, status)
		if strings.Contains(output.Body.String(), "fixture-dormant") {
			t.Fatal("settings API exposed sensitive input")
		}
		if status != 200 {
			return nil
		}
		fields := readTestJSON[map[string]json.RawMessage](t, output)
		if len(fields) != 10 || fields["sandbox_merchant"] != nil || fields["production_merchant"] != nil || output.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("settings API returned unexpected fields or cache policy")
		}
		statusValue := readTestJSON[payments.SettingsStatus](t, output)
		return &statusValue
	}
	put(`{"version":1,"active_environment":"production"}`, 400)
	put(`{"version":1,"endpoint":"https://example.invalid"}`, 400)
	put(`{"version":1,"enabled":true}`, 422)
	put(`{"version":1,"sandbox_merchant":"fixture-dormant"}`, 422)
	put(`{"version":1,"production_merchant":"zibal"}`, 422)
	updated := put(`{"version":1,"enabled":true,"sandbox_merchant":"zibal","production_merchant":"fixture-dormant"}`, 200)
	if !updated.Enabled || !updated.SandboxConfigured || !updated.ProductionConfigured || updated.ProductionAllowed || updated.Version != 2 ||
		updated.SandboxStatus != "configured" || updated.ProductionStatus != "configured" {
		t.Fatalf("unexpected settings after update: %+v", updated)
	}
	put(`{"version":1,"enabled":false}`, 409)
	readback := staff.do("GET", gatewayPath, "", "", headers, 200)
	fields := readTestJSON[map[string]json.RawMessage](t, readback)
	if len(fields) != 10 || fields["sandbox_merchant"] != nil || fields["production_merchant"] != nil ||
		strings.Contains(readback.Body.String(), "fixture-dormant") || readback.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("GET exposed credentials or allowed caching")
	}
	localSettings, err := payments.NewSettings(db, accounts, strings.Repeat("cf", 32), map[string]payments.ProviderSettings{
		"zibal": payments.ZibalSettings("http://bita.localhost/api/v1/patient/payments/zibal/callback"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if status, err := localSettings.Read(ctx, admin, "zibal"); err != nil || status.SandboxStatus != "callback_invalid" {
		t.Fatal("configured Sandbox with an HTTP callback must report the setup error")
	}
	releaseSpec := payments.ZibalSettings(sandboxCallbackURL)
	releaseSpec.SandboxGateway = nil
	release, err := payments.NewSettings(db, accounts, strings.Repeat("cf", 32), map[string]payments.ProviderSettings{"zibal": releaseSpec})
	if err != nil {
		t.Fatal(err)
	}
	verifyUnavailable(release.Gateway("zibal"), true)
	if status, err := release.Read(ctx, admin, "zibal"); err != nil || status.SandboxStatus != "environment_locked" || status.ProductionAllowed {
		t.Fatal("production runtime did not report both environments locked for operation")
	}
	enable := true
	if _, err := release.Update(ctx, admin, "zibal", payments.SettingsUpdate{Version: updated.Version, Enabled: &enable}); !errors.Is(err, payments.ErrGatewayUnavailable) {
		t.Fatal("production runtime allowed Sandbox activation")
	}

	stored := func() ([]byte, []byte) {
		t.Helper()
		var sandbox, production []byte
		if err := db.QueryRowContext(ctx, `SELECT sandbox_merchant,production_merchant FROM payment_gateway_settings`).
			Scan(&sandbox, &production); err != nil {
			t.Fatal(err)
		}
		return sandbox, production
	}
	exec := func(statement string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, statement, args...); err != nil {
			t.Fatal(err)
		}
	}
	sbx, prod := stored()
	if len(sbx) <= len("zibal") || len(prod) <= len("fixture-dormant") || bytes.Contains(sbx, []byte("zibal")) ||
		bytes.Contains(prod, []byte("fixture-dormant")) || bytes.Equal(sbx, prod) {
		t.Fatal("credentials were not independently encrypted")
	}
	put(`{"version":2,"sandbox_merchant":"zibal","production_merchant":"fixture-dormant-updated"}`, 200)
	sbx2, prod2 := stored()
	if bytes.Equal(sbx, sbx2) || bytes.Equal(prod, prod2) || bytes.Contains(prod2, []byte("fixture-dormant-updated")) {
		t.Fatal("credential updates did not generate fresh ciphertexts")
	}
	track, err := gateway.Create(ctx, "synthetic-order", 200000)
	if err != nil || track == "" {
		t.Fatal("valid Sandbox configuration did not reach gateway")
	}
	put(`{"version":3,"enabled":false}`, 200)
	verifyUnavailable(gateway, false)
	if _, err := gateway.Check(ctx, track, "synthetic-order", 200000); err != nil {
		t.Fatal("pausing new payments prevented reconciliation of an existing track")
	}
	put(`{"version":4,"enabled":true}`, 200)
	exec(`UPDATE payment_gateway_settings SET active_environment='production'`)
	verifyUnavailable(gateway, true)
	exec(`UPDATE payment_gateway_settings SET active_environment='sandbox',sandbox_merchant=$1,production_merchant=$2`, prod2, sbx2)
	verifyUnavailable(gateway, true)
	if status, err := settings.Read(ctx, admin, "zibal"); err != nil ||
		status.SandboxStatus != "credential_invalid" || status.ProductionStatus != "credential_invalid" {
		t.Fatal("incompatible encrypted Merchants must report a validation error in each environment")
	}
	exec(`UPDATE payment_gateway_settings SET sandbox_merchant=decode('e9a1','hex'),production_merchant=$1`, prod2)
	verifyUnavailable(gateway, true)
	exec(`UPDATE payment_gateway_settings SET sandbox_merchant=$1`, sbx2)
	verifyUnavailable(newSettings("").Gateway("zibal"), true)
	verifyUnavailable(newSettings(strings.Repeat("cb", 32)).Gateway("zibal"), true)
	put(`{"version":5,"production_merchant":""}`, 200)

	var good, count int
	err = db.QueryRowContext(ctx, `SELECT count(*) FILTER(WHERE a.actor_id=s.id AND occurred_at <= clock_timestamp()
		AND version BETWEEN 2 AND 6),count(*) FROM payment_gateway_settings_audit a
		JOIN staff_accounts s ON s.username='settings-admin'`).Scan(&good, &count)
	if err != nil || count != 5 || good != count {
		t.Fatalf("settings audit does not match the authorized changes: %v, %d/%d", err, good, count)
	}
	if len(fake.orders) != 1 || fake.checks[track] != 1 {
		t.Fatalf("disabled or invalid configuration reached the external adapter")
	}
	if _, err := payments.NewSettings(db, accounts, "invalid-fixture-key", nil); err == nil {
		t.Fatal("invalid encryption key accepted")
	}
}
