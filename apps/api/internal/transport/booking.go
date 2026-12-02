package transport

import (
	"net/http"

	"bita.invalid/clinic/api/internal/booking"
	"bita.invalid/clinic/api/internal/identity"
	"github.com/go-chi/chi/v5"
)

func (h identityHTTP) bookingMutation(w http.ResponseWriter, r *http.Request, realm, session string) string {
	if !identity.ValidToken(session) {
		identityError(w, identity.ErrUnauthenticated)
		return ""
	}
	if !h.authorizeCSRF(w, r, realm, session) {
		return ""
	}
	return identityKey(w, r)
}

func (h identityHTTP) staffBookingRoutes(router chi.Router, service *booking.Service) {
	const visit = "/conversations/{id}/visit-eligibility"
	router.Get(visit, func(w http.ResponseWriter, r *http.Request) {
		result, err := service.Options(r.Context(), identityCookie(r, staffCookie), chi.URLParam(r, "id"))
		if err != nil {
			identityError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, result)
	})
	router.Put(visit, func(w http.ResponseWriter, r *http.Request) {
		session := identityCookie(r, staffCookie)
		key := h.bookingMutation(w, r, "staff", session)
		var input booking.VisitInput
		if key == "" || !readIdentityJSON(w, r, &input) {
			return
		}
		result, err := service.Mark(r.Context(), session, chi.URLParam(r, "id"), key, input)
		if err != nil {
			identityError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, result)
	})
	const banks = "/settings/banks"
	router.Get(banks, func(w http.ResponseWriter, r *http.Request) {
		items, err := service.Banks(r.Context(), identityCookie(r, staffCookie))
		if err != nil {
			identityError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, items)
	})
	writeBank := func(w http.ResponseWriter, r *http.Request) {
		session := identityCookie(r, staffCookie)
		key := h.bookingMutation(w, r, "staff", session)
		var input booking.BankChange
		if key == "" || !readIdentityJSON(w, r, &input) {
			return
		}
		item, err := service.ChangeBank(r.Context(), session, r.Method, chi.URLParam(r, "id"), key, input)
		if err != nil {
			identityError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, item)
	}
	router.Post(banks, writeBank)
	router.Patch(banks+"/{id}", writeBank)
	router.Delete(banks+"/{id}", writeBank)
}

func (h identityHTTP) patientBookingRoutes(router chi.Router, service *booking.Service) {
	router.Get("/visit-eligibilities", func(w http.ResponseWriter, r *http.Request) {
		items, err := service.PatientList(r.Context(), identityCookie(r, patientCookie))
		if err != nil {
			identityError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, items)
	})
	router.Get("/visit-eligibilities/{id}/slots", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		items, err := service.PatientSlots(r.Context(), identityCookie(r, patientCookie), chi.URLParam(r, "id"),
			query.Get("from"), query.Get("to"))
		if err != nil {
			identityError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, items)
	})
	router.Post("/booking-attempts", func(w http.ResponseWriter, r *http.Request) {
		session := identityCookie(r, patientCookie)
		key := h.bookingMutation(w, r, "patient", session)
		var input booking.AttemptInput
		if key == "" || !readIdentityJSON(w, r, &input) {
			return
		}
		item, err := service.CreateAttempt(r.Context(), session, key, input)
		if err != nil {
			identityError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, item)
	})
	router.Get("/booking-attempts/{id}", func(w http.ResponseWriter, r *http.Request) {
		item, err := service.Attempt(r.Context(), identityCookie(r, patientCookie), chi.URLParam(r, "id"))
		if err != nil {
			identityError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, item)
	})
}
