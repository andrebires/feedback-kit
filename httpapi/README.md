# httpapi

HTTP handlers over a feedback `Store`. Mount them under a prefix with
`http.StripPrefix`.

## Handler (people send)

| Route | Request | Answer |
|---|---|---|
| `POST /` | JSON up to 512 KiB: `{kind, message, scope, conversationId, pointedMessageId, context}` | `201 {"id", "ref"}` |
| `PUT /{id}/screenshot` | raw PNG or JPEG body, at most 3 MiB | `204` |

`scope` is a map of hints (at most 20) that `Enrich` receives as
`Input.Hints`. `context.conversation` from the client is always discarded:
`Enrich` sets `Scope` and `Context.Conversation` from what the author may see.
`PUT` works only for the same author, within 10 minutes of creation, once;
anything else is `404 not_found`.

## Admin (the team reads; the product guards it)

| Route | Answer |
|---|---|
| `GET /?status=open\|resolved\|all&account=` | `{"reports": [...], "counts": {"open", "resolved"}}` (open by default, at most 200) |
| `GET /{id}` | a report, by id or `FB-XXXXXX` |
| `PUT /{id}/status` with `{"resolved": bool}` | the report |
| `GET /{id}/screenshot` | the image (`nosniff`, `Content-Security-Policy: default-src 'none'; sandbox`) |

Errors are `{"error": code}` with `Cache-Control: no-store`: `unauthenticated`
(401), `invalid`, `bad_request`, `not_an_image` (400), `not_found` (404),
`method_not_allowed` (405), `too_large` (413), `unavailable` (503).

It does not authenticate anyone, and never logs bodies or messages.
