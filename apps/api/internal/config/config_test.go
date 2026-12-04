package config

import "testing"

func TestLoad(t *testing.T) {
	tests := []struct {
		name      string
		component Component
		env       map[string]string
		address   string
		expectErr bool
	}{
		{name: "api default", component: API, address: "127.0.0.1:8080"},
		{name: "worker default", component: Worker, address: "127.0.0.1:8081"},
		{name: "api override", component: API, env: map[string]string{"BITA_API_ADDR": "[::1]:9090"}, address: "[::1]:9090"},
		{name: "invalid address", component: Worker, env: map[string]string{"BITA_WORKER_ADDR": "localhost:0"}, expectErr: true},
		{name: "invalid environment", component: Worker, env: map[string]string{"BITA_ENV": "unknown"}, expectErr: true},
		{name: "invalid shutdown", component: API, env: map[string]string{"BITA_SHUTDOWN_TIMEOUT": "-1s"}, expectErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cfg, err := load(test.component, func(key string) string { return test.env[key] })
			if (err != nil) != test.expectErr || cfg.Address != test.address {
				t.Fatalf("config=%+v err=%v", cfg, err)
			}
		})
	}
}

func TestMockIdentityConfiguration(t *testing.T) {
	for _, environment := range []string{"production", "staging", "development", "test"} {
		t.Run(environment, func(t *testing.T) {
			for _, flag := range []string{"BITA_ENABLE_MOCK_SMS", "BITA_ENABLE_MOCK_CAPTCHA"} {
				config := map[string]string{"BITA_ENV": environment, flag: "true"}
				_, err := load(API, func(key string) string { return config[key] })
				if (err != nil) != (environment == "production" || environment == "staging") {
					t.Fatalf("%s configuration: %v", flag, err)
				}
			}
		})
	}
	for name, settings := range map[string]map[string]string{
		"missing-explicit-environment": {"BITA_ENABLE_MOCK_SMS": "true"},
		"live-with-mock":               {"BITA_ENV": "test", "BITA_ENABLE_MOCK_SMS": "true", "BITA_ENABLE_LIVE_IDENTITY_PROVIDERS": "true"},
		"event-with-mock":              {"BITA_ENV": "development", "BITA_ENABLE_MOCK_CAPTCHA": "true", "BITA_ENABLE_LIVE_EVENT_SMS": "true"},
		"old-production-code":          {"BITA_ENV": "production", "BITA_TEST_OTP": "123456"},
		"old-production-captcha":       {"BITA_ENV": "production", "BITA_TEST_CAPTCHA": "legacy"},
		"production-dev-credentials":   {"BITA_ENV": "production", "BITA_BOOTSTRAP_STAFF_USERNAME": "admin"},
		"invalid-otp":                  {"BITA_ENV": "development", "BITA_ENABLE_MOCK_SMS": "true", "BITA_TEST_OTP": "12345x"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := load(API, func(key string) string { return settings[key] }); err == nil {
				t.Fatal("accepted unsafe identity configuration")
			}
		})
	}
}
