package runtime

import (
	"fmt"
	"net/url"
	"os"
	"strings"

	"bita.invalid/clinic/api/internal/booking"
	"bita.invalid/clinic/api/internal/calendar"
	"bita.invalid/clinic/api/internal/chat"
	"bita.invalid/clinic/api/internal/identity"
	"bita.invalid/clinic/api/internal/media"
	"bita.invalid/clinic/api/internal/payments"
	"bita.invalid/clinic/api/internal/platform"
	"bita.invalid/clinic/api/internal/transport"
	"github.com/go-chi/chi/v5"
)

func registerIdentity(router chi.Router, environment string, services *platform.Services) error {
	secret := os.Getenv("BITA_IDENTITY_SECRET")
	if secret == "" && (environment == "development" || environment == "test") {
		return nil
	}
	if services == nil || len(secret) < 32 {
		return fmt.Errorf("identity requires platform services and BITA_IDENTITY_SECRET of at least 32 bytes")
	}
	origin := os.Getenv("BITA_PATIENT_ORIGIN")
	if err := validateOrigin(origin, environment); err != nil {
		return fmt.Errorf("invalid BITA_PATIENT_ORIGIN")
	}
	staffOrigin := os.Getenv("BITA_STAFF_ORIGIN")
	if err := validateOrigin(staffOrigin, environment); err != nil {
		return fmt.Errorf("invalid BITA_STAFF_ORIGIN")
	}
	patientURL, _ := url.Parse(origin)
	staffURL, _ := url.Parse(staffOrigin)
	if strings.EqualFold(patientURL.Hostname(), staffURL.Hostname()) {
		return fmt.Errorf("patient and staff require separate hosts")
	}
	options := transport.IdentityOptions{PatientOrigin: origin, StaffOrigin: staffOrigin, TrustProxy: os.Getenv("BITA_IDENTITY_TRUST_PROXY") == "true"}
	var service *identity.Service
	if code := os.Getenv("BITA_TEST_OTP"); code != "" {
		captcha := os.Getenv("BITA_TEST_CAPTCHA")
		if environment != "development" && environment != "test" ||
			len(code) != 6 || !asciiDigits(code) || captcha == "" {
			return fmt.Errorf("invalid identity fixture configuration")
		}
		service = identity.NewFixture(services.DB, services.Redis, secret, code, captcha)
		options.ConsultationDrafts = true
	} else {
		var sms identity.Kavenegar
		var captcha identity.ArCaptcha
		if os.Getenv("BITA_ENABLE_LIVE_IDENTITY_PROVIDERS") == "true" {
			sms = identity.Kavenegar{Key: os.Getenv("BITA_KAVENEGAR_API_KEY"), Template: os.Getenv("BITA_KAVENEGAR_TEMPLATE")}
			captcha = identity.ArCaptcha{SiteKey: os.Getenv("BITA_ARCAPTCHA_SITE_KEY"), SecretKey: os.Getenv("BITA_ARCAPTCHA_SECRET_KEY")}
		}
		service = identity.New(services.DB, services.Redis, secret, sms, captcha)
	}
	options.Chat = chat.New(services.DB, service)
	options.Media = media.New(services.DB, service, services.S3, services.Bucket())
	schedule, err := calendar.New(services.DB, service)
	if err != nil {
		return fmt.Errorf("initialize clinic schedule: %w", err)
	}
	options.Calendar = schedule
	options.Booking = booking.New(services.DB, service, schedule)
	options.Checkout, err = makeCheckout(environment, options.Booking)
	if err != nil {
		return err
	}
	transport.RegisterIdentity(router, service, options)
	return nil
}

func validateOrigin(value, environment string) error {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || parsed.Path != "" ||
		parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" ||
		(parsed.Scheme != "https" && !(parsed.Scheme == "http" && (environment == "development" || environment == "test"))) {
		return fmt.Errorf("invalid origin")
	}
	return nil
}

func asciiDigits(value string) bool {
	for _, digit := range value {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	return true
}

func makeCheckout(environment string, bookings *booking.Service) (*booking.Checkout, error) {
	var gateways map[string]payments.Gateway
	if merchant := os.Getenv("BITA_ZIBAL_MERCHANT"); merchant != "" {
		origin := os.Getenv("BITA_PATIENT_ORIGIN")
		if err := validateOrigin(origin, environment); err != nil {
			return nil, fmt.Errorf("invalid patient origin for Zibal")
		}
		zibal, err := payments.NewZibal(environment, merchant, origin+transport.ZibalCallbackPath)
		if err != nil {
			return nil, fmt.Errorf("invalid Zibal gateway configuration")
		}
		gateways = map[string]payments.Gateway{"zibal": zibal}
	}
	return booking.NewCheckout(bookings, "zibal", gateways), nil
}
