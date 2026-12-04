//go:build foundationdev

package transport

import (
	"context"
	"fmt"
	"net"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"bita.invalid/clinic/api/internal/booking"
	"bita.invalid/clinic/api/internal/calendar"
	"bita.invalid/clinic/api/internal/chat"
	"bita.invalid/clinic/api/internal/identity"
	"bita.invalid/clinic/api/internal/payments"
)

func TestDevelopmentBrowserAcceptance(t *testing.T) {
	python, chromium := os.Getenv("BITA_TEST_BROWSER_PYTHON"), os.Getenv("BITA_TEST_BROWSER_CHROMIUM")
	if python == "" || chromium == "" {
		t.Skip("set BITA_TEST_BROWSER_PYTHON and BITA_TEST_BROWSER_CHROMIUM after building both Next.js apps")
	}
	db, redis := identityTestStores(t)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()

	for _, development := range []bool{true, false} {
		name := "release"
		if development {
			name = "development"
		}
		t.Run(name, func(t *testing.T) {
			router := API(nil)
			site, staff := httptest.NewUnstartedServer(nil), httptest.NewUnstartedServer(nil)
			t.Cleanup(site.Close)
			t.Cleanup(staff.Close)
			siteOrigin := "http://bita.localhost:" + fmt.Sprint(site.Listener.Addr().(*net.TCPAddr).Port)
			staffOrigin := "http://panel.bita.localhost:" + fmt.Sprint(staff.Listener.Addr().(*net.TCPAddr).Port)
			options := IdentityOptions{
				PatientOrigin: siteOrigin, StaffOrigin: staffOrigin, ArCaptcha: identity.NewArCaptchaSettings(db, "", identity.ArCaptcha{}),
			}
			secret := t.Name() + time.Now().String()
			accounts := identity.New(db, redis, secret, nil, options.ArCaptcha)
			if development {
				if err := identity.SeedDevelopmentAccounts(ctx, "test", db); err != nil {
					t.Fatal(err)
				}
				mock := identity.NewDevelopmentCaptcha(secret)
				accounts = identity.NewWithDevelopmentSMS(db, redis, secret, testOTPCode, mock)
				options.ConsultationDrafts = true
				options.DevelopmentStaff = identity.DevelopmentStaffAccounts()
				options.DevelopmentPatient = map[string]string{"mobile": identity.DevelopmentPatientMobile, "otp": testOTPCode}
				options.DevelopmentCaptcha = mock.Challenge
			}
			schedule, err := calendar.New(db, accounts)
			if err != nil {
				t.Fatal(err)
			}
			options.Chat = chat.New(db, accounts)
			options.Calendar = schedule
			options.Booking = booking.New(db, accounts, schedule)
			options.PaymentSettings, err = payments.NewSettings(db, accounts, "", map[string]payments.ProviderSettings{
				"zibal": payments.ZibalSettings(siteOrigin + ZibalCallbackPath),
			})
			if err != nil {
				t.Fatal(err)
			}
			options.Checkout = booking.NewCheckout(options.Booking, "", nil)
			RegisterIdentity(router, accounts, options)
			backend := httptest.NewServer(router)
			t.Cleanup(backend.Close)
			root, err := filepath.Abs("../../../..")
			if err != nil {
				t.Fatal(err)
			}
			env := []string{"BITA_INTERNAL_API=" + backend.URL, "BITA_PATIENT_ORIGIN=" + siteOrigin,
				"BITA_STAFF_ORIGIN=" + staffOrigin, "NEXT_TELEMETRY_DISABLED=1"}
			site.Config.Handler = browserPanel(t, ctx, root, "site", router, env)
			staff.Config.Handler = browserPanel(t, ctx, root, "staff", router, env)
			site.Start()
			staff.Start()
			browser := exec.CommandContext(ctx, python, filepath.Join(root, "harness/smoke/development_access_browser.py"),
				"--site-origin", siteOrigin, "--staff-origin", staffOrigin, "--chromium", chromium, "--mode", name)
			browser.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1", "PYTHONUNBUFFERED=1")
			browser.Stdout, browser.Stderr = os.Stdout, os.Stderr
			if err := browser.Run(); err != nil {
				t.Fatalf("Playwright: %v", err)
			}
		})
	}
}
