// Package cli is the command line over a feedback Store: list Reports,
// export one as a folder a coding agent reads, and resolve or reopen it.
// The product's own binary calls Run from a `feedback` subcommand, after
// opening the Store with its own settings.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/andrebires/feedback-kit"
)

// ErrUsage means the arguments were wrong; Run has printed the usage.
var ErrUsage = errors.New("usage")

// CLIStore is what Run needs of a *feedback.Store.
type CLIStore interface {
	Get(ctx context.Context, id string) (feedback.Report, error)
	List(ctx context.Context, o feedback.ListOptions) ([]feedback.Report, error)
	Resolve(ctx context.Context, id string, resolved bool, now time.Time) (feedback.Report, error)
	Screenshot(ctx context.Context, id string) ([]byte, string, error)
}

// ExportArgs are the options of `export` the product's Exporter reads.
type ExportArgs struct {
	// Include is the value of -include: free text the product defines, such
	// as "pointed" or "all" for how much of a conversation to export.
	Include string
}

// Options configure Run.
type Options struct {
	// Program names the command in the usage text, such as "app feedback".
	// It defaults to "feedback".
	Program string
	// Exporter, if set, adds to an export: it may write more files into dir
	// (the Report's folder), and returns notes that end feedback.md under
	// "Notes". Notes are written as given: Markdown lines the product
	// controls, never what the person wrote.
	Exporter func(ctx context.Context, r feedback.Report, dir string, args ExportArgs) (notes []string, err error)
	// Now defaults to time.Now.
	Now func() time.Time
}

func usage(program string) string {
	return fmt.Sprintf(`usage: %[1]s <command>

commands:
  list [-status open|resolved|all] [-account NAME]
                                   the latest Reports (open ones by default)
  export <FB-XXXXXX|id> [dir] [-include TEXT]
                                   write feedback-<id>/ in dir (default .):
                                   feedback.md, context.json and the
                                   screenshot, for a coding agent to read
  resolve <FB-XXXXXX|id>           mark it resolved
  reopen <FB-XXXXXX|id>            mark it open again
`, program)
}

