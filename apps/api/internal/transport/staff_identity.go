package transport

import (
	"net/http"

	"bita.invalid/clinic/api/internal/identity"
	"github.com/go-chi/chi/v5"
)

const staffCookie = "bita_staff_session"

func (h identityHTTP) staffRoutes(r chi.Router) {
	r.Post("/session", h.staffLogin)
	r.Delete("/session", h.staffLogout)
	r.Get("/me", h.staffMe)
	r.Get("/profile", h.staffProfile)
	r.Put("/profile", h.saveStaffProfile)
	r.Put("/password", h.changeStaffPassword)
	r.Get("/accounts", h.staffAccounts)
	r.Post("/accounts", h.createStaff)
	r.Patch("/accounts/{id}", h.updateStaff)
	r.Get("/patients", h.staffPatientDirectory)
	r.Get("/patients/{id}", h.staffPatientRecord)
	r.Get("/patients/{id}/account-state", h.staffPatientAccountState)
	r.Put("/patients/{id}/block-state", h.staffPatientBlock)
	r.Get("/patients/{id}/timeline", h.staffPatientTimeline)
	r.Get("/patients/{id}/notes", h.staffPatientNotes)
	r.Post("/patients/{id}/notes", h.staffPatientNoteCreate)
	r.Patch("/patients/{id}/notes/{noteID}", h.staffPatientNoteEdit)
	r.Delete("/patients/{id}/notes/{noteID}", h.staffPatientNoteDelete)
}

func (h identityHTTP) staffLogin(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !readIdentityJSON(w, r, &input) {
		return
	}
	account, session, err := h.service.StaffLogin(r.Context(), input.Username, input.Password, identityCookie(r, staffCookie), h.ip(r))
	if err != nil {
		identityError(w, err)
		return
	}
	setIdentityCookie(w, staffCookie, session, int(identity.StaffSessionTTL.Seconds()))
	respondIdentity(w, http.StatusOK, account)
}

func (h identityHTTP) staffMe(w http.ResponseWriter, r *http.Request) {
	session := identityCookie(r, staffCookie)
	account, err := h.service.StaffSetupSession(r.Context(), session)
	if err != nil {
		identityError(w, err)
		return
	}
	respondIdentity(w, http.StatusOK, struct {
		identity.Staff
		CSRF         string                `json:"csrf_token"`
		Capabilities []identity.Capability `json:"capabilities"`
	}{account, h.service.CSRF("staff", session), account.Capabilities()})
}

func (h identityHTTP) staffLogout(w http.ResponseWriter, r *http.Request) {
	session := identityCookie(r, staffCookie)
	if identity.ValidToken(session) {
		if !h.authorizeCSRF(w, r, "staff", session) {
			return
		}
		if err := h.service.StaffLogout(r.Context(), session); err != nil {
			identityError(w, err)
			return
		}
	}
	setIdentityCookie(w, staffCookie, "", -1)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (h identityHTTP) staffAdminRequest(w http.ResponseWriter, r *http.Request) string {
	session := identityCookie(r, staffCookie)
	if _, err := h.service.AuthorizeStaff(r.Context(), session, identity.StaffManage); err != nil {
		identityError(w, err)
		return ""
	}
	if !h.authorizeCSRF(w, r, "staff", session) {
		return ""
	}
	return session
}

func (h identityHTTP) createStaff(w http.ResponseWriter, r *http.Request) {
	session := h.staffAdminRequest(w, r)
	var input identity.StaffAccountInput
	if session == "" || !readIdentityJSON(w, r, &input) {
		return
	}
	account, err := h.service.CreateStaff(r.Context(), session, input)
	if err != nil {
		identityError(w, err)
		return
	}
	respondIdentity(w, http.StatusCreated, account)
}

func (h identityHTTP) staffAccounts(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	page, err := h.service.StaffAccounts(r.Context(), identityCookie(r, staffCookie), identity.StaffAccountFilters{
		Search: query.Get("q"), After: query.Get("after"), Role: query.Get("role"), Status: query.Get("status"), Profile: query.Get("profile"),
	})
	if err != nil {
		identityError(w, err)
		return
	}
	respondIdentity(w, http.StatusOK, page)
}

func (h identityHTTP) updateStaff(w http.ResponseWriter, r *http.Request) {
	session := h.staffAdminRequest(w, r)
	var input identity.StaffAccountUpdate
	if session == "" || !readIdentityJSON(w, r, &input) {
		return
	}
	account, err := h.service.UpdateStaff(r.Context(), session, chi.URLParam(r, "id"), input)
	if err != nil {
		identityError(w, err)
		return
	}
	respondIdentity(w, http.StatusOK, account)
}

func (h identityHTTP) staffProfile(w http.ResponseWriter, r *http.Request) {
	profile, err := h.service.StaffProfile(r.Context(), identityCookie(r, staffCookie))
	if err != nil {
		identityError(w, err)
		return
	}
	respondIdentity(w, http.StatusOK, profile)
}

func (h identityHTTP) saveStaffProfile(w http.ResponseWriter, r *http.Request) {
	session := h.staffSetupRequest(w, r)
	var input identity.StaffProfileInput
	if session == "" || !readIdentityJSON(w, r, &input) {
		return
	}
	profile, err := h.service.SaveStaffProfile(r.Context(), session, input)
	if err != nil {
		identityError(w, err)
		return
	}
	respondIdentity(w, http.StatusOK, profile)
}

func (h identityHTTP) changeStaffPassword(w http.ResponseWriter, r *http.Request) {
	session := h.staffSetupRequest(w, r)
	var input struct {
		Current string `json:"current_password"`
		Next    string `json:"new_password"`
	}
	if session == "" || !readIdentityJSON(w, r, &input) {
		return
	}
	replacement, err := h.service.ChangeStaffPassword(r.Context(), session, input.Current, input.Next, h.ip(r))
	if err != nil {
		identityError(w, err)
		return
	}
	setIdentityCookie(w, staffCookie, replacement, int(identity.StaffSessionTTL.Seconds()))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (h identityHTTP) staffSetupRequest(w http.ResponseWriter, r *http.Request) string {
	session := identityCookie(r, staffCookie)
	if !identity.ValidToken(session) {
		identityError(w, identity.ErrUnauthenticated)
		return ""
	}
	if !h.authorizeCSRF(w, r, "staff", session) {
		return ""
	}
	return session
}
