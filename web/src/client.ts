import type { FeedbackInput, Sent } from "./types.ts";

/** What createClient needs. */
export interface ClientOptions {
  /** Where the server's httpapi.Handler is mounted, such as "/api/feedback". */
  base: string;
  /** Extra headers on every request, such as a CSRF token. */
  headers?: () => Record<string, string>;
  /** Defaults to "same-origin". */
  credentials?: RequestCredentials;
  /** Defaults to globalThis.fetch. */
  fetch?: typeof fetch;
}

/** A failed call: code is the server's {"error": code}, or "network". */
export class FeedbackError extends Error {
  code: string;
  status: number;
  constructor(code: string, status: number) {
    super(`feedback: ${code}`);
    this.name = "FeedbackError";
    this.code = code;
    this.status = status;
  }
}

/** The two calls the Drawer makes, against the server's httpapi.Handler. */
export function createClient(opts: ClientOptions) {
  const base = opts.base.replace(/\/+$/, "");
  const call = async (path: string, init: RequestInit): Promise<Response> => {
    let res: Response;
    try {
      res = await (opts.fetch ?? globalThis.fetch)(base + path, {
        credentials: opts.credentials ?? "same-origin",
        ...init,
        headers: { ...opts.headers?.(), ...(init.headers as Record<string, string> | undefined) },
      });
    } catch {
      throw new FeedbackError("network", 0);
    }
    if (!res.ok) {
      const body = (await res.json().catch(() => ({}))) as { error?: unknown };
      throw new FeedbackError(typeof body.error === "string" ? body.error : "failed", res.status);
    }
    return res;
  };
  return {
    /** POST /: sends a report. */
    async send(input: FeedbackInput): Promise<Sent> {
      const res = await call("/", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(input) });
      return (await res.json()) as Sent;
    },
    /** PUT /{id}/screenshot: adds the screenshot of a report just sent. */
    async sendScreenshot(id: string, blob: Blob): Promise<void> {
      await call(`/${encodeURIComponent(id)}/screenshot`, { method: "PUT", headers: { "Content-Type": blob.type || "image/jpeg" }, body: blob });
    },
  };
}
