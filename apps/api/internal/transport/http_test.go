package transport

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHealthEndpoints(t *testing.T) {
	badDependency := func(context.Context) error { return errors.New("private fixture") }
	for _, test := range []struct {
		name   string
		router http.Handler
		path   string
		status int
		text   string
	}{
		{"liveness", API(badDependency), "/livez", 200, "alive"},
		{"api ready", API(nil), "/readyz", 200, "ready"},
		{"failed dependency", API(badDependency), "/readyz", 503, "unavailable"},
		{"versioned api", API(nil), "/api/v1", 200, "ok"},
		{"worker ready", Worker(nil), "/readyz", 200, "ready"},
		{"worker excludes api", Worker(nil), "/api/v1", 404, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			test.router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, test.path, nil))
			if rec.Code != test.status || !strings.Contains(rec.Body.String(), test.text) ||
				strings.Contains(rec.Body.String(), "private fixture") {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
			if test.status != 404 && rec.Header().Get("Content-Type") != "application/json" {
				t.Fatalf("expected JSON, got %s", rec.Header().Get("Content-Type"))
			}
		})
	}
}
