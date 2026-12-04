package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"bita.invalid/clinic/api/internal/chat"
	"bita.invalid/clinic/api/internal/identity"
	"bita.invalid/clinic/api/internal/media"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/go-chi/chi/v5"
)

func chatSession(r *http.Request, realm string) string {
	if realm == "staff" {
		return identityCookie(r, staffCookie)
	}
	return identityCookie(r, patientCookie)
}

func (h identityHTTP) liveChatRoutes(r chi.Router, realm string) {
	r.Get("/conversations/{id}/messages", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		before, beforeErr := optionalSeq(query.Get("before_seq"))
		after, afterErr := optionalSeq(query.Get("after_seq"))
		if beforeErr != nil || afterErr != nil {
			identityError(w, identity.ErrInvalid)
			return
		}
		result, err := h.chat.ListMessages(r.Context(), realm, chatSession(r, realm), chi.URLParam(r, "id"), before, after)
		if err != nil {
			identityError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, result)
	})
	r.Post("/conversations/{id}/messages", func(w http.ResponseWriter, r *http.Request) {
		session := chatSession(r, realm)
		if !identity.ValidToken(session) {
			identityError(w, identity.ErrUnauthenticated)
			return
		}
		if !h.authorizeCSRF(w, r, realm, session) {
			return
		}
		key := identityKey(w, r)
		var input chat.MessageInput
		if key == "" || !readIdentityJSON(w, r, &input) {
			return
		}
		if key != input.ClientID {
			identityError(w, identity.ErrInvalid)
			return
		}
		result, err := h.chat.Send(r.Context(), realm, session, chi.URLParam(r, "id"), input)
		if err != nil {
			identityError(w, err)
			return
		}
		status := http.StatusCreated
		if result.Outcome == "redirected" {
			status = http.StatusOK
		}
		respondIdentity(w, status, result)
	})
	r.Get("/sync", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		topic := q.Get("topic")
		if topic == "" {
			topic = "inbox"
		}
		scope := chat.FeedScope{Topic: topic, ResourceID: q.Get("resource_id")}
		result, err := h.chat.Sync(r.Context(), realm, chatSession(r, realm), scope, q.Get("cursor"))
		if err != nil {
			identityError(w, err)
			return
		}
		respondIdentity(w, http.StatusOK, result)
	})
	r.Get("/ws", h.chatSocket(realm))
	if realm == "patient" {
		r.Put("/conversations/{id}/read", func(w http.ResponseWriter, r *http.Request) {
			session := chatSession(r, realm)
			if !identity.ValidToken(session) {
				identityError(w, identity.ErrUnauthenticated)
				return
			}
			var input readCommand
			if !h.authorizeCSRF(w, r, realm, session) || !readIdentityJSON(w, r, &input) {
				return
			}
			result, err := h.chat.ReadForPatient(r.Context(), session, chi.URLParam(r, "id"), input.ThroughSeq)
			if err != nil {
				identityError(w, err)
				return
			}
			respondIdentity(w, http.StatusOK, result)
		})
	}
}

func optionalSeq(value string) (int64, error) {
	if value == "" {
		return 0, nil
	}
	return strconv.ParseInt(value, 10, 64)
}

type readCommand struct {
	ThroughSeq int64 `json:"through_seq"`
}

type socketCommand struct {
	Type           string          `json:"type"`
	ID             string          `json:"command_id"`
	Topic          string          `json:"topic,omitempty"`
	ResourceID     string          `json:"resource_id,omitempty"`
	ConversationID string          `json:"conversation_id,omitempty"`
	Cursor         string          `json:"cursor,omitempty"`
	Data           json.RawMessage `json:"data,omitempty"`
}

type socketAck struct {
	Type  string `json:"type"`
	ID    string `json:"command_id"`
	Data  any    `json:"data,omitempty"`
	Error string `json:"error,omitempty"`
}

func decodeFrame(data []byte, target any) bool {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target) == nil && decoder.Decode(new(any)) == io.EOF
}

