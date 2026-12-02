# cli

`Run(ctx, store, args, out, Options)` implements `list`, `export`, `resolve`
and `reopen` over a store, for the product's own binary to mount as a
subcommand.

- `list [-status open|resolved|all] [-account X]`
- `export <FB-XXXXXX|id> [dir] [-include TEXT]` writes `feedback-<id>/` with
  `feedback.md`, `context.json` and the screenshot. `Options.Exporter` may add
  files and return notes, which end `feedback.md` under "Notes". `-include` is
  passed to it untouched.
- `resolve <ref|id>`, `reopen <ref|id>`.

It opens no database itself, and does not know what a conversation's turns
are: the Exporter does.
