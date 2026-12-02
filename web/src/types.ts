import type { LoggedError, LoggedRequest, PickedElement } from "./log.ts";

/** What a report is about. */
export type Kind = "bug" | "usability" | "idea";

/** What the page captured along with the report: the server's Context, minus the conversation, which the server copies itself. */
export interface FeedbackContext {
  url: string;
  route: string;
  viewport: string;
  userAgent: string;
  language: string;
  theme: string;
  version: string;
  errors: LoggedError[];
  requests: LoggedRequest[];
  element: PickedElement | null;
}

/** What the drawer hands to send(): the body of POST /. */
export interface FeedbackInput {
  kind: Kind;
  message: string;
  /** The product's hints at where the page is (workspace, project…); the server checks them. */
  scope: Record<string, string>;
  /** The conversation being read and the message pointed at; the server copies the text. */
  conversationId?: string;
  pointedMessageId?: string;
  context: FeedbackContext;
}

/** What the server answers to a sent report. */
export interface Sent {
  id: string;
  ref: string;
}

/** A message the person pointed at, to show in the drawer. Its text stays in the browser: only its id is sent. */
export interface PinnedMessage {
  id: string;
  /** "person", "agent" or "notice". */
  author: string;
  /** The name it was shown with. */
  name: string;
  text: string;
}
