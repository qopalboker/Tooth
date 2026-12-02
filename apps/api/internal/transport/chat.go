package transport

import (
	"net/http"

	"bita.invalid/clinic/api/internal/chat"
	"bita.invalid/clinic/api/internal/identity"
	"github.com/go-chi/chi/v5"
)

func (h identityHTTP) createConsultation(w http.ResponseWriter, r *http.Request) {
	session := identityCookie(r, patientCookie)
	if !identity.ValidToken(session) {
		identityError(w, identity.ErrUnauthenticated)
		return
	}
	if !h.authorizeCSRF(w, r, "patient", session) {
		return
	}
	key := identityKey(w, r)
	var input chat.ConsultationInput
	if key == "" || !readIdentityJSON(w, r, &input) {
		return
	}
	result, err := h.chat.CreateConsultation(r.Context(), session, key, input)
	if err != nil {
		identityError(w, err)
		return
	}
	status := http.StatusOK
	if result.Outcome == "created" {
		status = http.StatusCreated
	}
	respondIdentity(w, status, result)
}

func (h identityHTTP) patientConversations(w http.ResponseWriter, r *http.Request) {
	result, err := h.chat.PatientConversations(r.Context(), identityCookie(r, patientCookie),
		r.URL.Query().Get("status"), r.URL.Query().Get("cursor"))
	if err != nil {
		identityError(w, err)
		return
	}
	respondIdentity(w, http.StatusOK, result)
}

func (h identityHTTP) patientConversation(w http.ResponseWriter, r *http.Request) {
	result, err := h.chat.PatientConversation(r.Context(), identityCookie(r, patientCookie), chi.URLParam(r, "id"))
	if err != nil {
		identityError(w, err)
		return
	}
	respondIdentity(w, http.StatusOK, result)
}
