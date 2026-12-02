import type { JSX } from "preact";
import { useEffect, useRef, useState } from "preact/hooks";
import { Icon } from "./icons.tsx";
import { en, translator, type Messages } from "./i18n.ts";

/**
 * A small "⋯" button to put beside a chat message. It opens a popover with
 * one item, "Give feedback", which calls onSelect. Keyboard accessible:
 * Enter, Space or ArrowDown opens it, Escape or a click outside closes it
 * and returns focus to the button.
 */
export function MessageMenu(props: { onSelect: () => void; messages?: Messages; class?: string }): JSX.Element {
  const t = translator(props.messages ?? en);
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLSpanElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const item = useRef<HTMLButtonElement>(null);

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
    document.addEventListener("pointerdown", outside, true);
    document.addEventListener("keydown", key, true);
    return () => {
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
        <div class="fb-menu__popover" role="menu">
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
