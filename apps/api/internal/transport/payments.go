package transport

import (
	"errors"
	"net/http"
	"strconv"

	"bita.invalid/clinic/api/internal/booking"
	"bita.invalid/clinic/api/internal/identity"
	"github.com/go-chi/chi/v5"
)

const ZibalCallbackPath = "/api/v1/patient/payments/zibal/callback"

func requestPage(r *http.Request, id string) string {
	locale := "fa"
	if cookie, err := r.Cookie("bita_locale"); err == nil && cookie.Value == "en" {
		locale = "en"
	}
	page := "/" + locale + "/portal/requests"
	if id != "" {
		page += "?request=" + id
	}
	return page
}

func (h identityHTTP) patientCheckoutRoutes(r chi.Router, service *booking.Checkout) {
	session := func(r *http.Request) string { return identityCookie(r, patientCookie) }
	reply := func(w http.ResponseWriter, item any, err error) {
		if err != nil {
			identityError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, item)
	}
	r.Post("/booking-attempts/{id}/finalize", func(w http.ResponseWriter, r *http.Request) {
		if h.bookingMutation(w, r, "patient", session(r)) == "" {
			return
		}
		item, err := service.Finalize(r.Context(), session(r), chi.URLParam(r, "id"))
		reply(w, item, err)
	})
	r.Get("/appointment-requests", func(w http.ResponseWriter, r *http.Request) {
		items, err := service.PatientRequests(r.Context(), session(r))
		reply(w, items, err)
	})
	r.Get("/appointment-requests/history", func(w http.ResponseWriter, r *http.Request) {
		filter, ok := readRequestFilters(w, r)
		if !ok {
			return
		}
		items, err := service.PatientRequestHistory(r.Context(), session(r), filter)
		reply(w, items, err)
	})
	const request = "/appointment-requests/{id}"
	r.Get(request, func(w http.ResponseWriter, r *http.Request) {
		item, err := service.PatientRequest(r.Context(), session(r), chi.URLParam(r, "id"))
		reply(w, item, err)
	})
	r.Post(request+"/payment-attempts", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Previous *string `json:"previous_payment_attempt_id"`
		}
		if h.bookingMutation(w, r, "patient", session(r)) == "" || !readIdentityJSON(w, r, &input) {
			return
		}
		item, err := service.StartPayment(r.Context(), session(r), chi.URLParam(r, "id"), input.Previous)
		reply(w, item, err)
	})
	r.Post(request+"/cancel-payment", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Confirmed bool `json:"confirmed"`
		}
		if h.bookingMutation(w, r, "patient", session(r)) == "" || !readIdentityJSON(w, r, &input) {
			return
		}
		item, err := service.CancelPayment(r.Context(), session(r), chi.URLParam(r, "id"), input.Confirmed)
		reply(w, item, err)
	})
	r.Get("/payment-attempts/{id}/redirect", func(w http.ResponseWriter, r *http.Request) {
		site := r.Header.Get("Sec-Fetch-Site")
		if r.Header.Get("Sec-Purpose") != "" || site != "" && site != "same-origin" && site != "none" {
			respondProblem(w, http.StatusForbidden, "invalid_navigation")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		destination, requestID, err := service.Redirect(r.Context(), session(r), chi.URLParam(r, "id"))
		if err != nil {
			if requestID != "" {
				http.Redirect(w, r, requestPage(r, requestID), http.StatusSeeOther)
				return
			}
			identityError(w, err)
			return
		}
		w.Header().Set("Referrer-Policy", "origin")
		http.Redirect(w, r, destination, http.StatusSeeOther)
	})
	r.Get("/payments/zibal/callback", func(w http.ResponseWriter, r *http.Request) {
		track, err := strconv.ParseInt(r.URL.Query().Get("trackId"), 10, 64)
		if err != nil || track <= 0 {
			respondProblem(w, http.StatusUnprocessableEntity, "invalid_request")
			return
		}
		id, err := service.Callback(r.Context(), "zibal", strconv.FormatInt(track, 10), session(r))
		if err != nil && id == "" && !errors.Is(err, identity.ErrNotFound) {
			identityError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		http.Redirect(w, r, requestPage(r, id), http.StatusSeeOther)
	})
}

func (h identityHTTP) refundReviewRoutes(r chi.Router, checkout *booking.Checkout, realm string) {
	const path = "/refund-requests/{id}"
	r.Get(path+"/slots", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		items, err := checkout.RefundSlots(r.Context(), realm, chatSession(r, realm), chi.URLParam(r, "id"), q.Get("from"), q.Get("to"))
		if err != nil {
			identityError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, items)
	})
	operation := "/replacement"
	if realm == "staff" {
		operation = "/decisions"
	}
	r.Post(path+operation, func(w http.ResponseWriter, r *http.Request) {
		session := chatSession(r, realm)
		key := h.bookingMutation(w, r, realm, session)
		var input booking.RefundDecision
		if key == "" || !readIdentityJSON(w, r, &input) {
			return
		}
		outcome, err := checkout.DecideRefund(r.Context(), realm, session, chi.URLParam(r, "id"), key, input)
		if err != nil {
			identityError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, outcome)
	})
}

