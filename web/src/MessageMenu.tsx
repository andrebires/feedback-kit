import type { JSX } from "preact";
import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import { Icon } from "./icons.tsx";
import { en, translator, type Messages } from "./i18n.ts";

/**
 * A small "⋯" button to put beside a chat message. It opens a popover with
 * one item, "Give feedback", which calls onSelect. Keyboard accessible:
 * Enter, Space or ArrowDown opens it, Escape or a click outside closes it
 * and returns focus to the button. Scrolling or resizing closes it.
 */
export function MessageMenu(props: { onSelect: () => void; messages?: Messages; class?: string }): JSX.Element {
  const t = translator(props.messages ?? en);
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLSpanElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const item = useRef<HTMLButtonElement>(null);
  const popover = useRef<HTMLDivElement>(null);

  // The popover is fixed-positioned beside the trigger, so it never covers the
  // message it belongs to and no overflow:hidden ancestor clips it. It goes to
  // the trigger's right, else its left, else under it (above it near the bottom).
  useLayoutEffect(() => {
    const pop = popover.current;
    const trig = trigger.current;
    if (!open || !pop || !trig) return;
    const gap = 4;
    const edge = 8;
    const a = trig.getBoundingClientRect();
    const w = pop.offsetWidth;
    const h = pop.offsetHeight;
    const vw = document.documentElement.clientWidth;
    const vh = window.innerHeight;
    const clamp = (v: number, max: number) => Math.max(edge, Math.min(v, max - edge));
    let left: number;
    let top: number;
    if (a.right + gap + w <= vw - edge) {
      left = a.right + gap;
      top = clamp(a.top + a.height / 2 - h / 2, vh - h + edge);
    } else if (a.left - gap - w >= edge) {
      left = a.left - gap - w;
      top = clamp(a.top + a.height / 2 - h / 2, vh - h + edge);
    } else {
      left = clamp(a.right - w, vw - w + edge);
      top = a.bottom + gap + h <= vh - edge ? a.bottom + gap : Math.max(edge, a.top - gap - h);
    }
    pop.style.left = `${left}px`;
    pop.style.top = `${top}px`;
    pop.style.visibility = "visible";
  }, [open]);

  useEffect(() => {
    if (!open) return;
    item.current?.focus();
    const outside = (e: Event) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false);
    };
    const key = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.stopPropagation();
        setOpen(false);
        trigger.current?.focus();
      } else if (e.key === "Tab") {
        setOpen(false);
      }
    };
    const close = () => setOpen(false);
    window.addEventListener("resize", close);
    window.addEventListener("scroll", close, true);
    document.addEventListener("pointerdown", outside, true);
    document.addEventListener("keydown", key, true);
    return () => {
      window.removeEventListener("resize", close);
      window.removeEventListener("scroll", close, true);
      document.removeEventListener("pointerdown", outside, true);
      document.removeEventListener("keydown", key, true);
    };
  }, [open]);

  return (
    <span class={props.class ? `fb-menu ${props.class}` : "fb-menu"} ref={root} data-fb-ignore>
      <button
        type="button"
        class="fb-menu__trigger"
        ref={trigger}
        aria-label={t("menu.more")}
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
        onKeyDown={(e) => {
          if (e.key === "ArrowDown") {
            e.preventDefault();
            setOpen(true);
          }
        }}
      >
        <Icon name="more" size={18} weight={2.4} />
      </button>
      {open && (
        <div class="fb-menu__popover" role="menu" ref={popover}>
          <button
            type="button"
            class="fb-menu__item"
            role="menuitem"
            ref={item}
            onClick={() => {
              setOpen(false);
              props.onSelect();
            }}
          >
            <Icon name="chat" size={16} />
            {t("menu.give")}
          </button>
        </div>
      )}
    </span>
  );
}
