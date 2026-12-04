package transport

import (
	"net/http"

	"bita.invalid/clinic/api/internal/payments"
	"github.com/go-chi/chi/v5"
)

func (h identityHTTP) paymentSettingsRoutes(r chi.Router, settings *payments.Settings) {
	const path = "/settings/payment-gateways/{provider}"
	r.Get(path, func(w http.ResponseWriter, r *http.Request) {
		status, err := settings.Read(r.Context(), identityCookie(r, staffCookie), chi.URLParam(r, "provider"))
		if err != nil {
			identityError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, status)
	})
	r.Put(path, func(w http.ResponseWriter, r *http.Request) {
		session := identityCookie(r, staffCookie)
		var input payments.SettingsUpdate
		if h.bookingMutation(w, r, "staff", session) == "" || !readIdentityJSON(w, r, &input) {
			return
		}
		status, err := settings.Update(r.Context(), session, chi.URLParam(r, "provider"), input)
		if err != nil {
			identityError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, status)
	})
}
