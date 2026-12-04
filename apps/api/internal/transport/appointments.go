package transport

import (
	"net/http"
	"strconv"

	"bita.invalid/clinic/api/internal/booking"
	"bita.invalid/clinic/api/internal/identity"
	"github.com/go-chi/chi/v5"
)

func readRequestFilters(w http.ResponseWriter, r *http.Request) (booking.RequestFilters, bool) {
	q := r.URL.Query()
	limit := 0
	if raw := q.Get("limit"); raw != "" {
		var err error
		limit, err = strconv.Atoi(raw)
		if err != nil || limit < 1 {
			identityError(w, identity.ErrInvalid)
			return booking.RequestFilters{}, false
		}
	}
	return booking.RequestFilters{From: q.Get("from"), Through: q.Get("through"), Status: q.Get("status"),
		Cursor: q.Get("cursor"), Search: q.Get("q"), Limit: limit}, true
}

func (h identityHTTP) appointmentRoutes(r chi.Router, checkout *booking.Checkout, realm string) {
	reply := func(w http.ResponseWriter, result any, err error) {
		if err != nil {
			identityError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, result)
	}
	r.Get("/appointments", func(w http.ResponseWriter, r *http.Request) {
		result, err := checkout.Appointments(r.Context(), realm, chatSession(r, realm))
		reply(w, result, err)
	})
	r.Get("/appointments/history", func(w http.ResponseWriter, r *http.Request) {
		filter, ok := readRequestFilters(w, r)
		if !ok {
			return
		}
		result, err := checkout.AppointmentHistory(r.Context(), realm, chatSession(r, realm), filter)
		reply(w, result, err)
	})
	r.Get("/appointments/{id}", func(w http.ResponseWriter, r *http.Request) {
		result, err := checkout.Appointment(r.Context(), realm, chatSession(r, realm), chi.URLParam(r, "id"))
		reply(w, result, err)
	})
	r.Get("/appointment-changes", func(w http.ResponseWriter, r *http.Request) {
		result, err := checkout.AppointmentChanges(r.Context(), realm, chatSession(r, realm))
		reply(w, result, err)
	})
	r.Get("/appointment-changes/history", func(w http.ResponseWriter, r *http.Request) {
		filter, ok := readRequestFilters(w, r)
		if !ok {
			return
		}
		result, err := checkout.AppointmentChangeHistory(r.Context(), realm, chatSession(r, realm), filter)
		reply(w, result, err)
	})
	r.Get("/appointments/{id}/slots", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		result, err := checkout.AppointmentSlots(r.Context(), realm, chatSession(r, realm), chi.URLParam(r, "id"),
			query.Get("from"), query.Get("to"))
		reply(w, result, err)
	})
	mutate := func(target, mandatedAction string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			session := chatSession(r, realm)
			key := h.bookingMutation(w, r, realm, session)
			var input booking.AppointmentAction
			if key == "" || !readIdentityJSON(w, r, &input) {
				return
			}
			if mandatedAction != "" {
				if input.Action != "" {
					identityError(w, identity.ErrInvalid)
					return
				}
				input.Action = mandatedAction
			}
			result, err := checkout.ApplyAppointmentAction(r.Context(), realm, session, key, target, chi.URLParam(r, "id"), input)
			reply(w, result, err)
		}
	}
	r.Post("/appointment-replacements/{id}/selection", mutate("change", "select_replacement"))
	r.Get("/no-show-followups", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		result, err := checkout.NoShowFollowUps(r.Context(), realm, chatSession(r, realm), query.Get("before"), query.Get("pending") == "true")
		reply(w, result, err)
	})
	r.Get("/no-show-followups/{id}/slots", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		result, err := checkout.NoShowSlots(r.Context(), realm, chatSession(r, realm), chi.URLParam(r, "id"),
			query.Get("from"), query.Get("to"))
		reply(w, result, err)
	})
	if realm == "patient" {
		r.Post("/no-show-followups/{id}/selection", mutate("no_show", "reschedule"))
		r.Get("/appointments/next", func(w http.ResponseWriter, r *http.Request) {
			visit, err := checkout.PatientNextVisit(r.Context(), chatSession(r, realm))
			reply(w, map[string]*booking.NextVisit{"appointment": visit}, err)
		})
		r.Post("/appointments/{id}/reschedule-requests", mutate("appointment", "reschedule"))
		r.Post("/appointments/{id}/cancellation-requests", mutate("appointment", "cancel"))
		return
	}
	r.Post("/no-show-followups/{id}/decisions", mutate("no_show", ""))
	r.Get("/appointments/agenda", func(w http.ResponseWriter, r *http.Request) {
		agenda, err := checkout.StaffAgenda(r.Context(), chatSession(r, realm))
		reply(w, agenda, err)
	})
	r.Get("/appointment-notice-targets/{id}", func(w http.ResponseWriter, r *http.Request) {
		item, err := checkout.StaffRequestTarget(r.Context(), chatSession(r, realm), chi.URLParam(r, "id"), r.URL.Query().Get("type"))
		reply(w, item, err)
	})
	r.Get("/appointment-availability", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		items, err := checkout.AppointmentAvailability(r.Context(), chatSession(r, realm), q.Get("doctor_id"), q.Get("from"), q.Get("to"))
		reply(w, items, err)
	})
	r.Get("/appointment-doctors", func(w http.ResponseWriter, r *http.Request) {
		items, err := checkout.AppointmentDoctors(r.Context(), chatSession(r, realm))
		reply(w, items, err)
	})
	r.Post("/appointment-requests/{id}/decisions", mutate("booking", ""))
	r.Post("/appointments/{id}/actions", mutate("appointment", ""))
	r.Post("/appointment-changes/{id}/decisions", mutate("change", ""))
	r.Post("/patients/{id}/manual-appointments", mutate("manual", "create"))
}
