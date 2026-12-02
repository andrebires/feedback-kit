/**
 * What a report carries besides the person's words: the page's latest
 * errors and API requests, kept in memory while the page runs, and the
 * element the person points at. Nothing leaves the browser until a report is
 * sent. It never keeps a request's or response's body, nor what was typed in
 * a field.
 */

/** An error the page met: uncaught, an unhandled rejection or a console.error. */
export interface LoggedError {
  /** When, as an ISO date. */
  at: string;
  message: string;
  stack: string;
}

/** A call the page made to its API: where and how it went, never its body. */
export interface LoggedRequest {
  at: string;
  method: string;
  /** The API path, without its query. */
  path: string;
  /** The HTTP status; 0 when the request never got an answer. */
  status: number;
  millis: number;
  /** The API's error code, if it answered one. */
  errorCode: string;
  /** The server's trace of it, if it sent one. */
  traceId: string;
}

/** The element a person pointed at: where it is, never its text or labels. */
export interface PickedElement {
  /** A short CSS path to it, of tags, classes and ids. */
  selector: string;
  rect: { x: number; y: number; width: number; height: number };
}

/** How many errors and requests are kept: the latest ones, as the server keeps them. */
export const MAX_ERRORS = 20;
export const MAX_REQUESTS = 30;

const errors: LoggedError[] = [];
const requests: LoggedRequest[] = [];
const extraPatterns: RegExp[] = [];

function keep<T>(list: T[], item: T, max: number) {
  list.push(item);
  if (list.length > max) list.splice(0, list.length - max);
}

const cut = (s: string, n: number) => (s.length > n ? s.slice(0, n) : s);

/**
 * Adds patterns whose matches scrub() replaces with "…", besides the built-in
 * ones (query values named token, code, state, key, secret, password, auth,
 * session; and long opaque path segments after /invite, /reset, /token).
 * Use a capture group to keep a prefix: its first group stays.
 */
export function scrubAlso(...patterns: RegExp[]) {
  extraPatterns.push(...patterns.map((p) => (p.flags.includes("g") ? p : new RegExp(p.source, p.flags + "g"))));
}

