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
