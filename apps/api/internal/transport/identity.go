package transport

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"bita.invalid/clinic/api/internal/booking"
	"bita.invalid/clinic/api/internal/calendar"
	"bita.invalid/clinic/api/internal/chat"
	"bita.invalid/clinic/api/internal/identity"
	"bita.invalid/clinic/api/internal/media"
	"bita.invalid/clinic/api/internal/payments"
	"github.com/go-chi/chi/v5"
)

const patientCookie = "bita_patient_session"

type IdentityOptions struct {
	PatientOrigin      string
	StaffOrigin        string
	TrustProxy         bool
	ConsultationDrafts bool
	Chat               *chat.Service
	Media              *media.Service
	Calendar           *calendar.Service
	Booking            *booking.Service
	Checkout           *booking.Checkout
	PaymentSettings    *payments.Settings
	ArCaptcha          *identity.ArCaptchaSettings
	DevelopmentStaff   []identity.DevelopmentStaffAccount
	DevelopmentPatient map[string]string
	DevelopmentCaptcha func() string
}

type identityHTTP struct {
	service    *identity.Service
	chat       *chat.Service
	checkout   *booking.Checkout
	media      *media.Service
	trustProxy bool
}

func RegisterIdentity(router chi.Router, service *identity.Service, options IdentityOptions) {
	h := identityHTTP{service: service, chat: options.Chat, checkout: options.Checkout, media: options.Media, trustProxy: options.TrustProxy}
	patientHost := realmOrigin(options.PatientOrigin)
	router.Route("/api/v1/public", func(r chi.Router) {
		r.Use(patientHost)
		if options.DevelopmentPatient != nil {
			r.Get("/development-access", func(w http.ResponseWriter, _ *http.Request) {
				respondIdentity(w, http.StatusOK, options.DevelopmentPatient)
			})
		}
		if options.DevelopmentCaptcha != nil {
			r.Get("/development-captcha", func(w http.ResponseWriter, r *http.Request) {
				result := map[string]string{"status": "development"}
				if r.URL.Query().Get("challenge") == "1" {
					result["challenge"] = options.DevelopmentCaptcha()
				}
				respondIdentity(w, http.StatusOK, result)
			})
		}
		r.Post("/login/otp", h.beginPatient)
		r.Post("/login/verify", h.verifyPatient)
		r.Post("/login/profile", h.profilePatient)
		if options.ArCaptcha != nil {
			r.Get("/consultation-captcha", publicCaptcha(options.ArCaptcha))
		}
		if options.ConsultationDrafts || options.ArCaptcha != nil {
			r.Group(func(drafts chi.Router) {
				if !options.ConsultationDrafts {
					drafts.Use(requireCaptcha(options.ArCaptcha))
				}
				drafts.Post("/consultation-drafts", h.createDraft)
				drafts.Post("/consultation-drafts/{id}/captcha", h.verifyCaptcha)
				drafts.Post("/consultation-drafts/{id}/otp", h.beginDraftOTP)
				drafts.Post("/consultation-drafts/{id}/complete", h.completeDraft)
			})
		}
	})
	router.Route("/api/v1/patient", func(r chi.Router) {
		r.Use(patientHost)
		r.Get("/me", h.patientMe)
		r.Patch("/me", h.patientProfile)
		r.Delete("/session", h.patientLogout)
		if options.Booking != nil {
			h.patientBookingRoutes(r, options.Booking)
		}
		if h.checkout != nil {
			h.patientCheckoutRoutes(r, h.checkout)
			h.appointmentRoutes(r, h.checkout, "patient")
			h.refundReviewRoutes(r, h.checkout, "patient")
		}
		if h.chat != nil {
			r.Post("/consultations", h.createConsultation)
			r.Get("/conversations", h.patientConversations)
			r.Get("/conversations/summary", h.patientConversationSummary)
			r.Get("/conversations/{id}", h.patientConversation)
			r.Post("/conversations/{id}/close", h.closeConversation("patient"))
			h.liveChatRoutes(r, "patient")
		}
		if h.media != nil {
			h.mediaRoutes(r, "patient")
		}
	})
	router.Route("/api/v1/staff", func(r chi.Router) {
		r.Use(realmOrigin(options.StaffOrigin))
		if options.DevelopmentStaff != nil {
			r.Get("/development-access", func(w http.ResponseWriter, _ *http.Request) {
				respondIdentity(w, http.StatusOK, options.DevelopmentStaff)
			})
		}
		h.staffRoutes(r)
		if options.PaymentSettings != nil {
			h.paymentSettingsRoutes(r, options.PaymentSettings)
		}
		if options.ArCaptcha != nil {
			h.arCaptchaRoutes(r, options.ArCaptcha)
		}
		if options.Booking != nil {
			h.staffBookingRoutes(r, options.Booking)
		}
		if h.checkout != nil {
			h.staffCheckoutRoutes(r, h.checkout)
			h.appointmentRoutes(r, h.checkout, "staff")
			h.refundReviewRoutes(r, h.checkout, "staff")
		}
		if options.Calendar != nil {
			h.staffScheduleRoutes(r, options.Calendar)
		}
		if h.chat != nil {
			h.staffChatRoutes(r)
			h.liveChatRoutes(r, "staff")
		}
		if h.media != nil {
			h.mediaRoutes(r, "staff")
		}
	})
}

