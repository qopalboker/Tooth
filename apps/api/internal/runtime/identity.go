package runtime

import (
	"fmt"
	"net/url"
	"os"
	"strings"

	"bita.invalid/clinic/api/internal/booking"
	"bita.invalid/clinic/api/internal/calendar"
	"bita.invalid/clinic/api/internal/chat"
	"bita.invalid/clinic/api/internal/config"
	"bita.invalid/clinic/api/internal/identity"
	"bita.invalid/clinic/api/internal/media"
	"bita.invalid/clinic/api/internal/payments"
	"bita.invalid/clinic/api/internal/platform"
	"bita.invalid/clinic/api/internal/sms"
	"bita.invalid/clinic/api/internal/transport"
	"github.com/go-chi/chi/v5"
)

func registerIdentity(router chi.Router, environment string, services *platform.Services) error {
	secret, err := config.Secret("BITA_IDENTITY_SECRET")
	if err != nil {
		return err
	}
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
	key, err := config.Secret("BITA_ARCAPTCHA_SETTINGS_KEY")
	if err != nil {
		return err
	}
	var smsClient sms.Kavenegar
	var legacyCaptcha identity.ArCaptcha
	if os.Getenv("BITA_ENABLE_LIVE_IDENTITY_PROVIDERS") == "true" {
		smsClient = sms.Kavenegar{Key: os.Getenv("BITA_KAVENEGAR_API_KEY"), OTPTemplate: os.Getenv("BITA_KAVENEGAR_TEMPLATE")}
		legacyCaptcha = identity.ArCaptcha{SiteKey: os.Getenv("BITA_ARCAPTCHA_SITE_KEY"), SecretKey: os.Getenv("BITA_ARCAPTCHA_SECRET_KEY")}
	}
	options.ArCaptcha = identity.NewArCaptchaSettings(services.DB, key, legacyCaptcha)
	development, err := config.LoadDevelopmentProviders(environment)
	if err != nil {
		return err
	}
	service, err := developmentIdentity(environment, secret, services, &options, smsClient, options.ArCaptcha, development)
	if err != nil {
		return err
	}
	options.Chat = chat.New(services.DB, service)
	options.Media = media.New(services.DB, service, services.S3, services.Bucket())
	schedule, err := calendar.New(services.DB, service)
	if err != nil {
		return fmt.Errorf("initialize clinic schedule: %w", err)
	}
	options.Calendar = schedule
	options.Booking = booking.New(services.DB, service, schedule)
	options.PaymentSettings, err = makePaymentSettings(services, service, environment)
	if err != nil {
		return err
	}
	options.Checkout = makeCheckout(options.Booking, options.PaymentSettings)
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

func makePaymentSettings(services *platform.Services, accounts *identity.Service, environment string) (*payments.Settings, error) {
	key, err := config.Secret("BITA_PAYMENT_SETTINGS_KEY")
	if err != nil {
		return nil, err
	}
	zibal := payments.ZibalSettings(os.Getenv("BITA_PATIENT_ORIGIN") + transport.ZibalCallbackPath)
	if environment == "production" {
		zibal.SandboxGateway = nil
	}
	return payments.NewSettings(services.DB, accounts, key, map[string]payments.ProviderSettings{"zibal": zibal})
}

func makeCheckout(bookings *booking.Service, settings *payments.Settings) *booking.Checkout {
	return booking.NewCheckout(bookings, "zibal", map[string]payments.Gateway{"zibal": settings.Gateway("zibal")})
}
