import type { JSX } from "preact";
import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import { canCapture, captureTab, frame, readImage, type Shot } from "./capture.ts";
import { en, translator, type Messages } from "./i18n.ts";
import { Icon } from "./icons.tsx";
import { describeElement, logged, scrub, type PickedElement } from "./log.ts";
import type { FeedbackContext, FeedbackInput, Kind, PinnedMessage, Sent } from "./types.ts";

/** The longest message, in characters, as the server allows. */
export const MAX_MESSAGE = 4000;

const KINDS: Kind[] = ["bug", "usability", "idea"];
const KIND_ICON = { bug: "bug", usability: "hand", idea: "bulb" } as const;

/** What the Drawer takes. */
export interface DrawerProps {
  /** Sends the report: POST / of the server's handler (see createClient). */
  send: (input: FeedbackInput) => Promise<Sent>;
  /** Adds the screenshot to the report just sent: PUT /{id}/screenshot. Its failure never loses the report. */
  sendScreenshot: (id: string, blob: Blob) => Promise<void>;
  /** The texts; English when omitted. */
  messages?: Messages;
  /** The app's language and theme, and its build version, sent as context. */
  lang: string;
  theme: string;
  version: string;
  /** Whether screenshots are on: the server accepts them. */
  screenshots: boolean;
  /** The message the person pointed at: shown as a "Message" row they can remove; its id is sent as pointedMessageId. */
  pinned?: PinnedMessage;
  /** The conversation being read, for the server to copy; adds the "Conversation" row. */
  conversationId?: string;
  /** How many messages the conversation has, for that row. */
  conversationCount?: number;
  /** The product's hints at where the page is, sent as scope. The server checks them. */
  scope?: Record<string, string>;
  initialKind?: Kind;
  initialMessage?: string;
  onClose: () => void;
}

/** The page under the drawer, outlined where the pointer is; a click picks it and Escape cancels. */
function Picker(props: { t: ReturnType<typeof translator>; onPicked: (e: PickedElement) => void; onCancel: () => void }) {
  const { t } = props;
  const [box, setBox] = useState<DOMRect | null>(null);
  const [label, setLabel] = useState("");
  useEffect(() => {
    const outside = (el: EventTarget | null) => el instanceof Element && !el.closest("[data-fb-ignore]");
    const move = (e: PointerEvent) => {
      if (!outside(e.target)) return setBox(null);
      const el = e.target as Element;
      const r = el.getBoundingClientRect();
      setBox(r);
      setLabel(`${el.tagName.toLowerCase()}${el.classList[0] ? `.${el.classList[0]}` : ""} · ${Math.round(r.width)} × ${Math.round(r.height)}`);
    };
    const click = (e: MouseEvent) => {
      if (!outside(e.target)) return;
      e.preventDefault();
      e.stopPropagation();
      props.onPicked(describeElement(e.target as Element));
    };
    const key = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        props.onCancel();
      }
    };
    document.addEventListener("pointermove", move, true);
    document.addEventListener("click", click, true);
    document.addEventListener("keydown", key, true);
    return () => {
      document.removeEventListener("pointermove", move, true);
      document.removeEventListener("click", click, true);
      document.removeEventListener("keydown", key, true);
    };
  }, []);
  return (
    <>
      <div class="fb-pick__bar" data-fb-ignore role="status">
        <Icon name="target" size={18} />
        <span>
          <b>{t("picking")}</b> <span class="fb-pick__esc">· {t("pickingEsc")}</span>
        </span>
        <button type="button" class="fb-btn fb-btn--small" onClick={props.onCancel}>
          {t("cancelPick")}
        </button>
      </div>
      {box && (
        <div class="fb-pick__box" data-fb-ignore style={{ left: `${box.left}px`, top: `${box.top}px`, width: `${box.width}px`, height: `${box.height}px` }}>
          <span>{label}</span>
        </div>
      )}
    </>
  );
}

const excerpt = (text: string, n: number) => {
  const flat = text.replace(/\s+/g, " ").trim();
  return flat.length > n ? `${flat.slice(0, n)}…` : flat;
};

/**
 * The drawer where a signed-in person tells the team what they saw on the
 * page they are on. Besides their words it can carry a screenshot of the tab
 * (the browser asks first; a phone attaches an image instead), the element
 * they point at, what the page logged, and the message and conversation they
 * were reading: all listed under "What goes with it" before it is sent.
 *
 * While the screenshot is taken the drawer is hidden and the document gets
 * the class fb-capturing, so the product can cover what must not appear.
 */
