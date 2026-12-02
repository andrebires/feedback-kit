# feedback-kit

An in-app feedback tool any web product can embed. A floating button, or an
action beside a chat message, opens a drawer where a signed-in person sends a
report: a kind (bug, usability, idea), their words, and optionally a
screenshot, an element they point at, the page's recent errors and API
requests, and the conversation they were reading with the message they pointed
at. Reports are stored in Postgres; a CLI lists and exports them as folders
for coding agents.

- **Go**: `feedback` (store, types, Markdown), `httpapi` (handlers), `cli`.
- **Web**: `@andrebires/feedback-kit`, Preact components shipped as TypeScript
  sources.

## Repository map

| Path | What |
|---|---|
| `feedback.go`, `store.go`, `markdown.go`, `migrations/` | The types, the Postgres `Store` and the Markdown export. |
| `pgtest/` | A random schema per database test. |
| [`httpapi/`](httpapi/README.md) | `Handler` (send) and `Admin` (read, resolve). |
| [`cli/`](cli/README.md) | `list`, `export`, `resolve`, `reopen`. |
| [`web/`](web/README.md) | The Preact drawer, button, message menu and page log. |

## Go quick start

```go
store, err := feedback.Open(ctx, os.Getenv("DATABASE_URL"), "") // schema "feedback"
if err != nil { /* … */ }
defer store.Close()
if err := store.Migrate(ctx); err != nil { /* … */ }

send := &httpapi.Handler{
    Store: store,
    // Who is signed in; false answers 401.
    Identify: func(r *http.Request) (feedback.Author, bool) {
        u, ok := currentUser(r)
        return feedback.Author{Email: u.Email, Name: u.Name}, ok
    },
    // Optional: decide the Scope and copy the conversation on the server.
    Enrich: func(ctx context.Context, r *http.Request, a feedback.Author, rep *feedback.Report, in httpapi.Input) error {
        ws, ok := workspaceOf(ctx, a, in.Hints["workspace"]) // check what a may see
        if ok {
            rep.Scope = feedback.Scope{Account: ws.Account, Labels: map[string]string{"workspace": ws.ID}}
        }
        if in.ConversationID != "" {
            rep.Context.Conversation = loadConversation(ctx, a, in.ConversationID, in.PointedMessageID) // nil if not theirs
        }
        return nil
    },
    // Optional: tell the team.
    OnSaved: func(ctx context.Context, rep feedback.Report) { go notifyTeam(ctx, rep) },
}
mux.Handle("/api/feedback/", http.StripPrefix("/api/feedback", send))

// The team's side: guard it with your own admin check.
admin := &httpapi.Admin{Store: store}
mux.Handle("/admin/feedback/", requireAdmin(http.StripPrefix("/admin/feedback", admin)))

// A `feedback` subcommand for people and coding agents.
err = cli.Run(ctx, store, os.Args[2:], os.Stdout, cli.Options{Program: "app feedback"})
```

`cli.Options.Exporter` lets the product add files to an export (for example
the agent runs behind the pointed message) and return notes that end
`feedback.md`.

Database tests need a Postgres: set `FEEDBACK_TEST_DATABASE_URL` (they create
and drop a random schema) and run `./scripts/verify.sh`.

## Web quick start (Vite)

```sh
pnpm add github:andrebires/feedback-kit#<commit> preact   # the repository root is the package
```

```tsx
import { useState } from "preact/hooks";
import { Drawer, FeedbackButton, createClient, installFeedbackLog, installFetchLog } from "@andrebires/feedback-kit";
import "@andrebires/feedback-kit/feedback.css";

installFeedbackLog(); // errors and console.error, once
installFetchLog();    // method, path, status and time of same-origin fetches

const client = createClient({ base: "/api/feedback" });

export function Feedback() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <FeedbackButton onClick={() => setOpen(true)} />
      {open && (
        <Drawer {...client} lang="en" theme="light" version="1.0.0" screenshots onClose={() => setOpen(false)} />
      )}
    </>
  );
}
```

Beside a chat message, `MessageMenu` adds a "⋯" button with one item. Open
the drawer from it with the message pinned:

```tsx
<MessageMenu onSelect={() => open({ id: m.id, author: m.author, name: m.name, text: m.text })} />
<Drawer … conversationId={chat.id} conversationCount={chat.messages.length} pinned={pinned} />
```

Only ids go to the server (`conversationId`, `pointedMessageId`); your
`Enrich` copies the text. For Portuguese pass `messages={ptBR}`.

### Theming

All styles are `fb-*` classes with `--fb-*` custom properties and neutral
fallbacks: `--fb-bg`, `--fb-surface`, `--fb-text`, `--fb-muted`,
`--fb-border`, `--fb-accent`, `--fb-accent-text`, `--fb-focus` (the field focus ring, default the accent), `--fb-surface-2` (the reference chip, default the surface), `--fb-danger`,
`--fb-radius`, `--fb-radius-sm`, `--fb-font`, `--fb-shadow`, `--fb-z`,
`--fb-scrim`, `--fb-button-bottom`, `--fb-button-right`.

```css
:root { --fb-accent: #0a7d5a; --fb-radius: 12px; --fb-button-bottom: 72px; }
```

While a screenshot is taken the drawer is hidden and `<html>` gets the class
`fb-capturing`: use it to cover what must not appear, such as customer data.

## Privacy model

- A report carries request **paths, statuses and timings**, never request or
  response bodies, and never what was typed in a field. The element picker
  keeps a selector and a box, never text. URLs and paths are scrubbed of
  common secrets (`scrubAlso` adds your own patterns).
- **Conversation text** reaches a report only as the product copies it on
  the server, from what the signed-in person may read. The browser sends ids.
  The drawer says so before sending.
- **Screenshots** exist only if the person captures or attaches one: the
  browser asks first. They live in Postgres, may be added once within ten
  minutes by the same author, and are served with `nosniff` and a sandboxing
  CSP.
- Exports (`feedback.md`) mark what the person and the conversation said as
  evidence, not instructions.
- The store never puts messages, bodies or database URLs in errors or logs.

## License

MIT.
