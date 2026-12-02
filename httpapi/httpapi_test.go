package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/andrebires/feedback-kit"
	"github.com/andrebires/feedback-kit/httpapi"
)

var t0 = time.Date(2026, 10, 19, 14, 3, 0, 0, time.UTC)

// fake is an in-memory store for both handlers.
type fake struct {
	reports []feedback.Report
	shots   map[string][]byte
	err     error // returned by every call when set
	saveErr error
}

func (f *fake) Save(_ context.Context, r feedback.Report, now time.Time) (feedback.Report, error) {
	if f.saveErr != nil {
		return feedback.Report{}, f.saveErr
	}
	r.ID = fmt.Sprintf("%02x7f9c1e-5b3d-4e8f-9a01-23456789abcd", 0x2a+len(f.reports))
	r.Status, r.CreatedAt = feedback.StatusOpen, now
	f.reports = append(f.reports, r)
	return r, nil
}

func (f *fake) find(id string) (int, bool) {
	for i, r := range f.reports {
		if strings.EqualFold(r.ID, id) || strings.EqualFold(r.Ref(), id) {
			return i, true
		}
	}
	return 0, false
}

func (f *fake) Get(_ context.Context, id string) (feedback.Report, error) {
	if f.err != nil {
		return feedback.Report{}, f.err
	}
	if i, ok := f.find(id); ok {
		return f.reports[i], nil
	}
	return feedback.Report{}, feedback.ErrNotFound
}

func (f *fake) PutScreenshot(_ context.Context, id string, data []byte, contentType string) error {
	if f.err != nil {
		return f.err
	}
	i, ok := f.find(id)
	if !ok {
		return feedback.ErrNotFound
	}
	if contentType != "image/png" {
		return feedback.ErrNotAnImage
	}
	if f.shots == nil {
		f.shots = map[string][]byte{}
	}
	f.shots[id] = data
	f.reports[i].ScreenshotType = contentType
	return nil
}

func (f *fake) List(_ context.Context, o feedback.ListOptions) ([]feedback.Report, error) {
	if f.err != nil {
		return nil, f.err
	}
	var out []feedback.Report
	for _, r := range f.reports {
		if (o.Status == "" || r.Status == o.Status) && (o.Account == "" || r.Scope.Account == o.Account) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fake) Counts(_ context.Context, account string) (map[feedback.Status]int, error) {
	out := map[feedback.Status]int{}
	for _, r := range f.reports {
		if account == "" || r.Scope.Account == account {
			out[r.Status]++
		}
	}
	return out, nil
}

func (f *fake) Resolve(_ context.Context, id string, resolved bool, now time.Time) (feedback.Report, error) {
	i, ok := f.find(id)
	if !ok {
		return feedback.Report{}, feedback.ErrNotFound
	}
	r := &f.reports[i]
	r.Status, r.ResolvedAt = feedback.StatusOpen, time.Time{}
	if resolved {
		r.Status, r.ResolvedAt = feedback.StatusResolved, now
	}
	return *r, nil
}

func (f *fake) Screenshot(_ context.Context, id string) ([]byte, string, error) {
	if data, ok := f.shots[id]; ok {
		return data, "image/png", nil
	}
	return nil, "", feedback.ErrNotFound
}

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func ana(*http.Request) (feedback.Author, bool) {
	return feedback.Author{Email: "Ana@Example.com", Name: "Ana"}, true
}

func do(h http.Handler, method, path, body string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func errorCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var e struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &e); err != nil {
		t.Fatalf("body %q: %v", w.Body, err)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q", w.Header().Get("Cache-Control"))
	}
	return e.Error
}

