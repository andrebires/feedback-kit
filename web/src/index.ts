export { Drawer, MAX_MESSAGE, type DrawerProps } from "./Drawer.tsx";
export { FeedbackButton } from "./FeedbackButton.tsx";
export { MessageMenu } from "./MessageMenu.tsx";
export { Icon, type IconName } from "./icons.tsx";
export { createClient, FeedbackError, type ClientOptions } from "./client.ts";
export { canCapture, captureTab, MAX_SHOT, readImage, type Shot } from "./capture.ts";
export { en, interpolate, messagesFor, ptBR, translator, type MessageKey, type Messages } from "./i18n.ts";
export {
  clearLogged,
  clearScrubbing,
  describeElement,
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
  type FetchLogOptions,
  type LoggedError,
  type LoggedRequest,
  type PickedElement,
} from "./log.ts";
export type { FeedbackContext, FeedbackInput, Kind, PinnedMessage, Sent } from "./types.ts";