// Run runs the command args names (list, export, resolve or reopen) on
// store, writing to out. A command that is unknown or has wrong arguments
// prints the usage and returns an error wrapping ErrUsage; help prints it
// and returns nil.
func Run(ctx context.Context, store CLIStore, args []string, out io.Writer, opts Options) error {
	if opts.Program == "" {
		opts.Program = "feedback"
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	fail := func(err error) error {
		fmt.Fprint(out, usage(opts.Program))
		return err
	}
	if len(args) == 0 {
		return fail(ErrUsage)
	}
	cmd := args[0]
	switch cmd {
	case "help", "-h", "--help":
		fmt.Fprint(out, usage(opts.Program))
		return nil
	case "list", "export", "resolve", "reopen":
	default:
		return fail(fmt.Errorf("%w: unknown command %q", ErrUsage, cmd))
	}
	flags := flag.NewFlagSet(cmd, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	status := flags.String("status", "open", "open, resolved or all")
	account := flags.String("account", "", "")
	include := flags.String("include", "", "")
	rest, err := parse(flags, args[1:])
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(out, usage(opts.Program))
		return nil
	}
	if err != nil {
		return fail(fmt.Errorf("%w: %w", ErrUsage, err))
	}
	if (cmd == "list" && len(rest) != 0) || (cmd == "export" && (len(rest) < 1 || len(rest) > 2)) ||
		((cmd == "resolve" || cmd == "reopen") && len(rest) != 1) {
		return fail(fmt.Errorf("%w: wrong arguments for %s", ErrUsage, cmd))
	}
	switch cmd {
	case "list":
		return list(ctx, store, out, *status, *account)
	case "export":
		dir := "."
		if len(rest) == 2 {
			dir = rest[1]
		}
		return export(ctx, store, out, rest[0], dir, ExportArgs{Include: *include}, opts)
	default:
		return resolve(ctx, store, out, rest[0], cmd == "resolve", opts.Now())
	}
}

// parse reads flags that may come before, between or after the positional
// arguments, which flag.Parse alone does not.
func parse(flags *flag.FlagSet, args []string) ([]string, error) {
	var rest []string
	for {
		if err := flags.Parse(args); err != nil {
			return nil, err
		}
		args = flags.Args()
		if len(args) == 0 {
			return rest, nil
		}
		rest = append(rest, args[0])
		args = args[1:]
	}
}

func list(ctx context.Context, store CLIStore, out io.Writer, status, account string) error {
	o := feedback.ListOptions{Account: account, Limit: 100}
	switch status {
	case "open", "resolved":
		o.Status = feedback.Status(status)
	case "all":
	default:
		return fmt.Errorf("%w: -status is open, resolved or all", ErrUsage)
	}
	reports, err := store.List(ctx, o)
	if err != nil {
		return fmt.Errorf("listing feedback: %w", err)
	}
	if len(reports) == 0 {
		fmt.Fprintln(out, "no feedback")
		return nil
	}
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "REF\tSENT\tKIND\tSTATUS\tACCOUNT\tAUTHOR\tROUTE\tMESSAGE")
	for _, r := range reports {
		line, _, _ := strings.Cut(r.Message, "\n")
		if runes := []rune(line); len(runes) > 60 {
			line = string(runes[:60]) + "…"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", r.Ref(), r.CreatedAt.UTC().Format("2006-01-02 15:04"), r.Kind, r.Status,
			dash(r.Scope.Account), r.Author.Email, dash(r.Context.Route), line)
	}
	return tw.Flush()
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// screenshotFiles are the names a screenshot may have been exported as.
var screenshotFiles = map[string]string{"image/png": "screenshot.png", "image/jpeg": "screenshot.jpg"}

// export writes the Report's folder into dir/feedback-<id>: named by the
// whole id, since two Reports may share a reference. Exporting again
// replaces what the folder holds, including a screenshot the Report no
// longer has.
func export(ctx context.Context, store CLIStore, out io.Writer, id, dir string, args ExportArgs, opts Options) error {
	r, err := store.Get(ctx, id)
	if errors.Is(err, feedback.ErrNotFound) {
		return fmt.Errorf("no feedback %q (an ambiguous reference needs the full id)", id)
	}
	if err != nil {
		return fmt.Errorf("reading feedback: %w", err)
	}
	into := filepath.Join(dir, "feedback-"+r.ID)
	if err := os.MkdirAll(into, 0o755); err != nil {
		return fmt.Errorf("exporting feedback: %w", err)
	}
	for _, old := range screenshotFiles {
		if err := os.Remove(filepath.Join(into, old)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("exporting feedback: %w", err)
		}
	}
	shot := ""
	if r.ScreenshotType != "" {
		data, contentType, err := store.Screenshot(ctx, r.ID)
		switch {
		case errors.Is(err, feedback.ErrNotFound):
			fmt.Fprintln(out, "the screenshot is gone; exporting without it")
		case err != nil:
			return fmt.Errorf("reading feedback screenshot: %w", err)
		default:
			shot = screenshotFiles[contentType]
			if shot == "" {
				return fmt.Errorf("exporting feedback: unexpected screenshot type %q", contentType)
			}
			if err := os.WriteFile(filepath.Join(into, shot), data, 0o644); err != nil {
				return fmt.Errorf("exporting feedback: %w", err)
			}
		}
	}
	var notes []string
	if opts.Exporter != nil {
		if notes, err = opts.Exporter(ctx, r, into, args); err != nil {
			return fmt.Errorf("exporting feedback: %w", err)
		}
	}
	whole, err := json.MarshalIndent(struct {
		feedback.Report
		Ref        string `json:"ref"`
		Screenshot string `json:"screenshot,omitempty"`
	}{r, r.Ref(), shot}, "", "  ")
	if err != nil {
		return fmt.Errorf("exporting feedback: %w", err)
	}
	if err := os.WriteFile(filepath.Join(into, "context.json"), append(whole, '\n'), 0o644); err != nil {
		return fmt.Errorf("exporting feedback: %w", err)
	}
	md := feedback.Markdown(r, feedback.MarkdownOptions{Screenshot: shot, Notes: notes})
	if err := os.WriteFile(filepath.Join(into, "feedback.md"), []byte(md), 0o644); err != nil {
		return fmt.Errorf("exporting feedback: %w", err)
	}
	fmt.Fprintln(out, into)
	return nil
}

func resolve(ctx context.Context, store CLIStore, out io.Writer, id string, resolved bool, now time.Time) error {
	r, err := store.Get(ctx, id)
	if errors.Is(err, feedback.ErrNotFound) {
		return fmt.Errorf("no feedback %q (an ambiguous reference needs the full id)", id)
	}
	if err != nil {
		return fmt.Errorf("reading feedback: %w", err)
	}
	if r, err = store.Resolve(ctx, r.ID, resolved, now); err != nil {
		return fmt.Errorf("resolving feedback: %w", err)
	}
	fmt.Fprintf(out, "%s %s\n", r.Ref(), r.Status)
	return nil
}