/** Replaces values that may be secrets in a URL, route or API path with "…". */
export function scrub(url: string): string {
  let out = url
    .replace(/([?&](?:token|access_token|id_token|code|state|key|api_key|secret|password|auth|session|sig|signature)=)[^&#]*/gi, "$1…")
    .replace(/(\/(?:invite|reset|token|verify|magic)\/)[A-Za-z0-9_-]{16,}/gi, "$1…");
  for (const p of extraPatterns) out = out.replace(p, (m, g1) => (typeof g1 === "string" ? `${g1}…` : "…"));
  return out;
}

/** Records an error the page met. */
export function recordError(message: string, stack = "") {
  keep(errors, { at: new Date().toISOString(), message: cut(scrub(message), 500), stack: cut(scrub(stack), 2000) }, MAX_ERRORS);
}

/** Records an API call as it ended: path is the API path; its query is dropped. */
export function recordRequest(r: Omit<LoggedRequest, "at">) {
  keep(requests, { ...r, at: new Date().toISOString(), path: cut(scrub(r.path.split("?")[0]), 500) }, MAX_REQUESTS);
}

/** The errors and requests kept so far, oldest first. */
export function logged(): { errors: LoggedError[]; requests: LoggedRequest[] } {
  return { errors: [...errors], requests: [...requests] };
}

/** Forgets the errors and requests kept: for tests, or when the person signs out. */
export function clearLogged() {
  errors.length = 0;
  requests.length = 0;
}

/** Forgets the patterns scrubAlso added: for tests. */
export function clearScrubbing() {
  extraPatterns.length = 0;
}

/** What an error-like value says, as text. */
function describe(v: unknown): { message: string; stack: string } {
  if (v instanceof Error) return { message: `${v.name}: ${v.message}`, stack: v.stack ?? "" };
  if (typeof v === "string") return { message: v, stack: "" };
  try {
    return { message: JSON.stringify(v) ?? String(v), stack: "" };
  } catch {
    return { message: String(v), stack: "" };
  }
}

let installed = false;

/** Starts keeping the page's errors: uncaught ones, unhandled rejections and console.error, which still logs as before. Once per page. */
export function installFeedbackLog(w: Window = window) {
  if (installed) return;
  installed = true;
  w.addEventListener("error", (e) => {
    const d = e.error ? describe(e.error) : { message: e.message, stack: e.filename ? `at ${e.filename}:${e.lineno}:${e.colno}` : "" };
    recordError(d.message, d.stack);
  });
  w.addEventListener("unhandledrejection", (e) => {
    const d = describe(e.reason);
    recordError(`Unhandled rejection: ${d.message}`, d.stack);
  });
  const original = console.error.bind(console);
  console.error = (...args: unknown[]) => {
    const first = args.find((a) => a instanceof Error);
    recordError(args.map((a) => describe(a).message).join(" "), first instanceof Error ? (first.stack ?? "") : "");
    original(...args);
  };
}

/** Options of installFetchLog. */
export interface FetchLogOptions {
  /** Which requests to record, by their URL: default, those to the page's own origin. */
  match?: (url: URL) => boolean;
  /** The response header that carries the server's trace id. Default "X-Trace-Id". */
  traceHeader?: string;
  /** The object whose fetch is wrapped. Default globalThis. */
  target?: { fetch: typeof fetch };
}

let fetchInstalled = false;

/**
 * Wraps fetch to record each call's method, path, status and time. It reads
 * no request body, and from a failed response only a short error code
 * ({"error": "code"}), never anything else. Once per page.
 */
export function installFetchLog(opts: FetchLogOptions = {}) {
  const target = opts.target ?? globalThis;
  if (fetchInstalled || typeof target.fetch !== "function") return;
  fetchInstalled = true;
  const real = target.fetch.bind(target);
  const trace = opts.traceHeader ?? "X-Trace-Id";
  const match = opts.match ?? ((u: URL) => typeof location === "undefined" || u.origin === location.origin);
  target.fetch = async (input, init) => {
    let url: URL | null = null;
    try {
      const raw = input instanceof Request ? input.url : String(input);
      url = new URL(raw, typeof location === "undefined" ? undefined : location.href);
    } catch {
      return real(input, init);
    }
    if (!match(url)) return real(input, init);
    const method = (init?.method ?? (input instanceof Request ? input.method : "GET")).toUpperCase();
    const started = Date.now();
    const note = (status: number, errorCode: string, traceId: string) =>
      recordRequest({ method, path: url.pathname, status, millis: Date.now() - started, errorCode, traceId });
    try {
      const res = await real(input, init);
      let code = "";
      if (res.status >= 400) {
        try {
          const body = (await res.clone().json()) as { error?: unknown };
          if (typeof body.error === "string" && /^[A-Za-z0-9_.-]{1,60}$/.test(body.error)) code = body.error;
        } catch {
          // Not JSON: no code.
        }
      }
      note(res.status, code, res.headers.get(trace) ?? "");
      return res;
    } catch (err) {
      note(0, "network", "");
      throw err;
    }
  };
}

/** The minimal shape of an element that selectorOf reads, so tests need no DOM. */
export interface ElementLike {
  tagName: string;
  id: string;
  classList: Iterable<string>;
  parentElement: ElementLike | null;
  children?: ArrayLike<{ tagName: string }>;
}

/** A short CSS path to el: from the nearest ancestor with an id, else from main or body, at most five steps, each tag, its first two classes and its place among siblings of its tag when it shares it. */
export function selectorOf(el: ElementLike): string {
  const steps: string[] = [];
  for (let at: ElementLike | null = el; at && steps.length < 5; at = at.parentElement) {
    const tag = at.tagName.toLowerCase();
    if (at.id && /^[A-Za-z][\w-]*$/.test(at.id)) {
      steps.unshift(`${tag}#${at.id}`);
      break;
    }
    if (tag === "body" || tag === "html") break;
    const classes = [...at.classList].filter((c) => /^[A-Za-z][\w-]*$/.test(c)).slice(0, 2);
    let step = tag + classes.map((c) => `.${c}`).join("");
    const self = at;
    const siblings = self.parentElement?.children ? Array.from(self.parentElement.children).filter((c) => c.tagName === self.tagName) : [];
    if (siblings.length > 1) step += `:nth-of-type(${siblings.indexOf(self as { tagName: string }) + 1})`;
    steps.unshift(step);
    if (tag === "main") break;
  }
  return steps.join(" > ");
}

/** What a picked element is, for its report: its path and its box. Its text stays out. */
export function describeElement(el: Element): PickedElement {
  const r = el.getBoundingClientRect();
  return {
    selector: selectorOf(el as unknown as ElementLike),
    rect: { x: Math.round(r.left + scrollX), y: Math.round(r.top + scrollY), width: Math.round(r.width), height: Math.round(r.height) },
  };
}
