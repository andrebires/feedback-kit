import type { JSX } from "preact";
import { Icon } from "./icons.tsx";
import { en, translator, type Messages } from "./i18n.ts";

/**
 * The floating round button that opens the drawer, bottom right. Its offset
 * from the bottom is --fb-button-bottom (the safe area is added); from the
 * right, --fb-button-right.
 */
export function FeedbackButton(props: { onClick: () => void; messages?: Messages; class?: string }): JSX.Element {
  const t = translator(props.messages ?? en);
  return (
    <button type="button" class={props.class ? `fb-fab ${props.class}` : "fb-fab"} data-fb-ignore aria-label={t("button.label")} title={t("button.label")} onClick={props.onClick}>
      <Icon name="chat" size={22} />
    </button>
  );
}