func (h identityHTTP) chatSocket(realm string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// realmOrigin rejects mismatched origins including the scheme and host.
		if r.Header.Get("Origin") == "" {
			respondProblem(w, http.StatusForbidden, "csrf_failed")
			return
		}
		session := chatSession(r, realm)
		if err := h.chat.OpenFeed(r.Context(), realm, session); err != nil {
			identityError(w, err)
			return
		}
		socket, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer socket.CloseNow()
		socket.SetReadLimit(16 << 10)
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()

		commands := make(chan socketCommand, 8)
		go readSocket(ctx, cancel, socket, commands)

		update := time.NewTicker(750 * time.Millisecond)
		defer update.Stop()
		heartbeat := time.NewTicker(20 * time.Second)
		defer heartbeat.Stop()
		var scope chat.FeedScope
		var cursor string
		for {
			select {
			case <-ctx.Done():
				return
			case command := <-commands:
				if command.Type == "subscribe" {
					subscription := chat.FeedScope{Topic: command.Topic, ResourceID: command.ResourceID}
					page, err := h.chat.Sync(ctx, realm, session, subscription, command.Cursor)
					ack := socketAck{Type: "ack", ID: command.ID, Error: socketError(err)}
					if err == nil {
						scope, cursor = subscription, page.Cursor
						if command.Cursor != "" {
							cursor = command.Cursor
						}
						ack.Data = map[string]string{"cursor": cursor, "watermark": page.Watermark}
					}
					if writeSocket(ctx, socket, ack) != nil {
						return
					}
					continue
				}
				ack := h.chatCommand(ctx, realm, session, scope, command)
				if writeSocket(ctx, socket, ack) != nil {
					return
				}
			case <-update.C:
				if scope.Topic == "" {
					continue
				}
				page, err := h.chat.Sync(ctx, realm, session, scope, cursor)
				if err != nil {
					_ = socket.Close(websocket.StatusPolicyViolation, socketError(err))
					return
				}
				for _, event := range page.Items {
					if writeSocket(ctx, socket, event) != nil {
						return
					}
				}
				cursor = page.Cursor
			case <-heartbeat.C:
				if scope.Topic == "" {
					return
				}
				ping, cancelPing := context.WithTimeout(ctx, 5*time.Second)
				err := socket.Ping(ping)
				cancelPing()
				if err != nil {
					return
				}
			}
		}
	}
}

func readSocket(ctx context.Context, cancel context.CancelFunc, socket *websocket.Conn, out chan<- socketCommand) {
	defer cancel()
	window := time.Now()
	count := 0
	for {
		kind, data, err := socket.Read(ctx)
		if err != nil {
			return
		}
		if time.Since(window) >= time.Second {
			window, count = time.Now(), 0
		}
		count++
		var command socketCommand
		if count > 12 || kind != websocket.MessageText || !decodeFrame(data, &command) || !identity.ValidID(command.ID) {
			_ = socket.Close(websocket.StatusPolicyViolation, "invalid_command")
			return
		}
		select {
		case out <- command:
		case <-ctx.Done():
			return
		}
	}
}

func writeSocket(ctx context.Context, socket *websocket.Conn, payload any) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return wsjson.Write(ctx, socket, payload)
}

func (h identityHTTP) chatCommand(ctx context.Context, realm, session string, scope chat.FeedScope, command socketCommand) socketAck {
	ack := socketAck{Type: "ack", ID: command.ID}
	if scope.Topic != "conversation" || scope.ResourceID != command.ConversationID {
		ack.Error = "forbidden"
		return ack
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var err error
	switch command.Type {
	case "message.send":
		var input chat.MessageInput
		if !decodeFrame(command.Data, &input) {
			err = identity.ErrInvalid
		} else {
			ack.Data, err = h.chat.Send(ctx, realm, session, command.ConversationID, input)
		}
	case "conversation.read":
		var input readCommand
		if !decodeFrame(command.Data, &input) {
			err = identity.ErrInvalid
		} else if realm == "staff" {
			ack.Data, err = h.chat.ReadForStaff(ctx, session, command.ConversationID, input.ThroughSeq)
		} else {
			ack.Data, err = h.chat.ReadForPatient(ctx, session, command.ConversationID, input.ThroughSeq)
		}
	default:
		err = identity.ErrInvalid
	}
	if err != nil {
		ack.Data = nil
		ack.Error = socketError(err)
	}
	return ack
}

func socketError(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, identity.ErrInvalid), errors.Is(err, identity.ErrUnauthenticated),
		errors.Is(err, identity.ErrForbidden), errors.Is(err, identity.ErrNotFound),
		errors.Is(err, identity.ErrAccountBlocked), errors.Is(err, identity.ErrConflict),
		errors.Is(err, chat.ErrConversationClosed), errors.Is(err, chat.ErrCursorExpired), errors.Is(err, media.ErrNotReady):
		return err.Error()
	default:
		return "upstream_unavailable"
	}
}
