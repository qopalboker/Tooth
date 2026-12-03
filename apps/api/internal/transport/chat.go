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

func (h identityHTTP) patientConversationSummary(w http.ResponseWriter, r *http.Request) {
	result, err := h.chat.PatientConversationSummary(r.Context(), identityCookie(r, patientCookie))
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

func (h identityHTTP) staffChatRoutes(r chi.Router) {
	r.Get("/conversations", h.staffConversations)
	r.Get("/conversations/assignees", h.conversationAssignees)
	r.Get("/conversations/unread-count", h.staffUnreadConversations)
	r.Get("/conversations/{id}", h.staffConversation)
	r.Put("/conversations/{id}/assignee", h.assignConversation)
	r.Put("/conversations/{id}/read", h.readForStaff)
	r.Post("/conversations/{id}/close", h.closeConversation("staff"))
	r.Get("/notifications", h.staffNotifications)
	r.Put("/notifications/{id}/read", h.readStaffNotification)
}

func (h identityHTTP) staffNotifications(w http.ResponseWriter, r *http.Request) {
	items, err := h.chat.StaffNotifications(r.Context(), identityCookie(r, staffCookie))
	if err != nil {
		identityError(w, err)
		return
	}
	respondIdentity(w, http.StatusOK, map[string][]chat.StaffNotification{"items": items})
}

func (h identityHTTP) readStaffNotification(w http.ResponseWriter, r *http.Request) {
	session := identityCookie(r, staffCookie)
	if !identity.ValidToken(session) {
		identityError(w, identity.ErrUnauthenticated)
		return
	}
	if !h.authorizeCSRF(w, r, "staff", session) {
		return
	}
	readAt, err := h.chat.ReadStaffNotification(r.Context(), session, chi.URLParam(r, "id"))
	if err != nil {
		identityError(w, err)
		return
	}
	respondIdentity(w, http.StatusOK, map[string]any{"read_at": readAt})
}

func (h identityHTTP) conversationAssignees(w http.ResponseWriter, r *http.Request) {
	items, err := h.chat.Assignees(r.Context(), identityCookie(r, staffCookie))
	if err != nil {
		identityError(w, err)
		return
	}
	respondIdentity(w, http.StatusOK, map[string][]chat.Assignee{"items": items})
}

func (h identityHTTP) assignConversation(w http.ResponseWriter, r *http.Request) {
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
		AssigneeID string `json:"assignee_id"`
	}
	if key == "" || !readIdentityJSON(w, r, &input) {
		return
	}
	if err := h.chat.Assign(r.Context(), session, chi.URLParam(r, "id"), input.AssigneeID, key); err != nil {
		identityError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (h identityHTTP) staffConversations(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	result, err := h.chat.StaffConversations(r.Context(), identityCookie(r, staffCookie), chat.StaffInboxFilter{
		Status: query.Get("status"), Cursor: query.Get("cursor"), PatientID: query.Get("patient_id"),
		Recent: query.Get("recent") == "true",
		Query:  query.Get("q"), Unread: query.Get("unread") == "true",
	})
	if err != nil {
		identityError(w, err)
		return
	}
	respondIdentity(w, http.StatusOK, result)
}

func (h identityHTTP) staffUnreadConversations(w http.ResponseWriter, r *http.Request) {
	count, err := h.chat.StaffUnread(r.Context(), identityCookie(r, staffCookie))
	if err != nil {
		identityError(w, err)
		return
	}
	respondIdentity(w, http.StatusOK, map[string]int{"unread_conversations": count})
}

func (h identityHTTP) staffConversation(w http.ResponseWriter, r *http.Request) {
	result, err := h.chat.StaffConversation(r.Context(), identityCookie(r, staffCookie), chi.URLParam(r, "id"))
	if err != nil {
		identityError(w, err)
		return
	}
	respondIdentity(w, http.StatusOK, result)
}

func (h identityHTTP) readForStaff(w http.ResponseWriter, r *http.Request) {
	session := identityCookie(r, staffCookie)
	if !identity.ValidToken(session) {
		identityError(w, identity.ErrUnauthenticated)
		return
	}
	var input struct {
		ThroughSeq int64 `json:"through_seq"`
	}
	if !h.authorizeCSRF(w, r, "staff", session) || !readIdentityJSON(w, r, &input) {
		return
	}
	result, err := h.chat.ReadForStaff(r.Context(), session, chi.URLParam(r, "id"), input.ThroughSeq)
	if err != nil {
		identityError(w, err)
		return
	}
	respondIdentity(w, http.StatusOK, result)
}

func (h identityHTTP) closeConversation(realm string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie := patientCookie
		if realm == "staff" {
			cookie = staffCookie
		}
		session := identityCookie(r, cookie)
		if !identity.ValidToken(session) {
			identityError(w, identity.ErrUnauthenticated)
			return
		}
		if !h.authorizeCSRF(w, r, realm, session) {
			return
		}
		key := identityKey(w, r)
		var input struct {
			Version int64 `json:"version"`
		}
		if key == "" || !readIdentityJSON(w, r, &input) {
			return
		}
		result, err := h.chat.Close(r.Context(), session, realm, chi.URLParam(r, "id"), key, input.Version)
		if err != nil {
			identityError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, result)
	}
}
