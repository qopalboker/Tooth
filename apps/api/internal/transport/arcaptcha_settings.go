package transport

import (
	"net/http"

	"bita.invalid/clinic/api/internal/identity"
	"github.com/go-chi/chi/v5"
)

func publicCaptcha(settings *identity.ArCaptchaSettings) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		siteKey, err := settings.SiteKey(r.Context())
		if err != nil {
			identityError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, map[string]string{"site_key": siteKey})
	}
}

func requireCaptcha(settings *identity.ArCaptchaSettings) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			siteKey, err := settings.SiteKey(r.Context())
			if err != nil || siteKey == "" {
				identityError(w, identity.ErrUpstream)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (h identityHTTP) arCaptchaRoutes(router chi.Router, settings *identity.ArCaptchaSettings) {
	const path = "/settings/arcaptcha"
	router.Get(path, func(w http.ResponseWriter, r *http.Request) {
		status, err := settings.Read(r.Context(), h.service, identityCookie(r, staffCookie))
		if err != nil {
			identityError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, status)
	})
	router.Put(path, func(w http.ResponseWriter, r *http.Request) {
		session := identityCookie(r, staffCookie)
		var input identity.ArCaptchaUpdate
		if h.bookingMutation(w, r, "staff", session) == "" || !readIdentityJSON(w, r, &input) {
			return
		}
		status, err := settings.Update(r.Context(), h.service, session, input)
		if err != nil {
			identityError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, status)
	})
	router.Post(path+"/check", func(w http.ResponseWriter, r *http.Request) {
		session := identityCookie(r, staffCookie)
		var input struct {
			Version *int64 `json:"version"`
			Token   string `json:"captcha_token"`
		}
		if h.bookingMutation(w, r, "staff", session) == "" || !readIdentityJSON(w, r, &input) {
			return
		}
		status, err := settings.Check(r.Context(), h.service, session, input.Version, input.Token)
		if err != nil {
			identityError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, status)
	})
}
