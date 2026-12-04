package transport

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"bita.invalid/clinic/api/internal/identity"
	"bita.invalid/clinic/api/internal/media"
	"github.com/go-chi/chi/v5"
)

func (h identityHTTP) mediaRoutes(r chi.Router, realm string) {
	r.Post("/conversations/{id}/uploads", h.grantUpload(realm))
	r.Get("/uploads/{id}", h.uploadStatus(realm))
	r.Put("/uploads/{id}/content", h.uploadContent(realm))
	r.Get("/conversations/{id}/attachments", h.listAttachments(realm))
	r.Get("/attachments/{id}/content", h.attachmentContent(realm))
	if realm == "patient" {
		r.Post("/conversations/{id}/initial-attachments", h.linkInitialAttachments)
	} else {
		r.Get("/patients/{id}/attachments", h.patientRecordAttachments)
	}
}

func mediaActor(r *http.Request, realm string) media.Actor {
	cookie := patientCookie
	if realm == "staff" {
		cookie = staffCookie
	}
	return media.Actor{Realm: realm, Session: identityCookie(r, cookie)}
}

func (h identityHTTP) authorizeMedia(w http.ResponseWriter, r *http.Request, actor media.Actor) bool {
	if !identity.ValidToken(actor.Session) {
		identityError(w, identity.ErrUnauthenticated)
		return false
	}
	return h.authorizeCSRF(w, r, actor.Realm, actor.Session)
}

func mediaError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, media.ErrTooLarge):
		respondProblem(w, http.StatusRequestEntityTooLarge, err.Error())
	case errors.Is(err, media.ErrUnsupported):
		respondProblem(w, http.StatusUnsupportedMediaType, err.Error())
	case errors.Is(err, media.ErrVoiceTooLong):
		respondProblem(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, media.ErrPlaybackPending):
		w.Header().Set("Retry-After", "2")
		respondProblem(w, http.StatusServiceUnavailable, err.Error())
	case errors.Is(err, media.ErrNotReady):
		respondProblem(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, media.ErrInactive):
		respondProblem(w, http.StatusConflict, err.Error())
	default:
		identityError(w, err)
	}
}

func (h identityHTTP) grantUpload(realm string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor := mediaActor(r, realm)
		if !h.authorizeMedia(w, r, actor) {
			return
		}
		key := identityKey(w, r)
		var input media.GrantInput
		if key == "" || !readIdentityJSON(w, r, &input) {
			return
		}
		upload, err := h.media.Grant(r.Context(), actor, chi.URLParam(r, "id"), key, input)
		if err != nil {
			mediaError(w, err)
			return
		}
		respondIdentity(w, http.StatusCreated, struct {
			media.Upload
			ContentURL string `json:"content_url"`
		}{upload, "/api/v1/" + realm + "/uploads/" + upload.ID + "/content"})
	}
}

func (h identityHTTP) uploadStatus(realm string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		upload, err := h.media.Status(r.Context(), mediaActor(r, realm), chi.URLParam(r, "id"))
		if err != nil {
			mediaError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, upload)
	}
}

func (h identityHTTP) uploadContent(realm string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor := mediaActor(r, realm)
		if !h.authorizeMedia(w, r, actor) {
			return
		}
		controller := http.NewResponseController(w)
		_ = controller.SetReadDeadline(time.Now().Add(4 * time.Minute))
		_ = controller.SetWriteDeadline(time.Now().Add(5 * time.Minute))
		reader := http.MaxBytesReader(w, r.Body, media.MaxBytes)
		upload, err := h.media.Store(r.Context(), actor, chi.URLParam(r, "id"), reader, r.ContentLength)
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			err = media.ErrTooLarge
		}
		if err != nil {
			mediaError(w, err)
			return
		}
		respondIdentity(w, http.StatusAccepted, upload)
	}
}

func (h identityHTTP) linkInitialAttachments(w http.ResponseWriter, r *http.Request) {
	actor := mediaActor(r, "patient")
	if !h.authorizeMedia(w, r, actor) {
		return
	}
	key := identityKey(w, r)
	var input struct {
		IDs []string `json:"attachment_ids"`
	}
	if key == "" || !readIdentityJSON(w, r, &input) {
		return
	}
	result, err := h.media.LinkInitial(r.Context(), actor, chi.URLParam(r, "id"), key, input.IDs)
	if err != nil {
		mediaError(w, err)
		return
	}
	respondIdentity(w, http.StatusOK, result)
}

func (h identityHTTP) listAttachments(realm string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		items, err := h.media.ListInitial(r.Context(), mediaActor(r, realm), chi.URLParam(r, "id"))
		if err != nil {
			mediaError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, items)
	}
}

func (h identityHTTP) patientRecordAttachments(w http.ResponseWriter, r *http.Request) {
	result, err := h.media.ListPatientRecord(r.Context(), mediaActor(r, "staff"),
		chi.URLParam(r, "id"), r.URL.Query().Get("cursor"))
	if err != nil {
		mediaError(w, err)
		return
	}
	respondIdentity(w, http.StatusOK, result)
}

func (h identityHTTP) attachmentContent(realm string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		variant := r.URL.Query().Get("variant")
		if variant != "" && variant != "playback" {
			identityError(w, identity.ErrInvalid)
			return
		}
		content, err := h.media.OpenContent(r.Context(), mediaActor(r, realm), chi.URLParam(r, "id"), r.Header.Get("Range"), variant == "playback")
		if errors.Is(err, media.ErrRange) {
			w.Header().Set("Content-Range", "bytes */"+strconv.FormatInt(content.ByteSize, 10))
			respondProblem(w, http.StatusRequestedRangeNotSatisfiable, err.Error())
			return
		}
		if err != nil {
			mediaError(w, err)
			return
		}
		defer content.Body.Close()
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(3 * time.Minute))
		w.Header().Set("Content-Type", content.ContentType)
		w.Header().Set("Content-Length", strconv.FormatInt(content.Length, 10))
		w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": content.Filename}))
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		w.Header().Set("Accept-Ranges", "bytes")
		if content.ContentRange != "" {
			w.Header().Set("Content-Range", content.ContentRange)
			w.WriteHeader(http.StatusPartialContent)
		}
		if _, err := io.Copy(w, content.Body); err != nil {
			// A partial stream must not be completed as a successful response.
			panic(http.ErrAbortHandler)
		}
	}
}
