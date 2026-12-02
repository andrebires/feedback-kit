# @andrebires/feedback-kit

Preact components for the feedback drawer, shipped as TypeScript sources (no
build step: your bundler compiles them). `preact` is a peer dependency.

- `Drawer`: the drawer. Props: `send(input) => Promise<{id, ref}>`,
  `sendScreenshot(id, blob) => Promise<void>`, `lang`, `theme`, `version`,
  `screenshots`, `onClose`, and optionally `messages` (default English; `ptBR`
  is included), `pinned` (`{id, author, name, text}`), `conversationId`,
  `conversationCount`, `scope` (hints), `initialKind`, `initialMessage`.
- `FeedbackButton`: the floating button (`onClick`, `messages`, `class`).
- `MessageMenu`: a "⋯" button with one item (`onSelect`, `messages`, `class`).
- `createClient({base})`: `send` and `sendScreenshot` against `httpapi.Handler`.
- `installFeedbackLog`, `installFetchLog`, `recordError`, `recordRequest`,
  `scrubAlso`: the page's recent errors and requests, in memory only.
- `feedback.css`: all styles, themed with `--fb-*` custom properties.

It does not talk to your API beyond `createClient`, keeps no state outside the
page, and never records request or response bodies.

```sh
pnpm install && pnpm typecheck && pnpm test
```
