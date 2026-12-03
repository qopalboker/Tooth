package transport

import (
	"context"
	"database/sql"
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

func (h identityHTTP) staffPatientAccountState(w http.ResponseWriter, r *http.Request) {
	state, err := h.service.PatientAccountState(r.Context(), identityCookie(r, staffCookie), chi.URLParam(r, "id"))
	if err != nil {
		identityError(w, err)
		return
	}
	respondIdentity(w, http.StatusOK, state)
}

func (h identityHTTP) staffPatientBlock(w http.ResponseWriter, r *http.Request) {
	session := identityCookie(r, staffCookie)
	if !identity.ValidToken(session) {
		identityError(w, identity.ErrUnauthenticated)
		return
	}
	if !h.authorizeCSRF(w, r, "staff", session) {
		return
	}
	key := identityKey(w, r)
	var input identity.BlockUpdate
	if key == "" || !readIdentityJSON(w, r, &input) {
		return
	}
	effect := func(ctx context.Context, tx *sql.Tx, patientID string) error {
		if h.chat != nil {
			if err := h.chat.CloseForBlock(ctx, tx, patientID); err != nil {
				return err
			}
		}
		if h.checkout != nil {
			return h.checkout.CancelOnBlock(ctx, tx, patientID)
		}
		return nil
	}
	state, err := h.service.UpdatePatientBlock(r.Context(), session, chi.URLParam(r, "id"), key, input, effect)
	if err != nil {
		identityError(w, err)
		return
	}
	respondIdentity(w, http.StatusOK, state)
}

func (h identityHTTP) staffPatientTimeline(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	page, err := h.service.PatientTimeline(r.Context(), identityCookie(r, staffCookie), chi.URLParam(r, "id"), query.Get("section"), query.Get("before"))
	if err != nil {
		identityError(w, err)
		return
	}
	respondIdentity(w, http.StatusOK, page)
}