func realmOrigin(origin string) func(http.Handler) http.Handler {
	parsed, _ := url.Parse(origin)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requestOrigin := r.Header.Get("Origin")
			if parsed == nil || parsed.Host == "" || !strings.EqualFold(r.Host, parsed.Host) {
				respondProblem(w, http.StatusNotFound, "not_found")
				return
			}
			if requestOrigin != "" && requestOrigin != origin || r.Method != http.MethodGet && requestOrigin == "" {
				respondProblem(w, http.StatusForbidden, "csrf_failed")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (h identityHTTP) ip(r *http.Request) string {
	address, _, _ := net.SplitHostPort(r.RemoteAddr)
	if h.trustProxy {
		if forwarded, err := netip.ParseAddr(r.Header.Get("X-Forwarded-For")); err == nil {
			return forwarded.Unmap().String()
		}
	}
	return address
}

func readIdentityJSON(w http.ResponseWriter, r *http.Request, destination any) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		respondProblem(w, http.StatusUnsupportedMediaType, "unsupported_media")
		return false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil || decoder.Decode(new(any)) != io.EOF {
		respondProblem(w, http.StatusBadRequest, "invalid_request")
		return false
	}
	return true
}

func identityKey(w http.ResponseWriter, r *http.Request) string {
	value := r.Header.Get("Idempotency-Key")
	if len(value) < 16 || len(value) > 128 || strings.ContainsFunc(value, func(r rune) bool {
		return !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '-' || r == '_')
	}) {
		respondProblem(w, http.StatusBadRequest, "invalid_request")
		return ""
	}
	return value
}

func respondIdentity(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func respondProblem(w http.ResponseWriter, status int, code string) {
	var requestID [16]byte
	rand.Read(requestID[:])
	respondIdentity(w, status, map[string]any{"error": map[string]string{
		"code": code, "request_id": hex.EncodeToString(requestID[:]),
	}})
}

func identityError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, identity.ErrInvalid), errors.Is(err, identity.ErrOTP),
		errors.Is(err, identity.ErrCaptchaRequired), errors.Is(err, identity.ErrCaptcha):
		respondProblem(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, identity.ErrExpired), errors.Is(err, chat.ErrCursorExpired):
		respondProblem(w, http.StatusGone, err.Error())
	case errors.Is(err, identity.ErrUnauthenticated):
		respondProblem(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, identity.ErrForbidden), errors.Is(err, identity.ErrAccountBlocked), errors.Is(err, identity.ErrStaffSetupRequired):
		respondProblem(w, http.StatusForbidden, err.Error())
	case errors.Is(err, identity.ErrNotFound):
		respondProblem(w, http.StatusNotFound, err.Error())
	case errors.Is(err, identity.ErrConflict), errors.Is(err, identity.ErrStaffConflict), errors.Is(err, identity.ErrStaleVersion),
		errors.Is(err, chat.ErrConversationClosed), errors.Is(err, media.ErrNotReady):
		respondProblem(w, http.StatusConflict, err.Error())
	case errors.Is(err, identity.ErrRate), errors.Is(err, identity.ErrRetry):
		w.Header().Set("Retry-After", "30")
		respondProblem(w, http.StatusTooManyRequests, err.Error())
	default:
		respondProblem(w, http.StatusServiceUnavailable, "upstream_unavailable")
	}
}

func (h identityHTTP) beginPatient(w http.ResponseWriter, r *http.Request) {
	key := identityKey(w, r)
	var input struct{ Mobile string }
	if key == "" || !readIdentityJSON(w, r, &input) {
		return
	}
	challenge, err := h.service.BeginLogin(r.Context(), input.Mobile, h.ip(r), key)
	if err != nil {
		identityError(w, err)
		return
	}
	respondIdentity(w, http.StatusAccepted, challenge)
}

type otpInput struct {
	ID   string `json:"challenge_id"`
	Code string `json:"otp"`
}

func (h identityHTTP) verifyPatient(w http.ResponseWriter, r *http.Request) {
	key := identityKey(w, r)
	var input otpInput
	if key == "" || !readIdentityJSON(w, r, &input) {
		return
	}
	login, err := h.service.VerifyLogin(r.Context(), input.ID, input.Code, key)
	h.sendPatientLogin(w, login, err)
}