export function Drawer(props: DrawerProps): JSX.Element {
  const t = translator(props.messages ?? en);
  const [kind, setKind] = useState<Kind>(props.initialKind ?? "bug");
  const [message, setMessage] = useState((props.initialMessage ?? "").slice(0, MAX_MESSAGE));
  const [shot, setShot] = useState<Shot | null>(null);
  const [shotNote, setShotNote] = useState<"" | "asking" | "declined" | "big" | "bad">("");
  const [element, setElement] = useState<PickedElement | null>(null);
  const [pinned, setPinned] = useState<PinnedMessage | undefined>(props.pinned);
  const [hidden, setHidden] = useState<"" | "picking" | "capturing">("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [copied, setCopied] = useState(false);
  const [sent, setSent] = useState<{ ref: string; shotFailed: boolean } | null>(null);
  const [details, setDetails] = useState(false);
  const panel = useRef<HTMLDivElement>(null);
  const opener = useRef<Element | null>(typeof document !== "undefined" ? document.activeElement : null);

  useEffect(() => {
    panel.current?.querySelector<HTMLElement>("textarea, [data-autofocus]")?.focus();
  }, [sent === null]);
  useEffect(
    () => () => {
      if (opener.current instanceof HTMLElement) opener.current.focus();
    },
    [],
  );
  // Before paint, so an Escape pressed as soon as the drawer shows still closes it.
  useLayoutEffect(() => {
    if (hidden) return;
    const key = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !busy) props.onClose();
    };
    document.addEventListener("keydown", key);
    return () => document.removeEventListener("keydown", key);
  }, [hidden, busy]);

  const length = [...message].length;
  const tooLong = length > MAX_MESSAGE;
  const { errors, requests } = logged();
  const failed = requests.filter((r) => r.status === 0 || r.status >= 400).length;
  const lastError = errors[errors.length - 1];

  const capture = async () => {
    setShotNote("asking");
    setHidden("capturing");
    const root = document.documentElement;
    root.classList.add("fb-capturing");
    await frame();
    try {
      setShot(await captureTab());
      setShotNote("");
    } catch {
      setShotNote("declined");
    } finally {
      root.classList.remove("fb-capturing");
      setHidden("");
    }
  };
  const attach = (file: File | undefined) => {
    if (!file) return;
    setShotNote("");
    readImage(file).then(setShot, (err: Error) => setShotNote(err.message === "too_big" ? "big" : "bad"));
  };
  const context = (): FeedbackContext => ({
    url: scrub(location.href),
    route: scrub(location.pathname + location.search + location.hash),
    viewport: `${innerWidth}x${innerHeight}`,
    userAgent: navigator.userAgent,
    language: props.lang,
    theme: props.theme,
    version: props.version,
    errors,
    requests,
    element,
  });
  const send = async () => {
    setBusy(true);
    setError("");
    try {
      const input: FeedbackInput = { kind, message, scope: props.scope ?? {}, context: context() };
      if (props.conversationId) {
        input.conversationId = props.conversationId;
        if (pinned) input.pointedMessageId = pinned.id;
      }
      const done = await props.send(input);
      let shotFailed = false;
      if (shot) await props.sendScreenshot(done.id, shot.blob).catch(() => (shotFailed = true));
      setSent({ ref: done.ref, shotFailed });
    } catch (err) {
      setError((err as { code?: string } | null)?.code === "invalid" ? t("tooLong") : t("failed"));
    } finally {
      setBusy(false);
    }
  };
  const again = () => {
    setSent(null);
    setMessage("");
    setShot(null);
    setElement(null);
    setPinned(undefined);
    setKind("bug");
  };
  /** Keeps Tab inside the dialog. */
  const trap = (e: KeyboardEvent) => {
    if (e.key !== "Tab" || !panel.current) return;
    const items = [...panel.current.querySelectorAll<HTMLElement>("button, textarea, input, summary, [href], [tabindex]:not([tabindex='-1'])")].filter(
      (el) => !(el as HTMLButtonElement).disabled && el.offsetParent !== null,
    );
    if (!items.length) return;
    const first = items[0];
    const last = items[items.length - 1];
    if (e.shiftKey && document.activeElement === first) {
      e.preventDefault();
      last.focus();
    } else if (!e.shiftKey && document.activeElement === last) {
      e.preventDefault();
      first.focus();
    }
  };

  if (hidden === "picking") {
    return (
      <Picker
        t={t}
        onPicked={(e) => {
          setElement(e);
          setHidden("");
        }}
        onCancel={() => setHidden("")}
      />
    );
  }

  const conversationValue =
    props.conversationCount === undefined
      ? t("ctx.conversationSome")
      : props.conversationCount === 1
        ? t("ctx.conversationOne")
        : t("ctx.conversationMany", { n: props.conversationCount });

  /** Copies the reference; where the clipboard is blocked the chip stays selectable by hand. */
  const copyRef = async (ref: string) => {
    try {
      await navigator.clipboard.writeText(ref);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      setCopied(false);
    }
  };

  const body = sent ? (
    <div class="fb-sent">
      <span class="fb-sent__mark">
        <Icon name="check" size={28} weight={2.6} />
      </span>
      <h3>{t("sent")}</h3>
      <p>{t("sentLead")}</p>
      {sent.shotFailed && <p class="fb-help">{t("shotFailed")}</p>}
      <div class="fb-ref">
        <span class="fb-help">{t("refLabel")}</span>
        <code class="fb-ref__code">{sent.ref}</code>
        <button type="button" class="fb-btn fb-btn--small fb-copy" onClick={() => void copyRef(sent.ref)}>
          {copied ? t("copied") : t("copy")}
        </button>
      </div>
    </div>
  ) : (
    <>
      {error && (
        <p class="fb-notice fb-notice--error" role="alert">
          {error}
        </p>
      )}
      <div>
        <span class="fb-label" id="fb-kind">
          {t("kind")}
        </span>
        <div class="fb-kinds" role="radiogroup" aria-labelledby="fb-kind">
          {KINDS.map((k) => (
            <button key={k} type="button" role="radio" aria-checked={kind === k} disabled={busy} onClick={() => setKind(k)}>
              <Icon name={KIND_ICON[k]} size={17} />
              <span>{t(`kind.${k}`)}</span>
            </button>
          ))}
        </div>
      </div>
      {pinned && (
        <div class="fb-row" data-testid="pinned">
          <span class="fb-row__icon">
            <Icon name="message" size={18} />
          </span>
          <span class="fb-row__text">
            <b>{t("pinned")}</b>
            <small>{t("pinnedBy", { name: pinned.name, text: excerpt(pinned.text, 90) })}</small>
          </span>
          <button type="button" class="fb-btn fb-btn--quiet fb-btn--small" disabled={busy} onClick={() => setPinned(undefined)}>
            {t("remove")}
          </button>
        </div>
      )}
      <label class="fb-field">
        <span class="fb-label">{t("message")}</span>
        <textarea
          class={tooLong ? "fb-input fb-text fb-text--bad" : "fb-input fb-text"}
          rows={5}
          value={message}
          disabled={busy}
          placeholder={t("placeholder")}
          aria-invalid={tooLong}
          onInput={(e) => setMessage(e.currentTarget.value)}
        />
        <span class="fb-count">
          <span>{tooLong ? t("tooLong") : t("plain")}</span>
          <span class={tooLong ? "fb-over" : ""}>{t("count", { n: length.toLocaleString(props.lang), max: MAX_MESSAGE.toLocaleString(props.lang) })}</span>
        </span>
      </label>
      <div class="fb-attach">
        <span class="fb-label">
          {t("show")} <span class="fb-opt">· {t("optional")}</span>
        </span>
        {shotNote === "declined" && <p class="fb-notice">{t("captureNo")}</p>}
        {shotNote === "big" && (
          <p class="fb-notice fb-notice--error" role="alert">
            {t("imageBig")}
          </p>
        )}
        {shotNote === "bad" && (
          <p class="fb-notice fb-notice--error" role="alert">
            {t("imageBad")}
          </p>
        )}
        {shot ? (
          <div class="fb-row">
            <img class="fb-row__thumb" src={shot.url} alt="" />
            <span class="fb-row__text">
              <b>{shot.attached ? t("image") : t("shot")}</b>
              <small>{t("shotSize", { w: shot.width, h: shot.height, kb: Math.round(shot.blob.size / 1024) })}</small>
            </span>
            <button type="button" class="fb-btn fb-btn--quiet fb-btn--small" disabled={busy} onClick={() => setShot(null)}>
              {t("remove")}
            </button>
          </div>
        ) : props.screenshots && canCapture() ? (
          <button type="button" class="fb-row fb-row--add" disabled={busy} onClick={capture}>
            <Icon name="camera" />
            <span class="fb-row__text">
              <b>{t("capture")}</b>
              <small>{shotNote === "asking" ? t("captureAsk") : t("captureHint")}</small>
            </span>
          </button>
        ) : props.screenshots ? (
          <label class="fb-row fb-row--add">
            <Icon name="image" />
            <span class="fb-row__text">
              <b>{t("attach")}</b>
              <small>{t("attachHint")}</small>
            </span>
            <input type="file" accept="image/png,image/jpeg" class="fb-file" disabled={busy} onChange={(e) => attach(e.currentTarget.files?.[0])} />
          </label>
        ) : null}
        {element ? (
          <div class="fb-row">
            <span class="fb-row__icon">
              <Icon name="target" size={18} />
            </span>
            <span class="fb-row__text">
              <b>{element.selector.split(" > ").pop()}</b>
              <small class="fb-mono">{element.selector}</small>
            </span>
            <button type="button" class="fb-btn fb-btn--quiet fb-btn--small" disabled={busy} onClick={() => setHidden("picking")}>
              {t("change")}
            </button>
          </div>
        ) : (
          <button type="button" class="fb-row fb-row--add" disabled={busy} onClick={() => setHidden("picking")}>
            <Icon name="target" />
            <span class="fb-row__text">
              <b>{t("pick")}</b>
              <small>{matchMedia("(pointer: coarse)").matches ? t("pickTap") : t("pickHint")}</small>
            </span>
          </button>
        )}
      </div>
      <details class="fb-ctx" open={details} onToggle={(e) => setDetails(e.currentTarget.open)}>
        <summary>
          <Icon name={details ? "chevronDown" : "chevronRight"} size={18} />
          <span class="fb-ctx__title">{t("context")}</span>
          <small>{t("contextSummary", { errors: errors.length, requests: requests.length })}</small>
        </summary>
        <dl class="fb-ctx__kv">
          <dt>{t("ctx.page")}</dt>
          <dd class="fb-mono">{scrub(location.pathname + location.search + location.hash)}</dd>
          <dt>{t("ctx.device")}</dt>
          <dd>{`${innerWidth} × ${innerHeight}`}</dd>
          <dt>{t("ctx.app")}</dt>
          <dd>{t("ctx.appValue", { version: props.version || "dev", theme: props.theme, lang: props.lang })}</dd>
          <dt>{t("ctx.errors")}</dt>
          <dd>
            {errors.length}
            {lastError && <span class="fb-mono"> {lastError.message.slice(0, 80)}</span>}
          </dd>
          <dt>{t("ctx.requests")}</dt>
          <dd>{t("ctx.requestsValue", { n: requests.length, failed })}</dd>
          {props.conversationId && (
            <>
              <dt>{t("ctx.conversation")}</dt>
              <dd>{conversationValue}</dd>
            </>
          )}
        </dl>
        <p class="fb-ctx__privacy">
          <Icon name="shield" size={16} />
          {t("privacy")}
        </p>
      </details>
    </>
  );

  return (
    <div class={hidden === "capturing" ? "fb-root fb-root--hidden" : "fb-root"} data-fb-ignore>
      <div class="fb-scrim" onClick={() => !busy && props.onClose()} />
      <div class="fb-drawer" role="dialog" aria-modal="true" aria-labelledby="fb-title" ref={panel} onKeyDown={trap}>
        <header class="fb-drawer__head">
          <div>
            <h2 id="fb-title">{t("title")}</h2>
            <p class="fb-help">{t("sub")}</p>
          </div>
          <button type="button" class="fb-drawer__close" aria-label={t("close")} disabled={busy} onClick={props.onClose}>
            <Icon name="close" />
          </button>
        </header>
        <div class="fb-drawer__body">{body}</div>
        <footer class="fb-drawer__foot">
          {sent ? (
            <>
              <button type="button" class="fb-btn fb-btn--quiet" onClick={again}>
                {t("again")}
              </button>
              <button type="button" class="fb-btn fb-btn--primary" data-autofocus onClick={props.onClose}>
                {t("done")}
              </button>
            </>
          ) : (
            <>
              <button type="button" class="fb-btn fb-btn--quiet" disabled={busy} onClick={props.onClose}>
                {t("cancel")}
              </button>
              <button type="button" class="fb-btn fb-btn--primary" disabled={busy || tooLong || !message.trim()} onClick={send}>
                {busy ? t("sending") : error ? t("retry") : t("send")}
              </button>
            </>
          )}
        </footer>
      </div>
    </div>
  );
}
