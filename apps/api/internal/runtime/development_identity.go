//go:build foundationdev

package runtime

import (
	"bita.invalid/clinic/api/internal/config"
	"bita.invalid/clinic/api/internal/identity"
	"bita.invalid/clinic/api/internal/platform"
	"bita.invalid/clinic/api/internal/transport"
)

func developmentIdentity(environment, secret string, services *platform.Services, options *transport.IdentityOptions,
	sms identity.SMS, captcha identity.Captcha, development config.DevelopmentProviders) (*identity.Service, error) {
	if environment == "development" || environment == "test" {
		options.DevelopmentStaff = identity.DevelopmentStaffAccounts()
		if development.MockCaptcha {
			mock := identity.NewDevelopmentCaptcha(secret)
			captcha = mock
			options.ConsultationDrafts = true
			options.DevelopmentCaptcha = mock.Challenge
		}
		if development.MockSMS {
			code := development.OTP
			if code == "" {
				code = "123456"
			}
			options.DevelopmentPatient = map[string]string{"mobile": identity.DevelopmentPatientMobile, "otp": code}
			return identity.NewWithDevelopmentSMS(services.DB, services.Redis, secret, code, captcha), nil
		}
	}
	return identity.New(services.DB, services.Redis, secret, sms, captcha), nil
}
