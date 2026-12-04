package transport

import (
	"net/http"

	"bita.invalid/clinic/api/internal/calendar"
	"bita.invalid/clinic/api/internal/identity"
	"github.com/go-chi/chi/v5"
)

func (h identityHTTP) staffScheduleRoutes(router chi.Router, schedule *calendar.Service) {
	router.Get("/calendar", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		entries, err := schedule.StaffCalendar(r.Context(), identityCookie(r, staffCookie), query.Get("from"), query.Get("to"))
		if err != nil {
			identityError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, entries)
	})
	router.Get("/calendar/entries", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		page, err := schedule.StaffCalendarDetails(r.Context(), identityCookie(r, staffCookie), query.Get("from"),
			query.Get("to"), query.Get("q"), query.Get("status"), query.Get("after"))
		if err != nil {
			identityError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, page)
	})
	router.Get("/calendar/availability", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		slots, err := schedule.StaffAvailability(r.Context(), identityCookie(r, staffCookie),
			query.Get("doctor_id"), query.Get("from"), query.Get("to"))
		if err != nil {
			identityError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, slots)
	})
	router.Get("/calendar/schedule", func(w http.ResponseWriter, r *http.Request) {
		current, err := schedule.Get(r.Context(), identityCookie(r, staffCookie))
		if err != nil {
			identityError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, current)
	})
	router.Put("/calendar/schedule", func(w http.ResponseWriter, r *http.Request) {
		session := identityCookie(r, staffCookie)
		if !identity.ValidToken(session) {
			identityError(w, identity.ErrUnauthenticated)
			return
		}
		if !h.authorizeCSRF(w, r, "staff", session) {
			return
		}
		key := identityKey(w, r)
		var update calendar.Update
		if key == "" || !readIdentityJSON(w, r, &update) {
			return
		}
		saved, err := schedule.Save(r.Context(), session, key, update)
		if err != nil {
			identityError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, saved)
	})
}
