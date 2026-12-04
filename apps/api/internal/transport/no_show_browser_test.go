package transport

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bita.invalid/clinic/api/internal/booking"
	"bita.invalid/clinic/api/internal/calendar"
	"bita.invalid/clinic/api/internal/chat"
	"bita.invalid/clinic/api/internal/identity"
	"bita.invalid/clinic/api/internal/payments"
)

type browserPaymentGateway struct{ *fakePaymentGateway }

func (g browserPaymentGateway) PaymentURL(track string) (string, error) {
	g.pay(track)
	return ZibalCallbackPath + "?trackId=" + track, nil
}

func TestNoShowBrowserAcceptance(t *testing.T) {
	python, chromium := os.Getenv("BITA_TEST_BROWSER_PYTHON"), os.Getenv("BITA_TEST_BROWSER_CHROMIUM")
	if python == "" || chromium == "" {
		t.Skip("set BITA_TEST_BROWSER_PYTHON and BITA_TEST_BROWSER_CHROMIUM after building both Next.js apps")
	}
	db, redis := identityTestStores(t)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	accounts := identity.NewFixture(db, redis, t.Name()+time.Now().String(), testOTPCode, "synthetic-captcha")
	schedule, err := calendar.New(db, accounts)
	if err != nil {
		t.Fatal(err)
	}
	domain := booking.New(db, accounts, schedule)
	gateway := browserPaymentGateway{&fakePaymentGateway{orders: map[string]string{}, received: map[string]bool{}, checks: map[string]int{}}}
	checkout := booking.NewCheckout(domain, "zibal", map[string]payments.Gateway{"zibal": gateway})

	const password = "synthetic-no-show-browser-fixture"
	if err := identity.BootstrapStaff(ctx, db, "browser-admin", password); err != nil {
		t.Fatal(err)
	}
	_, admin, err := accounts.StaffLogin(ctx, "browser-admin", password, "", "192.0.2.61")
	if err != nil {
		t.Fatal(err)
	}
	doctor, err := createActiveStaffFixture(ctx, db, accounts, admin, identity.StaffAccountInput{
		Username: "browser-doctor", Password: password, Role: identity.Doctor,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, staffSession, err := accounts.StaffLogin(ctx, doctor.Username, password, "", "192.0.2.61")
	if err != nil {
		t.Fatal(err)
	}
	tehran, err := time.LoadLocation("Asia/Tehran")
	if err != nil {
		t.Fatal(err)
	}
	day := time.Now().In(tehran).AddDate(0, 0, 2).Format(time.DateOnly)
	_, err = schedule.Save(ctx, admin, "browser-no-show-schedule", calendar.Update{
		Version: 1, DefaultDurationMinutes: 60, Rules: []calendar.Rule{},
		Exceptions: []calendar.Exception{{Date: day, Windows: []calendar.Window{{Start: "08:00", End: "19:00"}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var patients []string
	for i := range 6 {
		_, headers := chatPatientFixture(t, accounts, fmt.Sprintf("090000009%d", 10+i), fmt.Sprintf("no-show-%d", i))
		patients = append(patients, strings.TrimPrefix(headers["Cookie"], patientCookie+"="))
	}
	var schema string
	if err := db.QueryRowContext(ctx, "SELECT current_schema()").Scan(&schema); err != nil {
		t.Fatal(err)
	}

	router := API(nil)
	site, staff := httptest.NewUnstartedServer(nil), httptest.NewUnstartedServer(nil)
	t.Cleanup(site.Close)
	t.Cleanup(staff.Close)
	siteOrigin := "http://bita.localhost:" + fmt.Sprint(site.Listener.Addr().(*net.TCPAddr).Port)
	staffOrigin := "http://panel.bita.localhost:" + fmt.Sprint(staff.Listener.Addr().(*net.TCPAddr).Port)
	RegisterIdentity(router, accounts, IdentityOptions{
		PatientOrigin: siteOrigin, StaffOrigin: staffOrigin, Chat: chat.New(db, accounts),
		Calendar: schedule, Booking: domain, Checkout: checkout,
	})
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

	fixtures, err := json.Marshal(map[string]any{
		"patients": patients, "staff": staffSession, "doctor": doctor.ID, "date": day, "schema": schema,
	})
	if err != nil {
		t.Fatal(err)
	}
	browser := exec.CommandContext(ctx, python, filepath.Join(root, "harness/smoke/no_show_browser.py"),
		"--site-origin", siteOrigin, "--staff-origin", staffOrigin, "--chromium", chromium)
	browser.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1", "PYTHONUNBUFFERED=1")
	browser.Stdin = strings.NewReader(string(fixtures))
	browser.Stdout, browser.Stderr = os.Stdout, os.Stderr
	if err := browser.Run(); err != nil {
		t.Fatalf("Playwright: %v", err)
	}
}

func browserPanel(t *testing.T, ctx context.Context, root, app string, api http.Handler, env []string) http.Handler {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().(*net.TCPAddr)
	listener.Close()
	appDir := filepath.Join(root, "apps", app)
	server := filepath.Join(appDir, ".next", "standalone", "apps", app, "server.js")
	if _, err := os.Stat(server); err != nil {
		t.Fatalf("build %s before running Playwright: %v", app, err)
	}
	log, err := os.Create(filepath.Join(t.TempDir(), app+".log"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	next := exec.CommandContext(ctx, "node", server)
	next.Env = append(append(os.Environ(), env...), "HOSTNAME=127.0.0.1", fmt.Sprintf("PORT=%d", addr.Port))
	next.Stdout, next.Stderr = log, log
	if err := next.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = next.Process.Kill()
		_ = next.Wait()
		if t.Failed() {
			out, _ := os.ReadFile(log.Name())
			t.Logf("%s Next.js log:\n%s", app, out)
		}
	})
	target := &url.URL{Scheme: "http", Host: addr.String()}
	client := &http.Client{Timeout: time.Second}
	waitUntil := time.Now().Add(10 * time.Second)
	for {
		response, err := client.Get(target.String())
		if err == nil {
			response.Body.Close()
			break
		}
		if time.Now().After(waitUntil) {
			t.Fatalf("%s Next.js did not start: %v", app, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	mux := http.NewServeMux()
	mux.Handle("/api/v1/", api)
	mux.Handle("/_next/static/", http.StripPrefix("/_next/static/", http.FileServer(http.Dir(filepath.Join(appDir, ".next", "static")))))
	mux.Handle("/", httputil.NewSingleHostReverseProxy(target))
	return mux
}
