//go:build !foundationdev

package runtime

import (
	"bita.invalid/clinic/api/internal/platform"
	"github.com/go-chi/chi/v5"
)

func registerFoundation(_ *chi.Mux, _ string, _ *platform.Services) {}
