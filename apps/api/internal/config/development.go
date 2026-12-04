package config

import (
	"fmt"
	"os"
)

type DevelopmentProviders struct {
	MockSMS, MockCaptcha bool
	OTP                  string
}

func LoadDevelopmentProviders(environment string) (DevelopmentProviders, error) {
	return loadDevelopmentProviders(environment, os.Getenv)
}

func loadDevelopmentProviders(environment string, lookup func(string) string) (DevelopmentProviders, error) {
	sms, captcha := lookup("BITA_ENABLE_MOCK_SMS"), lookup("BITA_ENABLE_MOCK_CAPTCHA")
	code := lookup("BITA_TEST_OTP")
	local := environment == "development" || environment == "test"
	if !local && (sms == "true" || captcha == "true" || code != "" || lookup("BITA_TEST_CAPTCHA") != "" ||
		lookup("BITA_BOOTSTRAP_STAFF_USERNAME") != "" || lookup("BITA_BOOTSTRAP_STAFF_PASSWORD") != "") {
		return DevelopmentProviders{}, fmt.Errorf("development identity settings require BITA_ENV=development or test")
	}
	if (sms == "true" || captcha == "true") && lookup("BITA_ENV") != "development" && lookup("BITA_ENV") != "test" {
		return DevelopmentProviders{}, fmt.Errorf("mock identity providers require an explicit development or test environment")
	}
	if lookup("BITA_TEST_CAPTCHA") != "" {
		return DevelopmentProviders{}, fmt.Errorf("use BITA_ENABLE_MOCK_CAPTCHA instead of BITA_TEST_CAPTCHA")
	}
	for _, flag := range []string{sms, captcha} {
		if flag != "" && flag != "true" && flag != "false" {
			return DevelopmentProviders{}, fmt.Errorf("mock provider flags must be true or false")
		}
	}
	if code != "" {
		if len(code) != 6 {
			return DevelopmentProviders{}, fmt.Errorf("BITA_TEST_OTP must have six ASCII digits")
		}
		for _, character := range code {
			if character < '0' || character > '9' {
				return DevelopmentProviders{}, fmt.Errorf("BITA_TEST_OTP must have six ASCII digits")
			}
		}
	}
	if (sms == "true" || captcha == "true") && (lookup("BITA_ENABLE_LIVE_IDENTITY_PROVIDERS") == "true" ||
		lookup("BITA_ENABLE_LIVE_EVENT_SMS") == "true") {
		return DevelopmentProviders{}, fmt.Errorf("mock identity providers cannot be combined with live identity providers or event SMS")
	}
	return DevelopmentProviders{MockSMS: sms == "true", MockCaptcha: captcha == "true", OTP: code}, nil
}
