// Package httpapi serves feedback over HTTP: the Handler people send
// Reports to, and the Admin handler the product's own team reads them from.
// Neither does authentication: the product identifies the person (Handler)
// or guards the route (Admin), and mounts them under a prefix with
// http.StripPrefix.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/andrebires/feedback-kit"
)

// Limits.
const (
	// MaxBody is the largest JSON body a Report is sent in: a message and
	// a Context at its limits fit with room.
	MaxBody = 512 << 10
	// ScreenshotWithin is how long after sending a Report its author may
	// add its screenshot.
	ScreenshotWithin = 10 * time.Minute
	// maxHints and maxHint bound the Scope hints the client sends.
	maxHints = 20
	maxHint  = 500
)

// Store is what Handler needs of a *feedback.Store.
type Store interface {
	Save(ctx context.Context, r feedback.Report, now time.Time) (feedback.Report, error)
	Get(ctx context.Context, id string) (feedback.Report, error)
	PutScreenshot(ctx context.Context, id string, data []byte, contentType string) error
}

// Input is what the client sent besides the Context, for Enrich to check.
// None of it is trusted: Enrich keeps only what its author may see.
type Input struct {
	Kind    feedback.Kind
	Message string
	// ConversationID and PointedMessageID name the conversation the person
	// was reading and the message they pointed at, if any.
	ConversationID   string
	PointedMessageID string
	// Hints are the client's guesses at the Scope, such as the workspace or
	// project the page was in: at most 20, with values cut to 500 characters.
	Hints map[string]string
}

// Handler receives Reports: POST / sends one, PUT /{id}/screenshot adds the
// screenshot of one just sent. Its fields are read on every request and
// must not change while it serves.
type Handler struct {
	// Store keeps the Reports.
	Store Store
	// Identify returns who is signed in on the request; false answers 401.
	Identify func(r *http.Request) (feedback.Author, bool)
	// Enrich, if set, runs before a Report is saved. It sets rep.Scope and
	// rep.Context.Conversation from what author may see, using the client's
	// in: the conversation text comes from the product, never from the
	// browser. Returning an error wrapping feedback.ErrInvalid answers 400;
	// any other error answers 503. The error is logged, so it must not
	// carry what the person wrote.
	Enrich func(ctx context.Context, r *http.Request, author feedback.Author, rep *feedback.Report, in Input) error
	// OnSaved, if set, is called after a Report is saved, on the request's
	// goroutine and with a context that outlives the request: such as to
	// tell the team by e-mail. Do slow work in a goroutine.
	OnSaved func(ctx context.Context, rep feedback.Report)
	// Now defaults to time.Now.
	Now func() time.Time
	// Log defaults to slog.Default(). It never receives messages or bodies.
	Log *slog.Logger
}

// sendJSON is the body of POST /.
type sendJSON struct {
	Kind             feedback.Kind     `json:"kind"`
	Message          string            `json:"message"`
	Scope            map[string]string `json:"scope"`
	ConversationID   string            `json:"conversationId"`
	PointedMessageID string            `json:"pointedMessageId"`
	Context          feedback.Context  `json:"context"`
}

// identify is Identify, or nobody when it is not set.
func (h *Handler) identify(r *http.Request) (feedback.Author, bool) {
	if h.Identify == nil {
		return feedback.Author{}, false
	}
	return h.Identify(r)
}

func (h *Handler) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

func (h *Handler) log() *slog.Logger {
	if h.Log != nil {
		return h.Log
	}
	return slog.Default()
}

// ServeHTTP routes the request.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	parts := segments(r.URL.Path)
	switch {
	case len(parts) == 0:
		if !allow(w, r, http.MethodPost) {
			return
		}
		h.send(w, r)
	case len(parts) == 2 && parts[1] == "screenshot":
		if !allow(w, r, http.MethodPut) {
			return
		}
		h.putScreenshot(w, r, parts[0])
	default:
		fail(w, http.StatusNotFound, "not_found")
	}
}