func (h identityHTTP) staffCheckoutRoutes(r chi.Router, checkout *booking.Checkout) {
	reply := func(w http.ResponseWriter, result any, err error) {
		if err != nil {
			identityError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, result)
	}
	r.Get("/patients/{id}/appointment-requests", func(w http.ResponseWriter, r *http.Request) {
		items, err := checkout.PatientBookingRecord(r.Context(), identityCookie(r, staffCookie), chi.URLParam(r, "id"))
		reply(w, items, err)
	})
	r.Get("/patients/{id}/appointment-requests/history", func(w http.ResponseWriter, r *http.Request) {
		filter, ok := readRequestFilters(w, r)
		if !ok {
			return
		}
		items, err := checkout.StaffPatientBookingHistory(r.Context(), identityCookie(r, staffCookie), chi.URLParam(r, "id"), filter)
		reply(w, items, err)
	})

	r.Get("/appointment-requests", func(w http.ResponseWriter, r *http.Request) {
		items, err := checkout.StaffRequests(r.Context(), identityCookie(r, staffCookie))
		reply(w, items, err)
	})
	r.Get("/appointment-requests/queue", func(w http.ResponseWriter, r *http.Request) {
		filter, ok := readRequestFilters(w, r)
		if !ok {
			return
		}
		items, err := checkout.StaffRequestQueue(r.Context(), identityCookie(r, staffCookie), filter)
		reply(w, items, err)
	})
	r.Get("/payment-reviews", func(w http.ResponseWriter, r *http.Request) {
		page, err := checkout.StaffPaymentReviews(r.Context(), identityCookie(r, staffCookie), r.URL.Query().Get("before"))
		if err != nil {
			identityError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, page)
	})
	r.Post("/refund-requests/{id}/approve", func(w http.ResponseWriter, r *http.Request) {
		session := identityCookie(r, staffCookie)
		key := h.bookingMutation(w, r, "staff", session)
		if key == "" {
			return
		}
		item, err := checkout.ApproveRefund(r.Context(), session, chi.URLParam(r, "id"), key)
		if err != nil {
			identityError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, item)
	})
	r.Post("/refund-requests/{id}/manual-completion", func(w http.ResponseWriter, r *http.Request) {
		session := identityCookie(r, staffCookie)
		key := h.bookingMutation(w, r, "staff", session)
		var input booking.ManualRefund
		if key == "" || !readIdentityJSON(w, r, &input) {
			return
		}
		item, err := checkout.RecordRefund(r.Context(), session, chi.URLParam(r, "id"), key, input)
		if err != nil {
			identityError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, item)
	})
}
