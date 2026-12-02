package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/andrebires/feedback-kit"
	"github.com/andrebires/feedback-kit/cli"
)

var t0 = time.Date(2026, 10, 19, 14, 3, 0, 0, time.UTC)

const id1 = "2a7f9c1e-5b3d-4e8f-9a01-23456789abcd"

type fake struct {
	reports []feedback.Report
	shot    []byte
	err     error
}

func (f *fake) Get(_ context.Context, id string) (feedback.Report, error) {
	if f.err != nil {
		return feedback.Report{}, f.err
	}
	for _, r := range f.reports {
		if r.ID == id || r.Ref() == strings.ToUpper(id) {
			return r, nil
		}
	}
	return feedback.Report{}, feedback.ErrNotFound
}

func (f *fake) List(_ context.Context, o feedback.ListOptions) ([]feedback.Report, error) {
	var out []feedback.Report
	for _, r := range f.reports {
		if (o.Status == "" || r.Status == o.Status) && (o.Account == "" || r.Scope.Account == o.Account) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fake) Resolve(_ context.Context, id string, resolved bool, now time.Time) (feedback.Report, error) {
	for i := range f.reports {
		if f.reports[i].ID == id {
			f.reports[i].Status = feedback.StatusOpen
			if resolved {
				f.reports[i].Status, f.reports[i].ResolvedAt = feedback.StatusResolved, now
			}
			return f.reports[i], nil
		}
	}
	return feedback.Report{}, feedback.ErrNotFound
}

func (f *fake) Screenshot(context.Context, string) ([]byte, string, error) {
	if f.shot == nil {
		return nil, "", feedback.ErrNotFound
	}
	return f.shot, "image/png", nil
}

func newFake() *fake {
	return &fake{reports: []feedback.Report{
		{ID: id1, Author: feedback.Author{Email: "ana@example.com"}, Scope: feedback.Scope{Account: "acme"}, Kind: feedback.KindBug,
			Message: "It kept spinning.\nSecond line.", Status: feedback.StatusOpen, CreatedAt: t0, ScreenshotType: "image/png",
			Context: feedback.Context{Route: "/inbox", Conversation: &feedback.Conversation{ID: "c1", PointedAt: "m1",
				Messages: []feedback.Message{{ID: "m1", Author: feedback.AuthorAgent, Name: "Helper", Text: "Shipped."}}}}},
		{ID: "9b000000-0000-4000-8000-000000000000", Author: feedback.Author{Email: "bo@example.com"}, Kind: feedback.KindIdea,
			Message: strings.Repeat("long ", 30), Status: feedback.StatusResolved, CreatedAt: t0.Add(-time.Hour), ResolvedAt: t0},
	}, shot: []byte("png-bytes")}
}

func run(t *testing.T, f *fake, opts cli.Options, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := cli.Run(context.Background(), f, args, &out, opts)
	return out.String(), err
}

func TestList(t *testing.T) {
	out, err := run(t, newFake(), cli.Options{}, "list")
	if err != nil || !strings.Contains(out, "FB-2A7F9C") || strings.Contains(out, "FB-9B0000") || !strings.Contains(out, "It kept spinning.") || strings.Contains(out, "Second line") {
		t.Errorf("list: %v\n%s", err, out)
	}
	out, _ = run(t, newFake(), cli.Options{}, "list", "-status", "all")
	if !strings.Contains(out, "FB-9B0000") || !strings.Contains(out, "…") {
		t.Errorf("list all:\n%s", out)
	}
	if out, _ := run(t, newFake(), cli.Options{}, "list", "-status=resolved", "-account", "acme"); !strings.Contains(out, "no feedback") {
		t.Errorf("list resolved acme:\n%s", out)
	}
	if _, err := run(t, newFake(), cli.Options{}, "list", "-status", "bogus"); !errors.Is(err, cli.ErrUsage) {
		t.Errorf("bogus status: %v", err)
	}
}

func TestExport(t *testing.T) {
	dir := t.TempDir()
	var gotArgs cli.ExportArgs
	var gotDir string
	opts := cli.Options{Program: "app feedback", Exporter: func(_ context.Context, r feedback.Report, d string, a cli.ExportArgs) ([]string, error) {
		gotArgs, gotDir = a, d
		return []string{"- Extra: `" + r.Ref() + "`"}, os.WriteFile(filepath.Join(d, "turns.json"), []byte("[]"), 0o644)
	}}
	// Flags may follow the positional arguments.
	out, err := run(t, newFake(), opts, "export", "fb-2a7f9c", dir, "-include", "pointed")
	into := filepath.Join(dir, "feedback-"+id1)
	if err != nil || strings.TrimSpace(out) != into || gotDir != into || gotArgs.Include != "pointed" {
		t.Fatalf("export: %v\n%s (dir %q, args %+v)", err, out, gotDir, gotArgs)
	}
	md, _ := os.ReadFile(filepath.Join(into, "feedback.md"))
	for _, want := range []string{"# Feedback FB-2A7F9C", "[screenshot.png](screenshot.png)", "▶ Pointed at", "## Notes\n\n- Extra: `FB-2A7F9C`"} {
		if !strings.Contains(string(md), want) {
			t.Errorf("feedback.md lacks %q:\n%s", want, md)
		}
	}
	var ctxJSON struct {
		feedback.Report
		Ref        string `json:"ref"`
		Screenshot string `json:"screenshot"`
	}
	raw, _ := os.ReadFile(filepath.Join(into, "context.json"))
	if err := json.Unmarshal(raw, &ctxJSON); err != nil || ctxJSON.Ref != "FB-2A7F9C" || ctxJSON.Screenshot != "screenshot.png" || ctxJSON.ID != id1 || ctxJSON.Context.Conversation == nil {
		t.Errorf("context.json: %v %s", err, raw)
	}
	if data, _ := os.ReadFile(filepath.Join(into, "screenshot.png")); string(data) != "png-bytes" {
		t.Errorf("screenshot.png = %q", data)
	}
	if _, err := os.Stat(filepath.Join(into, "turns.json")); err != nil {
		t.Errorf("exporter file: %v", err)
	}

	// Exporting again drops a screenshot the Report no longer has.
	f := newFake()
	f.reports[0].ScreenshotType = ""
	if _, err := run(t, f, cli.Options{}, "export", id1, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(into, "screenshot.png")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("stale screenshot kept: %v", err)
	}
	// A screenshot that went missing.
	f = newFake()
	f.shot = nil
	if out, err := run(t, f, cli.Options{}, "export", id1, dir); err != nil || !strings.Contains(out, "gone") {
		t.Errorf("missing screenshot: %v\n%s", err, out)
	}
	if _, err := run(t, newFake(), cli.Options{}, "export", "nope", dir); err == nil || !strings.Contains(err.Error(), "no feedback") {
		t.Errorf("unknown: %v", err)
	}
	failing := cli.Options{Exporter: func(context.Context, feedback.Report, string, cli.ExportArgs) ([]string, error) {
		return nil, errors.New("boom")
	}}
	if _, err := run(t, newFake(), failing, "export", id1, dir); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("exporter error: %v", err)
	}
}

