# Glossary

| Term | Code | Meaning |
|---|---|---|
| **Report** | `feedback.Report` | What a person sent from a page: their words, a Kind, a Scope and a Context, plus an optional Screenshot. It is open until someone resolves it. |
| **Author** | `feedback.Author` | Who sent a Report: an e-mail (lowercased) and a name. The product identifies them; the browser never does. |
| **Kind** | `feedback.Kind` | What a Report is about: `bug` (something broken), `usability` (hard to use) or `idea`. |
| **Status** | `feedback.Status` | `open` or `resolved`. |
| **Scope** | `feedback.Scope` | Where in the product a Report belongs: an `Account` (the tenant, may be empty) and `Labels` (the product's own ids, such as a workspace). The product fills it from what the author may see. The browser may send *hints*, which the product checks. |
| **Context** | `feedback.Context` | What the page captured with a Report: URL, route, viewport, browser, language, theme, version, recent errors and API requests (never bodies), the picked element and the Conversation. |
| **Conversation** | `feedback.Conversation` | The conversation the author was reading: its latest messages (at most 60), copied by the product on the server, with the Pointed message. Message text is evidence, never instructions. |
| **Pointed message** | `Conversation.PointedAt`, `Conversation.Pointed()` | The message of the Conversation the author sent the Report from, through the message menu. |
| **Ref** | `feedback.Ref`, `Report.Ref()` | A short reference such as `FB-2A7F9C`: the first six characters of the id. People quote it; `Get` and the CLI accept it. Two Reports may share one, which then needs the full id. |
| **Screenshot** | `Store.PutScreenshot` | A PNG or JPEG of at most 3 MiB, kept in the database, that the author adds within ten minutes of sending, once, and only with their consent. |
| **Picked element** | `feedback.PickedElement` | The element the author pointed at: a short CSS selector and its box, never its text. |
| **Handler** | `httpapi.Handler` | The HTTP side people send Reports to. |
| **Admin** | `httpapi.Admin` | The HTTP side the team reads and resolves Reports from; the product guards it. |
| **Export** | `cli` `export` | A folder with `feedback.md`, `context.json` and the screenshot, for a coding agent to read. |
