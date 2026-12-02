package feedback_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/png"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/andrebires/feedback-kit"
	"github.com/andrebires/feedback-kit/pgtest"
)

var t0 = time.Date(2026, 10, 19, 14, 3, 0, 0, time.UTC)

// newStore opens and migrates a Store in a schema of its own.
func newStore(t *testing.T) *feedback.Store {
	t.Helper()
	s, err := feedback.Open(context.Background(), pgtest.URL(t), pgtest.Schema(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if err := s.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestOpenValidates(t *testing.T) {
	for _, schema := range []string{"Bad", "1x", "a-b", "a b", strings.Repeat("a", 46)} {
		if _, err := feedback.Open(context.Background(), "postgres://localhost/x", schema); err == nil {
			t.Errorf("Open accepted schema %q", schema)
		}
	}
	_, err := feedback.Open(context.Background(), "postgres://user:hunter2@bad host/db", "")
	if err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("Open(bad url) err = %v", err)
	}
	s, err := feedback.Open(context.Background(), "postgres://user:hunter2@localhost:1/db", "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.Schema() != feedback.DefaultSchema {
		t.Errorf("Schema = %q", s.Schema())
	}
	if err := s.Migrate(context.Background()); err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("Migrate(unreachable) err = %v", err)
	}
}

func TestMigrate(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	// Again, and from several callers at once.
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Go(func() { errs <- s.Migrate(ctx) })
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("Migrate: %v", err)
		}
	}
	// A database migrated by a newer version.
	conn, err := pgx.Connect(ctx, pgtest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `INSERT INTO `+pgx.Identifier{s.Schema(), "schema_migrations"}.Sanitize()+` (version) VALUES (999)`); err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); !errors.Is(err, feedback.ErrSchemaAhead) {
		t.Errorf("Migrate on a newer schema: err = %v", err)
	}
}

