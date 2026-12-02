import assert from "node:assert/strict";
import { test } from "node:test";
import {
  clearLogged,
  clearScrubbing,
  installFeedbackLog,
  installFetchLog,
  logged,
  MAX_ERRORS,
  MAX_REQUESTS,
  recordError,
  recordRequest,
  scrub,
  scrubAlso,
  selectorOf,
  type ElementLike,
} from "./log.ts";

test("secrets in an address are scrubbed", () => {
  assert.equal(scrub("https://app.example.com/?token=abc&to=%2F"), "https://app.example.com/?token=…&to=%2F");
  assert.equal(scrub("/auth/callback?code=xyz&state=1#frag"), "/auth/callback?code=…&state=…#frag");
  assert.equal(scrub(`/invite/${"a".repeat(43)}/accept`), "/invite/…/accept");
  assert.equal(scrub("/items/42?page=2"), "/items/42?page=2");
  recordRequest({ method: "POST", path: `/reset/${"c".repeat(43)}`, status: 202, millis: 1, errorCode: "", traceId: "" });
  assert.equal(logged().requests.at(-1)?.path, "/reset/…");
  clearLogged();
});

test("extra patterns scrub too, and keep their first group", () => {
  scrubAlso(/(\/orgs\/)[0-9a-f-]{36}/, /sk_[a-z0-9]+/);
  try {
    assert.equal(scrub("/orgs/2a7f9c1e-5b3d-4e8f-9a01-23456789abcd/items"), "/orgs/…/items");
    assert.equal(scrub("failed with sk_live123"), "failed with …");
  } finally {
    clearScrubbing();
  }
  assert.equal(scrub("failed with sk_live123"), "failed with sk_live123");
});

test("only the latest errors and requests are kept, without queries", () => {
  clearLogged();
  recordError("bad link", `Error: /invite/${"t".repeat(43)}\n    at x`);
  assert.equal(logged().errors[0].stack, "Error: /invite/…\n    at x", "a stack is scrubbed too");
  clearLogged();
  for (let i = 0; i < MAX_ERRORS + 5; i++) recordError(`e${i}`, "x".repeat(3000));
  for (let i = 0; i < MAX_REQUESTS + 5; i++) recordRequest({ method: "GET", path: `/p${i}?token=secret`, status: 200, millis: 1, errorCode: "", traceId: "" });
  const { errors, requests } = logged();
  assert.equal(errors.length, MAX_ERRORS);
  assert.equal(errors[0].message, "e5");
  assert.equal(errors[0].stack.length, 2000);
  assert.equal(requests.length, MAX_REQUESTS);
  assert.equal(requests[0].path, "/p5");
  clearLogged();
});

test("errors and console.error are recorded, and console.error still logs", () => {
  clearLogged();
  const listeners: Record<string, (e: unknown) => void> = {};
  const fake = { addEventListener: (name: string, fn: (e: unknown) => void) => (listeners[name] = fn) } as unknown as Window;
  const said: unknown[][] = [];
  const original = console.error;
  console.error = (...args: unknown[]) => said.push(args);
  try {
    installFeedbackLog(fake);
    listeners.error({ error: new TypeError("items is undefined") });
    listeners.error({ message: "Script error.", filename: "app.js", lineno: 3, colno: 9 });
    listeners.unhandledrejection({ reason: "nope" });
    console.error("render failed", new Error("boom"));
    const { errors } = logged();
    assert.deepEqual(errors.map((e) => e.message), ["TypeError: items is undefined", "Script error.", "Unhandled rejection: nope", "render failed Error: boom"]);
    assert.equal(errors[1].stack, "at app.js:3:9");
    assert.match(errors[3].stack, /boom/);
    assert.equal(said.length, 1, "console.error still logs");
  } finally {
    console.error = original;
    clearLogged();
  }
});

test("each fetch is recorded with its status, error code and trace, never its body", async () => {
  clearLogged();
  let next: () => Promise<Response> = async () => new Response(JSON.stringify({ error: "forbidden", detail: "secret customer text" }), { status: 403, headers: { "X-Trace-Id": "c03a5ef7" } });
  const target = { fetch: (async () => next()) as typeof fetch };
  installFetchLog({ target, match: (u) => u.pathname.startsWith("/api/") });
  const res = await target.fetch("https://app.example.com/api/items?token=s3cret", { method: "post", body: "customer message" });
  assert.equal(res.status, 403);
  assert.deepEqual(await res.json(), { error: "forbidden", detail: "secret customer text" }, "the caller still reads the body");
  next = async () => new Response(null, { status: 204 });
  await target.fetch("https://app.example.com/api/items/1", { method: "DELETE" });
  await target.fetch("https://app.example.com/static/app.js");
  next = async () => new Response("<html>", { status: 500 });
  await target.fetch("https://app.example.com/api/page");
  next = async () => {
    throw new TypeError("offline");
  };
  await assert.rejects(target.fetch("https://app.example.com/api/items"));
  const { requests } = logged();
  assert.deepEqual(
    requests.map(({ method, path, status, errorCode, traceId }) => ({ method, path, status, errorCode, traceId })),
    [
      { method: "POST", path: "/api/items", status: 403, errorCode: "forbidden", traceId: "c03a5ef7" },
      { method: "DELETE", path: "/api/items/1", status: 204, errorCode: "", traceId: "" },
      { method: "GET", path: "/api/page", status: 500, errorCode: "", traceId: "" },
      { method: "GET", path: "/api/items", status: 0, errorCode: "network", traceId: "" },
    ],
  );
  assert.ok(!JSON.stringify(requests).includes("secret"));
  clearLogged();
});

/** A tiny element tree for selectorOf. */
function el(tag: string, attrs: { id?: string; classes?: string[] } = {}, parent: ElementLike | null = null): ElementLike & { children: ElementLike[] } {
  const e = { tagName: tag.toUpperCase(), id: attrs.id ?? "", classList: attrs.classes ?? [], parentElement: parent, children: [] as ElementLike[] };
  (parent as { children?: ElementLike[] } | null)?.children?.push(e);
  return e;
}

test("a picked element gets a short CSS path", () => {
  const body = el("body");
  const main = el("main", { classes: ["main"] }, body);
  const list = el("div", { classes: ["items", "stack", "extra"] }, main);
  el("article", { classes: ["card"] }, list);
  const second = el("article", { classes: ["card"] }, list);
  const button = el("button", {}, second);
  assert.equal(selectorOf(button), "main.main > div.items.stack > article.card:nth-of-type(2) > button");
  const dialog = el("div", { id: "fb-title" }, body);
  assert.equal(selectorOf(el("span", {}, dialog)), "div#fb-title > span");
});