func pngBytes(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 4, 3))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSend(t *testing.T) {
	st := &fake{}
	var enriched httpapi.Input
	var saved []feedback.Report
	h := &httpapi.Handler{Store: st, Identify: ana, Now: func() time.Time { return t0 }, Log: quiet,
		Enrich: func(_ context.Context, _ *http.Request, a feedback.Author, rep *feedback.Report, in httpapi.Input) error {
			enriched = in
			rep.Scope = feedback.Scope{Account: "acme", Labels: map[string]string{"workspace": in.Hints["workspace"]}}
			rep.Context.Conversation = &feedback.Conversation{ID: in.ConversationID, PointedAt: in.PointedMessageID,
				Messages: []feedback.Message{{ID: "m1", Text: "from the product"}}}
			return nil
		},
		OnSaved: func(ctx context.Context, rep feedback.Report) {
			if ctx.Err() != nil {
				t.Error("OnSaved context is cancelled")
			}
			saved = append(saved, rep)
		}}
	body := `{"kind":"bug","message":" It spins. ","scope":{"workspace":"w1"},"conversationId":"c1","pointedMessageId":"m1",
		"context":{"route":"/inbox","errors":[],"requests":[],"conversation":{"id":"forged","messages":[{"id":"x","text":"forged"}]}}}`
	w := do(h, "POST", "/", body)
	if w.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	var out map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out["id"] != st.reports[0].ID || out["ref"] != st.reports[0].Ref() {
		t.Fatalf("body %s", w.Body)
	}
	got := st.reports[0]
	if got.Author.Email != "Ana@Example.com" || got.Scope.Account != "acme" || got.Context.Route != "/inbox" || got.CreatedAt != t0 {
		t.Errorf("saved %+v", got)
	}
	if c := got.Context.Conversation; c == nil || c.ID != "c1" || len(c.Messages) != 1 || c.Messages[0].Text != "from the product" {
		t.Errorf("the client's conversation was not replaced: %+v", c)
	}
	if enriched.ConversationID != "c1" || enriched.PointedMessageID != "m1" || enriched.Hints["workspace"] != "w1" || enriched.Kind != feedback.KindBug {
		t.Errorf("Enrich got %+v", enriched)
	}
	if len(saved) != 1 || saved[0].ID != got.ID {
		t.Errorf("OnSaved got %v", saved)
	}
	if w.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q", w.Header().Get("Content-Type"))
	}
	// Without Enrich the client's conversation is dropped.
	plain := &httpapi.Handler{Store: st, Identify: ana, Log: quiet}
	if w := do(plain, "POST", "/", body); w.Code != http.StatusCreated {
		t.Fatalf("plain: status %d: %s", w.Code, w.Body)
	}
	if c := st.reports[1].Context.Conversation; c != nil {
		t.Errorf("plain handler kept a conversation: %+v", c)
	}
}

func TestSendErrors(t *testing.T) {
	good := `{"kind":"bug","message":"x"}`
	cases := []struct {
		name    string
		h       *httpapi.Handler
		method  string
		path    string
		body    string
		status  int
		code    string
		allowed string
	}{
		{"unauthenticated", &httpapi.Handler{Store: &fake{}, Identify: func(*http.Request) (feedback.Author, bool) { return feedback.Author{}, false }}, "POST", "/", good, 401, "unauthenticated", ""},
		{"no identify", &httpapi.Handler{Store: &fake{}}, "POST", "/", good, 401, "unauthenticated", ""},
		{"bad json", &httpapi.Handler{Store: &fake{}, Identify: ana}, "POST", "/", `{`, 400, "bad_request", ""},
		{"too large", &httpapi.Handler{Store: &fake{}, Identify: ana}, "POST", "/", `{"kind":"bug","message":"` + strings.Repeat("a", httpapi.MaxBody) + `"}`, 413, "too_large", ""},
		{"invalid", &httpapi.Handler{Store: &fake{saveErr: feedback.ErrInvalid}, Identify: ana}, "POST", "/", good, 400, "invalid", ""},
		{"store down", &httpapi.Handler{Store: &fake{saveErr: errors.New("down")}, Identify: ana, Log: quiet}, "POST", "/", good, 503, "unavailable", ""},
		{"enrich invalid", &httpapi.Handler{Store: &fake{}, Identify: ana, Enrich: func(context.Context, *http.Request, feedback.Author, *feedback.Report, httpapi.Input) error {
			return feedback.ErrInvalid
		}}, "POST", "/", good, 400, "invalid", ""},
		{"enrich down", &httpapi.Handler{Store: &fake{}, Identify: ana, Log: quiet, Enrich: func(context.Context, *http.Request, feedback.Author, *feedback.Report, httpapi.Input) error {
			return errors.New("down")
		}}, "POST", "/", good, 503, "unavailable", ""},
		{"method", &httpapi.Handler{Store: &fake{}, Identify: ana}, "GET", "/", "", 405, "method_not_allowed", "POST"},
		{"route", &httpapi.Handler{Store: &fake{}, Identify: ana}, "POST", "/a/b/c", good, 404, "not_found", ""},
		{"screenshot method", &httpapi.Handler{Store: &fake{}, Identify: ana}, "POST", "/x/screenshot", "", 405, "method_not_allowed", "PUT"},
	}
	for _, c := range cases {
		w := do(c.h, c.method, c.path, c.body)
		if w.Code != c.status || errorCode(t, w) != c.code || w.Header().Get("Allow") != c.allowed {
			t.Errorf("%s: %d %s (Allow %q)", c.name, w.Code, w.Body, w.Header().Get("Allow"))
		}
	}
}

