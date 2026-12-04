package platform

import (
	"strings"
	"testing"
)

func TestLoadServices(t *testing.T) {
	values := map[string]string{
		"BITA_DATABASE_URL":  "postgres://fixture@example.invalid/db",
		"BITA_REDIS_URL":     "redis://example.invalid:6379/0",
		"BITA_S3_ENDPOINT":   "http://example.invalid:9000",
		"BITA_S3_BUCKET":     "fixture",
		"BITA_S3_REGION":     "us-east-1",
		"BITA_S3_ACCESS_KEY": "fixture",
		"BITA_S3_SECRET_KEY": "synthetic-placeholder",
	}
	if _, enabled, err := load("development", func(string) string { return "" }); err != nil || enabled {
		t.Fatalf("standalone development: enabled=%t err=%v", enabled, err)
	}
	if _, enabled, err := load("development", func(key string) string { return values[key] }); err != nil || !enabled {
		t.Fatalf("complete development config: enabled=%t err=%v", enabled, err)
	}
	if _, _, err := load("staging", func(key string) string { return values[key] }); err == nil {
		t.Fatal("staging must use HTTPS object storage")
	}
	delete(values, "BITA_S3_ACCESS_KEY")
	if _, _, err := load("development", func(key string) string { return values[key] }); err == nil ||
		strings.Contains(err.Error(), "synthetic-placeholder") {
		t.Fatalf("expected a safe configuration error, got %v", err)
	}
}
