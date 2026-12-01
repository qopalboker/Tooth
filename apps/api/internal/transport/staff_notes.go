package transport

import (
	"net/http"

	"bita.invalid/clinic/api/internal/identity"
	"github.com/go-chi/chi/v5"
)

func (h identityHTTP) staffPatientNotes(w http.ResponseWriter, r *http.Request) {
	notes, err := h.service.PatientNotes(r.Context(), identityCookie(r, staffCookie), chi.URLParam(r, "id"), r.URL.Query().Get("cursor"))
	if err != nil {
		identityError(w, err)
		return
	}
	respondIdentity(w, http.StatusOK, notes)
}

func (h identityHTTP) staffPatientNoteCreate(w http.ResponseWriter, r *http.Request) {
	session := identityCookie(r, staffCookie)
	if !identity.ValidToken(session) {
		identityError(w, identity.ErrUnauthenticated)
		return
	}
	if !h.authorizeCSRF(w, r, "staff", session) {
		return
	}
	key := identityKey(w, r)
	var input struct {
		Text string `json:"text"`
	}
	if key == "" || !readIdentityJSON(w, r, &input) {
		return
	}
	note, err := h.service.CreatePatientNote(r.Context(), session, chi.URLParam(r, "id"), key, input.Text)
	if err != nil {
		identityError(w, err)
		return
	}
	respondIdentity(w, http.StatusCreated, note)
}

func (h identityHTTP) staffPatientNoteManagementPending(w http.ResponseWriter, r *http.Request) {
	session := identityCookie(r, staffCookie)
	if _, err := h.service.AuthorizeStaff(r.Context(), session, identity.NoteManage); err != nil {
		identityError(w, err)
		return
	}
	if !h.authorizeCSRF(w, r, "staff", session) {
		return
	}
	identityError(w, identity.ErrPolicyPending)
}
