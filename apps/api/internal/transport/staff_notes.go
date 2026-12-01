package transport

import (
	"net/http"
	"strconv"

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

func (h identityHTTP) staffPatientNoteCommand(w http.ResponseWriter, r *http.Request) (session, key string) {
	session = identityCookie(r, staffCookie)
	if _, err := h.service.AuthorizeStaff(r.Context(), session, identity.NoteManage); err != nil {
		identityError(w, err)
		return "", ""
	}
	if !h.authorizeCSRF(w, r, "staff", session) {
		return "", ""
	}
	return session, identityKey(w, r)
}

func (h identityHTTP) staffPatientNoteEdit(w http.ResponseWriter, r *http.Request) {
	session, key := h.staffPatientNoteCommand(w, r)
	var input identity.NoteEdit
	if key == "" || !readIdentityJSON(w, r, &input) {
		return
	}
	note, err := h.service.EditPatientNote(r.Context(), session, chi.URLParam(r, "id"), chi.URLParam(r, "noteID"), key, input)
	if err != nil {
		identityError(w, err)
		return
	}
	respondIdentity(w, http.StatusOK, note)
}

func (h identityHTTP) staffPatientNoteDelete(w http.ResponseWriter, r *http.Request) {
	session, key := h.staffPatientNoteCommand(w, r)
	if key == "" {
		return
	}
	match := r.Header.Get("If-Match")
	var version int64
	if len(match) >= 3 && match[0] == '"' && match[len(match)-1] == '"' {
		version, _ = strconv.ParseInt(match[1:len(match)-1], 10, 64)
	}
	if version < 1 || match != strconv.Quote(strconv.FormatInt(version, 10)) {
		respondProblem(w, http.StatusBadRequest, "invalid_request")
		return
	}
	if err := h.service.DeletePatientNote(r.Context(), session, chi.URLParam(r, "id"), chi.URLParam(r, "noteID"), key, version); err != nil {
		identityError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}
