package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/andrebires/feedback-kit"
)

// listLimit is how many Reports GET / returns at most.
const listLimit = 200

// AdminStore is what Admin needs of a *feedback.Store.
type AdminStore interface {
	Get(ctx context.Context, id string) (feedback.Report, error)
	List(ctx context.Context, o feedback.ListOptions) ([]feedback.Report, error)
	Counts(ctx context.Context, account string) (map[feedback.Status]int, error)
	Resolve(ctx context.Context, id string, resolved bool, now time.Time) (feedback.Report, error)
	Screenshot(ctx context.Context, id string) ([]byte, string, error)
}

// Admin is the team's side: it lists and reads every Report, resolves
// them and serves their screenshots. It does not authenticate anyone: the
// product only mounts it behind its own guard.
type Admin struct {
	Store AdminStore
	// Now defaults to time.Now.
	Now func() time.Time
	// Log defaults to slog.Default().
	Log *slog.Logger
}

// ReportJSON is a Report as Admin answers it.
type ReportJSON struct {
	ID         string           `json:"id"`
	Ref        string           `json:"ref"`
	Author     feedback.Author  `json:"author"`
	Scope      feedback.Scope   `json:"scope"`
	Kind       feedback.Kind    `json:"kind"`
	Message    string           `json:"message"`
	Context    feedback.Context `json:"context"`
	Screenshot bool             `json:"screenshot"`
	Status     feedback.Status  `json:"status"`
	CreatedAt  time.Time        `json:"createdAt"`
	ResolvedAt *time.Time       `json:"resolvedAt"`
}

func view(r feedback.Report) ReportJSON {
	v := ReportJSON{ID: r.ID, Ref: r.Ref(), Author: r.Author, Scope: r.Scope, Kind: r.Kind, Message: r.Message, Context: r.Context,
		Screenshot: r.ScreenshotType != "", Status: r.Status, CreatedAt: r.CreatedAt}
	if !r.ResolvedAt.IsZero() {
		at := r.ResolvedAt
		v.ResolvedAt = &at
	}
	return v
}

func (a *Admin) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func (a *Admin) log() *slog.Logger {
	if a.Log != nil {
		return a.Log
	}
	return slog.Default()
}

// ServeHTTP routes the request:
//
//	GET /?status=open|resolved|all&account=   {reports, counts}
//	GET /{id}                                 a Report, by id or reference
//	PUT /{id}/status                          {resolved}: a Report
//	GET /{id}/screenshot                      the image
func (a *Admin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	parts := segments(r.URL.Path)
	switch {
	case len(parts) == 0:
		if allow(w, r, http.MethodGet) {
			a.list(w, r)
		}
	case len(parts) == 1:
		if allow(w, r, http.MethodGet) {
			rep, err := a.Store.Get(r.Context(), parts[0])
			a.writeReport(w, rep, err)
		}
	case len(parts) == 2 && parts[1] == "status":
		if allow(w, r, http.MethodPut) {
			a.resolve(w, r, parts[0])
		}
	case len(parts) == 2 && parts[1] == "screenshot":
		if allow(w, r, http.MethodGet) {
			a.screenshot(w, r, parts[0])
		}
	default:
		fail(w, http.StatusNotFound, "not_found")
	}
}

func (a *Admin) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	opts := feedback.ListOptions{Account: q.Get("account"), Limit: listLimit}
	switch status := feedback.Status(q.Get("status")); status {
	case "":
		opts.Status = feedback.StatusOpen
	case "all":
	case feedback.StatusOpen, feedback.StatusResolved:
		opts.Status = status
	default:
		fail(w, http.StatusBadRequest, "bad_request")
		return
	}
	reports, err := a.Store.List(r.Context(), opts)
	if err != nil {
		a.log().Error("listing feedback", "err", err)
		fail(w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	counts, err := a.Store.Counts(r.Context(), opts.Account)
	if err != nil {
		a.log().Error("counting feedback", "err", err)
		fail(w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	views := make([]ReportJSON, len(reports))
	for i, rep := range reports {
		views[i] = view(rep)
	}
	writeJSON(w, http.StatusOK, map[string]any{"reports": views,
		"counts": map[string]int{"open": counts[feedback.StatusOpen], "resolved": counts[feedback.StatusResolved]}})
}

func (a *Admin) resolve(w http.ResponseWriter, r *http.Request, id string) {
	var in struct {
		Resolved bool `json:"resolved"`
	}
	if !readJSON(w, r, 4<<10, &in) {
		return
	}
	// Resolve takes an id; a reference is found first.
	rep, err := a.Store.Get(r.Context(), id)
	if err == nil {
		rep, err = a.Store.Resolve(r.Context(), rep.ID, in.Resolved, a.now())
	}
	a.writeReport(w, rep, err)
}

func (a *Admin) writeReport(w http.ResponseWriter, rep feedback.Report, err error) {
	switch {
	case errors.Is(err, feedback.ErrNotFound):
		fail(w, http.StatusNotFound, "not_found")
	case err != nil:
		a.log().Error("reading feedback", "err", err)
		fail(w, http.StatusServiceUnavailable, "unavailable")
	default:
		writeJSON(w, http.StatusOK, view(rep))
	}
}

// screenshot serves the image's bytes, which are never run as a page.
func (a *Admin) screenshot(w http.ResponseWriter, r *http.Request, id string) {
	rep, err := a.Store.Get(r.Context(), id)
	var data []byte
	var contentType string
	if err == nil {
		data, contentType, err = a.Store.Screenshot(r.Context(), rep.ID)
	}
	switch {
	case errors.Is(err, feedback.ErrNotFound):
		fail(w, http.StatusNotFound, "not_found")
		return
	case err != nil:
		a.log().Error("reading feedback screenshot", "err", err)
		fail(w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	h := w.Header()
	h.Set("Content-Type", contentType)
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	_, _ = w.Write(data)
}
