import type { JSX } from "preact";

const paths = {
  bug: "M8 8a4 4 0 0 1 8 0v7a4 4 0 0 1-8 0V8Zm0 3H4m16 0h-4M8 16H4m16 0h-4M9 4 7 2m8 2 2-2",
  hand: "M9 11V5.5a1.5 1.5 0 0 1 3 0V10m0-1.5a1.5 1.5 0 0 1 3 0V11m0-1a1.5 1.5 0 0 1 3 0v4.5a6.5 6.5 0 0 1-6.5 6.5H12a6 6 0 0 1-4.7-2.3L4 15.5a1.6 1.6 0 0 1 2.4-2L9 15.5",
  bulb: "M9 18h6m-5 3h4M12 3a6 6 0 0 0-3.5 10.9c.6.5 1 1.2 1 2.1h5c0-.9.4-1.6 1-2.1A6 6 0 0 0 12 3Z",
  camera: "M4 8h3l1.5-2h7L17 8h3v11H4V8Zm8 8.5a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7Z",
  image: "M4 5h16v14H4V5Zm0 11 5-5 4 4 2-2 5 5M15 9.5h.01",
  target: "M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18Zm0-5a4 4 0 1 0 0-8 4 4 0 0 0 0 8Zm0-3a1 1 0 1 0 0-2 1 1 0 0 0 0 2Z",
  check: "m5 12.5 4.5 4.5L19 7.5",
  close: "M6 6l12 12M18 6 6 18",
  chevronDown: "m6 9 6 6 6-6",
  chevronRight: "m9 6 6 6-6 6",
  shield: "M12 3 5 6v5c0 4.5 3 8.2 7 10 4-1.8 7-5.5 7-10V6l-7-3Z",
  chat: "M5 5h14v10H10l-5 4V5Z",
  more: "M6 12h.01M12 12h.01M18 12h.01",
  message: "M4 5h16v11H9l-5 4V5Z",
} as const;

/** The names of the drawer's icons. */
export type IconName = keyof typeof paths;

/** A small inline SVG icon, drawn with the current text color. */
export function Icon(props: { name: IconName; size?: number; weight?: number }): JSX.Element {
  const size = props.size ?? 20;
  return (
    <svg
      class="fb-icon"
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      stroke-width={props.weight ?? 1.8}
      stroke-linecap="round"
      stroke-linejoin="round"
      aria-hidden="true"
      focusable="false"
    >
      <path d={paths[props.name]} />
    </svg>
  );
}
