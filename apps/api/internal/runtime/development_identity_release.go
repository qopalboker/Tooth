//go:build !foundationdev

package runtime

import (
	"fmt"

	"bita.invalid/clinic/api/internal/config"
	"bita.invalid/clinic/api/internal/identity"
	"bita.invalid/clinic/api/internal/platform"
	"bita.invalid/clinic/api/internal/transport"
)

func developmentIdentity(_, secret string, services *platform.Services, _ *transport.IdentityOptions,
	sms identity.SMS, captcha identity.Captcha, development config.DevelopmentProviders) (*identity.Service, error) {
	if development.MockSMS || development.MockCaptcha {
		return nil, fmt.Errorf("mock identity providers require the foundationdev build")
	}
	return identity.New(services.DB, services.Redis, secret, sms, captcha), nil
}
