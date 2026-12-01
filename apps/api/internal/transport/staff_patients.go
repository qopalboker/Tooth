package transport

import (
	"net/http"
	"strconv"

	"bita.invalid/clinic/api/internal/identity"
	"github.com/go-chi/chi/v5"
)

func (h identityHTTP) staffPatientDirectory(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	limit := 20
	var err error
	if raw := query.Get("limit"); raw != "" {
		limit, err = strconv.Atoi(raw)
	}
	if err != nil {
		identityError(w, identity.ErrInvalid)
		return
	}
	page, err := h.service.FindPatients(r.Context(), identityCookie(r, staffCookie), query.Get("q"), query.Get("cursor"), limit)
	if err != nil {
		identityError(w, err)
		return
	}
	respondIdentity(w, http.StatusOK, page)
}

func (h identityHTTP) staffPatientRecord(w http.ResponseWriter, r *http.Request) {
	item, err := h.service.PatientDirectoryRecord(r.Context(), identityCookie(r, staffCookie), chi.URLParam(r, "id"))
	if err != nil {
		identityError(w, err)
		return
	}
	respondIdentity(w, http.StatusOK, item)
}