func TestSaveGetListResolve(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	long := strings.Repeat("x", 600)
	var reqs []feedback.LoggedRequest
	for i := range 40 {
		reqs = append(reqs, feedback.LoggedRequest{Method: "GET", Path: "/p", Status: 200 + i})
	}
	conv := &feedback.Conversation{ID: "conv-1", Title: "Order 42", PointedAt: "m2", Messages: []feedback.Message{
		{ID: "m1", Author: feedback.AuthorPerson, Name: "Ana", Text: "Where is my order?", At: t0},
		{ID: "m2", Author: feedback.AuthorAgent, Name: "Helper", Text: "Shipped.", At: t0, Refs: map[string]string{"turn_id": "t-9"}},
	}}
	r, err := s.Save(ctx, feedback.Report{Author: feedback.Author{Email: " Ana@Example.com ", Name: " Ana "}, Scope: feedback.Scope{Account: "acme", Labels: map[string]string{"workspace": "w1"}},
		Kind: feedback.KindBug, Message: "  The button kept spinning. ",
		Context: feedback.Context{Route: long, Requests: reqs, Errors: make([]feedback.LoggedError, 25), Element: &feedback.PickedElement{Selector: long}, Conversation: conv}}, t0)
	if err != nil {
		t.Fatal(err)
	}
	if r.Author.Email != "ana@example.com" || r.Author.Name != "Ana" || r.Message != "The button kept spinning." || r.Status != feedback.StatusOpen ||
		r.Scope.Account != "acme" || r.ID == "" || !r.CreatedAt.Equal(t0) {
		t.Fatalf("saved %+v", r)
	}
	got, err := s.Get(ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	c := got.Context
	if len([]rune(c.Route)) != 500 || len(c.Requests) != feedback.MaxRequests || c.Requests[0].Status != 210 || len(c.Errors) != feedback.MaxErrors || len(c.Element.Selector) != 500 {
		t.Errorf("context not cut: route %d, requests %d (first %d), errors %d", len(c.Route), len(c.Requests), c.Requests[0].Status, len(c.Errors))
	}
	if m, ok := c.Conversation.Pointed(); !ok || m.Text != "Shipped." || m.Refs["turn_id"] != "t-9" || got.Scope.Labels["workspace"] != "w1" {
		t.Errorf("conversation or scope lost: %+v", got)
	}
	for _, id := range []string{r.ID, strings.ToUpper(r.ID), r.Ref(), strings.ToLower(r.Ref()), r.ID[:6]} {
		got, err := s.Get(ctx, id)
		if err != nil || got.ID != r.ID {
			t.Errorf("Get(%q) = %v, %v", id, got.ID, err)
		}
	}
	for _, id := range []string{"", "FB-zzzzzz", "nope", "00000000-0000-4000-8000-000000000000", "FB-000000"} {
		if _, err := s.Get(ctx, id); !errors.Is(err, feedback.ErrNotFound) {
			t.Errorf("Get(%q) err = %v", id, err)
		}
	}
	idea, err := s.Save(ctx, feedback.Report{Author: feedback.Author{Email: "bo@example.com"}, Scope: feedback.Scope{Account: "globex"}, Kind: feedback.KindIdea, Message: "A weekly digest."}, t0.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	all, err := s.List(ctx, feedback.ListOptions{})
	if err != nil || len(all) != 2 || all[0].ID != idea.ID || all[0].Scope.Labels != nil {
		t.Fatalf("List = %v, %v", all, err)
	}
	if one, err := s.List(ctx, feedback.ListOptions{Account: "acme", Limit: 1}); err != nil || len(one) != 1 || one[0].ID != r.ID {
		t.Fatalf("List(acme) = %v, %v", one, err)
	}
	done, err := s.Resolve(ctx, r.ID, true, t0.Add(time.Hour))
	if err != nil || done.Status != feedback.StatusResolved || !done.ResolvedAt.Equal(t0.Add(time.Hour)) || done.Message != r.Message {
		t.Fatalf("Resolve = %+v, %v", done, err)
	}
	if twice, err := s.Resolve(ctx, r.ID, true, t0.Add(2*time.Hour)); err != nil || !twice.ResolvedAt.Equal(t0.Add(time.Hour)) {
		t.Errorf("resolving twice moved ResolvedAt: %+v, %v", twice, err)
	}
	open, err := s.List(ctx, feedback.ListOptions{Status: feedback.StatusOpen})
	if err != nil || len(open) != 1 || open[0].ID != idea.ID {
		t.Fatalf("open = %v, %v", open, err)
	}
	for _, c := range []struct {
		account    string
		open, done int
	}{{"", 1, 1}, {"acme", 0, 1}, {"globex", 1, 0}, {"nobody", 0, 0}} {
		counts, err := s.Counts(ctx, c.account)
		if err != nil || counts[feedback.StatusOpen] != c.open || counts[feedback.StatusResolved] != c.done {
			t.Errorf("Counts(%q) = %v, %v", c.account, counts, err)
		}
	}
	again, err := s.Resolve(ctx, r.ID, false, t0)
	if err != nil || again.Status != feedback.StatusOpen || !again.ResolvedAt.IsZero() {
		t.Fatalf("reopen = %+v, %v", again, err)
	}
	for _, id := range []string{"nope", "", "00000000-0000-4000-8000-000000000000"} {
		if _, err := s.Resolve(ctx, id, true, t0); !errors.Is(err, feedback.ErrNotFound) {
			t.Errorf("Resolve(%q) err = %v", id, err)
		}
	}
}

func TestSaveInvalid(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	ok := feedback.Report{Author: feedback.Author{Email: "a@example.com"}, Kind: feedback.KindBug, Message: "hi"}
	for name, change := range map[string]func(*feedback.Report){
		"kind":    func(r *feedback.Report) { r.Kind = "praise" },
		"empty":   func(r *feedback.Report) { r.Message = "   " },
		"long":    func(r *feedback.Report) { r.Message = strings.Repeat("é", feedback.MaxMessage+1) },
		"author":  func(r *feedback.Report) { r.Author.Email = " " },
		"address": func(r *feedback.Report) { r.Author.Email = strings.Repeat("a", 321) },
	} {
		r := ok
		change(&r)
		if _, err := s.Save(ctx, r, t0); !errors.Is(err, feedback.ErrInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	r := ok
	r.Message = strings.Repeat("é", feedback.MaxMessage)
	if _, err := s.Save(ctx, r, t0); err != nil {
		t.Errorf("a message of MaxMessage characters: %v", err)
	}
}

func TestScreenshot(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	r, err := s.Save(ctx, feedback.Report{Author: feedback.Author{Email: "a@example.com"}, Kind: feedback.KindBug, Message: "hi"}, t0)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Screenshot(ctx, r.ID); !errors.Is(err, feedback.ErrNotFound) {
		t.Fatalf("no screenshot yet: err = %v", err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 4, 3))); err != nil {
		t.Fatal(err)
	}
	pic := buf.Bytes()
	bad := map[string]struct {
		data []byte
		kind string
	}{
		"huge dimensions": {claiming(100_000, 100_000), "image/png"},
		"not decodable":   {append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 32)...), "image/png"},
		"svg":             {pic, "image/svg+xml"},
		"wrong type":      {pic, "image/jpeg"},
		"too large":       {make([]byte, feedback.MaxScreenshot+1), "image/png"},
		"empty":           {nil, "image/png"},
	}
	for name, c := range bad {
		if err := s.PutScreenshot(ctx, r.ID, c.data, c.kind); !errors.Is(err, feedback.ErrNotAnImage) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	for _, id := range []string{"00000000-0000-4000-8000-000000000000", "nope"} {
		if err := s.PutScreenshot(ctx, id, pic, "image/png"); !errors.Is(err, feedback.ErrNotFound) {
			t.Errorf("PutScreenshot(%q): err = %v", id, err)
		}
	}
	if err := s.PutScreenshot(ctx, r.ID, pic, "image/png"); err != nil {
		t.Fatal(err)
	}
	if err := s.PutScreenshot(ctx, r.ID, pic, "image/png"); err != nil {
		t.Errorf("replacing: %v", err)
	}
	data, ct, err := s.Screenshot(ctx, r.ID)
	if err != nil || ct != "image/png" || !bytes.Equal(data, pic) {
		t.Fatalf("Screenshot = %d bytes, %q, %v", len(data), ct, err)
	}
	got, err := s.Get(ctx, r.ID)
	if err != nil || got.ScreenshotType != "image/png" {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	if list, err := s.List(ctx, feedback.ListOptions{}); err != nil || list[0].ScreenshotType != "image/png" {
		t.Fatalf("List = %+v, %v", list, err)
	}
	if _, _, err := s.Screenshot(ctx, "nope"); !errors.Is(err, feedback.ErrNotFound) {
		t.Errorf("Screenshot(nope): err = %v", err)
	}
}

// claiming is the start of a PNG whose header says it is width × height
// pixels: enough for image.DecodeConfig, which is all a size check reads.
func claiming(width, height uint32) []byte {
	ihdr := binary.BigEndian.AppendUint32(nil, width)
	ihdr = binary.BigEndian.AppendUint32(ihdr, height)
	ihdr = append(ihdr, 8, 0, 0, 0, 0) // 8-bit grayscale.
	chunk := append([]byte("IHDR"), ihdr...)
	out := append([]byte("\x89PNG\r\n\x1a\n"), binary.BigEndian.AppendUint32(nil, uint32(len(ihdr)))...)
	out = append(out, chunk...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(chunk))
}