// send is POST /: a new Report from the person signed in.
func (h *Handler) send(w http.ResponseWriter, r *http.Request) {
	author, ok := h.identify(r)
	if !ok {
		fail(w, http.StatusUnauthorized, "unauthenticated")
		return
	}
	var in sendJSON
	if !readJSON(w, r, MaxBody, &in) {
		return
	}
	// The conversation is the product's to copy, never the browser's.
	in.Context.Conversation = nil
	rep := feedback.Report{Author: author, Kind: in.Kind, Message: in.Message, Context: in.Context}
	if h.Enrich != nil {
		err := h.Enrich(r.Context(), r, author, &rep, Input{Kind: in.Kind, Message: in.Message, ConversationID: in.ConversationID,
			PointedMessageID: in.PointedMessageID, Hints: hints(in.Scope)})
		if errors.Is(err, feedback.ErrInvalid) {
			fail(w, http.StatusBadRequest, "invalid")
			return
		}
		if err != nil {
			h.log().Error("enriching feedback", "err", err)
			fail(w, http.StatusServiceUnavailable, "unavailable")
			return
		}
	}
	saved, err := h.Store.Save(r.Context(), rep, h.now())
	if errors.Is(err, feedback.ErrInvalid) {
		fail(w, http.StatusBadRequest, "invalid")
		return
	}
	if err != nil {
		h.log().Error("saving feedback", "err", err)
		fail(w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	if h.OnSaved != nil {
		h.OnSaved(context.WithoutCancel(r.Context()), saved)
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": saved.ID, "ref": saved.Ref()})
}

// putScreenshot is PUT /{id}/screenshot: the raw image of a Report its
// author just sent. Anyone else's Report, one sent too long ago, or one
// that has a screenshot, is not found.
func (h *Handler) putScreenshot(w http.ResponseWriter, r *http.Request, id string) {
	author, ok := h.identify(r)
	if !ok {
		fail(w, http.StatusUnauthorized, "unauthenticated")
		return
	}
	rep, err := h.Store.Get(r.Context(), id)
	if errors.Is(err, feedback.ErrNotFound) || (err == nil && (rep.ID != strings.ToLower(id) ||
		!strings.EqualFold(rep.Author.Email, strings.TrimSpace(author.Email)) || h.now().Sub(rep.CreatedAt) > ScreenshotWithin || rep.ScreenshotType != "")) {
		fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		h.log().Error("reading feedback", "err", err)
		fail(w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, feedback.MaxScreenshot+1))
	if err != nil {
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	if len(data) > feedback.MaxScreenshot {
		fail(w, http.StatusRequestEntityTooLarge, "too_large")
		return
	}
	err = h.Store.PutScreenshot(r.Context(), rep.ID, data, http.DetectContentType(data))
	switch {
	case errors.Is(err, feedback.ErrNotAnImage):
		fail(w, http.StatusBadRequest, "not_an_image")
	case errors.Is(err, feedback.ErrNotFound):
		fail(w, http.StatusNotFound, "not_found")
	case err != nil:
		h.log().Error("storing feedback screenshot", "err", err)
		fail(w, http.StatusServiceUnavailable, "unavailable")
	default:
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
	}
}

// hints caps the client's Scope hints.
func hints(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, min(len(in), maxHints))
	for k, v := range in {
		if len(out) == maxHints {
			break
		}
		out[truncate(k, 40)] = truncate(v, maxHint)
	}
	return out
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// segments splits a path relative to the mount: "/" and "" have none.
func segments(path string) []string {
	path = strings.Trim(path, "/")
	if path == "" {
		return nil
	}
	return strings.Split(path, "/")
}

// allow answers 405 unless the request's method is method.
func allow(w http.ResponseWriter, r *http.Request, method string) bool {
	if r.Method == method {
		return true
	}
	w.Header().Set("Allow", method)
	fail(w, http.StatusMethodNotAllowed, "method_not_allowed")
	return false
}

// readJSON decodes the request's body, which is at most max bytes, into v.
func readJSON(w http.ResponseWriter, r *http.Request, max int64, v any) bool {
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, max)).Decode(v)
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		fail(w, http.StatusRequestEntityTooLarge, "too_large")
	case err != nil:
		fail(w, http.StatusBadRequest, "bad_request")
	default:
		return true
	}
	return false
}

// fail answers {"error": code}.
func fail(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