func (h identityHTTP) profilePatient(w http.ResponseWriter, r *http.Request) {
	key := identityKey(w, r)
	var input struct {
		Proof     string
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
	}
	if key == "" || !readIdentityJSON(w, r, &input) {
		return
	}
	login, err := h.service.CompleteProfile(r.Context(), input.Proof, input.FirstName, input.LastName, key)
	h.sendPatientLogin(w, login, err)
}

func (h identityHTTP) sendPatientLogin(w http.ResponseWriter, login identity.PatientLogin, err error) {
	if err != nil {
		identityError(w, err)
		return
	}
	if login.Session != "" {
		setIdentityCookie(w, patientCookie, login.Session, int(identity.PatientSessionTTL.Seconds()))
	}
	respondIdentity(w, http.StatusOK, login)
}

func setIdentityCookie(w http.ResponseWriter, name, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: token, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
}

func identityCookie(r *http.Request, name string) string {
	if cookie, err := r.Cookie(name); err == nil {
		return cookie.Value
	}
	return ""
}

func (h identityHTTP) patientMe(w http.ResponseWriter, r *http.Request) {
	session := identityCookie(r, patientCookie)
	patient, err := h.service.PatientSession(r.Context(), session)
	if err != nil {
		identityError(w, err)
		return
	}
	respondIdentity(w, http.StatusOK, struct {
		identity.Patient
		CSRF         string                `json:"csrf_token"`
		Capabilities []identity.Capability `json:"capabilities"`
	}{patient, h.service.CSRF("patient", session), patient.Capabilities()})
}

func (h identityHTTP) patientLogout(w http.ResponseWriter, r *http.Request) {
	session := identityCookie(r, patientCookie)
	if identity.ValidToken(session) {
		if !h.authorizeCSRF(w, r, "patient", session) {
			return
		}
		if err := h.service.PatientLogout(r.Context(), session); err != nil {
			identityError(w, err)
			return
		}
	}
	setIdentityCookie(w, patientCookie, "", -1)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (h identityHTTP) authorizeCSRF(w http.ResponseWriter, r *http.Request, realm, session string) bool {
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-CSRF-Token")), []byte(h.service.CSRF(realm, session))) != 1 {
		respondProblem(w, http.StatusForbidden, "csrf_failed")
		return false
	}
	return true
}

const draftTokenHeader = "X-Draft-Token"

func (h identityHTTP) createDraft(w http.ResponseWriter, r *http.Request) {
	key := identityKey(w, r)
	var input struct{}
	if key == "" || !readIdentityJSON(w, r, &input) {
		return
	}
	draft, err := h.service.CreateDraft(r.Context(), h.ip(r), key)
	if err != nil {
		identityError(w, err)
		return
	}
	respondIdentity(w, http.StatusCreated, draft)
}

func (h identityHTTP) verifyCaptcha(w http.ResponseWriter, r *http.Request) {
	key := identityKey(w, r)
	var input struct {
		Token     string `json:"captcha_token"`
		Mobile    string
		Confirmed bool
		Version   int
	}
	if key == "" || !readIdentityJSON(w, r, &input) {
		return
	}
	expires, err := h.service.VerifyDraftCaptcha(r.Context(), chi.URLParam(r, "id"), r.Header.Get(draftTokenHeader),
		input.Token, input.Mobile, h.ip(r), key, input.Confirmed, input.Version)
	if err != nil {
		identityError(w, err)
		return
	}
	respondIdentity(w, http.StatusOK, map[string]any{"verification_expires_at": expires})
}

func (h identityHTTP) beginDraftOTP(w http.ResponseWriter, r *http.Request) {
	key := identityKey(w, r)
	var input struct{ Mobile string }
	if key == "" || !readIdentityJSON(w, r, &input) {
		return
	}
	challenge, err := h.service.BeginDraftOTP(r.Context(), chi.URLParam(r, "id"), r.Header.Get(draftTokenHeader), input.Mobile, h.ip(r), key)
	if err != nil {
		identityError(w, err)
		return
	}
	respondIdentity(w, http.StatusAccepted, challenge)
}

func (h identityHTTP) completeDraft(w http.ResponseWriter, r *http.Request) {
	key := identityKey(w, r)
	var input struct {
		otpInput
		Mobile    string
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
	}
	if key == "" || !readIdentityJSON(w, r, &input) {
		return
	}
	login, err := h.service.CompleteDraft(r.Context(), chi.URLParam(r, "id"), r.Header.Get(draftTokenHeader),
		input.ID, input.Code, input.Mobile, input.FirstName, input.LastName, key)
	h.sendPatientLogin(w, login, err)
}