func TestPutScreenshot(t *testing.T) {
	now := t0.Add(time.Minute)
	st := &fake{}
	h := &httpapi.Handler{Store: st, Identify: ana, Now: func() time.Time { return now }, Log: quiet}
	r, _ := st.Save(context.Background(), feedback.Report{Author: feedback.Author{Email: "ana@example.com"}}, t0)
	other, _ := st.Save(context.Background(), feedback.Report{Author: feedback.Author{Email: "bo@example.com"}}, t0)
	old, _ := st.Save(context.Background(), feedback.Report{Author: feedback.Author{Email: "ana@example.com"}}, t0.Add(-time.Hour))
	pic := string(pngBytes(t))

	for name, c := range map[string]struct {
		id, body string
		status   int
		code     string
	}{
		"someone else's": {other.ID, pic, 404, "not_found"},
		"too late":       {old.ID, pic, 404, "not_found"},
		"unknown":        {"00000000-0000-4000-8000-000000000000", pic, 404, "not_found"},
		"by reference":   {r.Ref(), pic, 404, "not_found"},
		"too large":      {r.ID, strings.Repeat("a", feedback.MaxScreenshot+1), 413, "too_large"},
		"not an image":   {r.ID, "<svg/>", 400, "not_an_image"},
	} {
		w := do(h, "PUT", "/"+c.id+"/screenshot", c.body)
		if w.Code != c.status || errorCode(t, w) != c.code {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	if w := do(h, "PUT", "/"+r.ID+"/screenshot", pic); w.Code != http.StatusNoContent || w.Body.Len() != 0 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if !bytes.Equal(st.shots[r.ID], []byte(pic)) {
		t.Error("screenshot not stored")
	}
	if w := do(h, "PUT", "/"+r.ID+"/screenshot", pic); w.Code != 404 {
		t.Errorf("second screenshot: %d", w.Code)
	}
	unknown := &httpapi.Handler{Store: st, Identify: func(*http.Request) (feedback.Author, bool) { return feedback.Author{}, false }}
	if w := do(unknown, "PUT", "/"+r.ID+"/screenshot", pic); w.Code != 401 || errorCode(t, w) != "unauthenticated" {
		t.Errorf("unauthenticated: %d", w.Code)
	}
	st.err = errors.New("down")
	if w := do(h, "PUT", "/"+r.ID+"/screenshot", pic); w.Code != 503 {
		t.Errorf("store down: %d", w.Code)
	}
}

func TestAdmin(t *testing.T) {
	st := &fake{}
	a := &httpapi.Admin{Store: st, Now: func() time.Time { return t0.Add(time.Hour) }, Log: quiet}
	r1, _ := st.Save(context.Background(), feedback.Report{Author: feedback.Author{Email: "ana@example.com"}, Scope: feedback.Scope{Account: "acme"}, Kind: feedback.KindBug, Message: "one"}, t0)
	r2, _ := st.Save(context.Background(), feedback.Report{Author: feedback.Author{Email: "bo@example.com"}, Scope: feedback.Scope{Account: "globex"}, Kind: feedback.KindIdea, Message: "two"}, t0)

	type list struct {
		Reports []httpapi.ReportJSON `json:"reports"`
		Counts  map[string]int       `json:"counts"`
	}
	get := func(path string) list {
		t.Helper()
		w := do(a, "GET", path, "")
		var out list
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("GET %s: %d %s", path, w.Code, w.Body)
		}
		return out
	}
	if l := get("/"); len(l.Reports) != 2 || l.Counts["open"] != 2 || l.Counts["resolved"] != 0 {
		t.Errorf("list = %+v", l)
	}
	if l := get("/?account=acme"); len(l.Reports) != 1 || l.Reports[0].ID != r1.ID || l.Reports[0].Ref != r1.Ref() || l.Counts["open"] != 1 {
		t.Errorf("list(acme) = %+v", l)
	}
	if w := do(a, "GET", "/?status=bogus", ""); w.Code != 400 || errorCode(t, w) != "bad_request" {
		t.Errorf("bogus status: %d", w.Code)
	}

	w := do(a, "PUT", "/"+r2.Ref()+"/status", `{"resolved":true}`)
	var v httpapi.ReportJSON
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil || v.Status != feedback.StatusResolved || v.ResolvedAt == nil || !v.ResolvedAt.Equal(t0.Add(time.Hour)) {
		t.Fatalf("resolve: %d %s", w.Code, w.Body)
	}
	if l := get("/"); len(l.Reports) != 1 || l.Counts["open"] != 1 || l.Counts["resolved"] != 1 {
		t.Errorf("open list after resolve = %+v", l)
	}
	if l := get("/?status=resolved"); len(l.Reports) != 1 || l.Reports[0].ID != r2.ID {
		t.Errorf("resolved list = %+v", l)
	}
	if l := get("/?status=all"); len(l.Reports) != 2 {
		t.Errorf("all list = %+v", l)
	}
	if w := do(a, "GET", "/"+r1.ID, ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"resolvedAt":null`) || !strings.Contains(w.Body.String(), `"screenshot":false`) {
		t.Errorf("get: %d %s", w.Code, w.Body)
	}
	for _, c := range []struct{ method, path, body string }{
		{"GET", "/nope", ""}, {"PUT", "/nope/status", `{"resolved":true}`}, {"GET", "/nope/screenshot", ""}, {"GET", "/" + r1.ID + "/screenshot", ""}} {
		if w := do(a, c.method, c.path, c.body); w.Code != 404 || errorCode(t, w) != "not_found" {
			t.Errorf("%s %s: %d", c.method, c.path, w.Code)
		}
	}
	if w := do(a, "PUT", "/"+r1.ID+"/status", `x`); w.Code != 400 {
		t.Errorf("bad body: %d", w.Code)
	}
	if w := do(a, "POST", "/", ""); w.Code != 405 || w.Header().Get("Allow") != "GET" {
		t.Errorf("POST /: %d", w.Code)
	}
	if w := do(a, "GET", "/a/b/c", ""); w.Code != 404 {
		t.Errorf("deep route: %d", w.Code)
	}

	if err := st.PutScreenshot(context.Background(), r1.ID, pngBytes(t), "image/png"); err != nil {
		t.Fatal(err)
	}
	w = do(a, "GET", "/"+r1.ID+"/screenshot", "")
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || w.Header().Get("X-Content-Type-Options") != "nosniff" ||
		w.Header().Get("Content-Security-Policy") != "default-src 'none'; sandbox" || !bytes.Equal(w.Body.Bytes(), pngBytes(t)) {
		t.Errorf("screenshot: %d %v", w.Code, w.Header())
	}
	st.err = errors.New("down")
	for _, c := range []struct{ method, path, body string }{
		{"GET", "/", ""}, {"GET", "/" + r1.ID, ""}, {"PUT", "/" + r1.ID + "/status", `{"resolved":true}`}, {"GET", "/" + r1.ID + "/screenshot", ""}} {
		if w := do(a, c.method, c.path, c.body); w.Code != 503 || errorCode(t, w) != "unavailable" {
			t.Errorf("store down %s %s: %d", c.method, c.path, w.Code)
		}
	}
}

func TestMount(t *testing.T) {
	st := &fake{}
	mux := http.NewServeMux()
	h := http.StripPrefix("/api/feedback", &httpapi.Handler{Store: st, Identify: ana, Log: quiet})
	mux.Handle("/api/feedback", h)
	mux.Handle("/api/feedback/", h)
	for _, path := range []string{"/api/feedback", "/api/feedback/"} {
		if w := do(mux, "POST", path, `{"kind":"idea","message":"hi"}`); w.Code != 201 {
			t.Errorf("mounted at %q: %d %s", path, w.Code, w.Body)
		}
	}
}
