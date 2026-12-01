package transport

import (
	"net/http"

	"bita.invalid/clinic/api/internal/identity"
)

func (h identityHTTP) patientProfile(w http.ResponseWriter, r *http.Request) {
	session := identityCookie(r, patientCookie)
	if !identity.ValidToken(session) {
		identityError(w, identity.ErrUnauthenticated)
		return
	}
	if !h.authorizeCSRF(w, r, "patient", session) {
		return
	}
	key := identityKey(w, r)
	var input identity.ProfileUpdate
	if key == "" || !readIdentityJSON(w, r, &input) {
		return
	}
	version, err := h.service.UpdatePatientProfile(r.Context(), session, key, input)
	if err != nil {
		identityError(w, err)
		return
	}
	respondIdentity(w, http.StatusOK, map[string]int64{"version": version})
}