func TestResolveReopen(t *testing.T) {
	f := newFake()
	opts := cli.Options{Now: func() time.Time { return t0 }}
	if out, err := run(t, f, opts, "resolve", "FB-2A7F9C"); err != nil || strings.TrimSpace(out) != "FB-2A7F9C resolved" || !f.reports[0].ResolvedAt.Equal(t0) {
		t.Errorf("resolve: %v %q", err, out)
	}
	if out, err := run(t, f, opts, "reopen", id1); err != nil || strings.TrimSpace(out) != "FB-2A7F9C open" {
		t.Errorf("reopen: %v %q", err, out)
	}
	if _, err := run(t, f, opts, "resolve", "nope"); err == nil {
		t.Error("resolve(nope) worked")
	}
	f.err = errors.New("down")
	if _, err := run(t, f, opts, "resolve", id1); err == nil || errors.Is(err, cli.ErrUsage) {
		t.Errorf("store down: %v", err)
	}
}

func TestUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"frobnicate"}, {"list", "extra"}, {"export"}, {"export", "a", "b", "c"}, {"resolve"}, {"list", "-nope"}} {
		out, err := run(t, newFake(), cli.Options{Program: "app feedback"}, args...)
		if !errors.Is(err, cli.ErrUsage) || !strings.Contains(out, "usage: app feedback <command>") {
			t.Errorf("%v: err = %v, out = %q", args, err, out)
		}
	}
	for _, args := range [][]string{{"help"}, {"--help"}, {"list", "-h"}} {
		if out, err := run(t, newFake(), cli.Options{}, args...); err != nil || !strings.Contains(out, "usage: feedback <command>") {
			t.Errorf("%v: err = %v, out = %q", args, err, out)
		}
	}
}
