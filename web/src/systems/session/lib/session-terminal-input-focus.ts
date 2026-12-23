import { createStore } from "@xstate/store";

import { isEditableTarget } from "./editable-target";
import { findSessionFocusTarget } from "./session-focus-target";

/** How long a request waits for its card: the session window can still have to open. */
export const SESSION_TERMINAL_INPUT_FOCUS_LIMIT_MS = 10_000;

export interface SessionTerminalInputFocusRequest {
  key: number;
  sessionId: string;
  /** One request of the session. Without it, the first card takes the focus. */
  requestId: string | null;
  /** Epoch ms after which the request no longer applies. */
  until: number;
}

/**
 * A jump from the bell, a notification or the transcript lands on the card of a terminal request.
 * The jump can come before the window of the session exists, so the request waits here until the
 * card claims it. Transient, never persisted. It holds ids only, never an answer.
 */
export const sessionTerminalInputFocusStore = createStore({
  context: { key: 0, request: null as SessionTerminalInputFocusRequest | null },
  on: {
    requested: (context, event: { sessionId: string; requestId: string | null; until: number }) => {
      const key = context.key + 1;
      return {
        key,
        request: {
          key,
          sessionId: event.sessionId,
          requestId: event.requestId,
          until: event.until,
        },
      };
    },
    settled: (context, event: { key: number }) =>
      context.request?.key === event.key ? { ...context, request: null } : context,
  },
});

let releaseWatch: (() => void) | null = null;

function settle(key: number): void {
  if (sessionTerminalInputFocusStore.getSnapshot().context.request?.key !== key) return;
  releaseWatch?.();
  sessionTerminalInputFocusStore.trigger.settled({ key });
}

/** A press or a key after the jump is the person at work elsewhere: the caret stays there. */
function watchOperator(key: number): void {
  releaseWatch?.();
  if (typeof document === "undefined") return;
  const cancel = () => settle(key);
  document.addEventListener("pointerdown", cancel, true);
  document.addEventListener("keydown", cancel, true);
  releaseWatch = () => {
    document.removeEventListener("pointerdown", cancel, true);
    document.removeEventListener("keydown", cancel, true);
    releaseWatch = null;
  };
}

/**
 * Puts the caret in the card of a terminal request of this session. Call it before or after the
 * session shows. The jump itself is the caller's.
 */
export function requestSessionTerminalInputFocus(
  sessionId: string,
  requestId?: string,
  now = Date.now()
): void {
  if (sessionId.trim() === "") return;
  sessionTerminalInputFocusStore.trigger.requested({
    sessionId,
    requestId: requestId ?? null,
    until: now + SESSION_TERMINAL_INPUT_FOCUS_LIMIT_MS,
  });
  const request = sessionTerminalInputFocusStore.getSnapshot().context.request;
  if (request !== null) watchOperator(request.key);
}

const OS_WINDOW_SELECTOR = '[data-slot="os-window-surface"]';
const OVERLAY_SELECTOR =
  '[role="dialog"], [role="alertdialog"], [aria-modal="true"], [role="menu"], [role="listbox"]';

/** Whether an open menu, list or dialog that does not hold the card has the focus. */
function focusIsInOtherOverlay(card: HTMLElement): boolean {
  const overlay = card.ownerDocument.activeElement?.closest(OVERLAY_SELECTOR) ?? null;
  return overlay !== null && !overlay.contains(card);
}

/** The answer field, else the card itself when it has no field. */
function focusTarget(card: HTMLElement): HTMLElement {
  return card.querySelector<HTMLElement>("[data-terminal-answer]") ?? card;
}

/**
 * Lands the focus request `key` on `card`. Returns whether the request is finished; `false` keeps
 * it waiting, because the window can still be on its way to the screen.
 */
export function claimSessionTerminalInputFocus(
  key: number,
  card: HTMLElement,
  now = Date.now()
): boolean {
  const request = sessionTerminalInputFocusStore.getSnapshot().context.request;
  if (request?.key !== key) return true;
  if (now > request.until) {
    settle(key);
    return true;
  }
  const frame = card.closest(OS_WINDOW_SELECTOR);
  if (frame !== null && !frame.hasAttribute("data-focused")) return false;
  // The bell that starts the jump gives its focus back when it closes, so the card goes last.
  if (focusIsInOtherOverlay(card)) return false;
  const target = focusTarget(card);
  target.focus({ preventScroll: true });
  if (target.ownerDocument.activeElement !== target) return false;
  card.scrollIntoView?.({ block: "nearest" });
  settle(key);
  return true;
}

/**
 * Whether a new card may take the caret on its own: its window is the focused one, the composer
 * holds no text, and the caret is in no other field. The empty composer of this session is where
 * the caret rests, so it gives the caret away.
 */
export function sessionTerminalInputMayTakeFocus(card: HTMLElement): boolean {
  const page = card.ownerDocument;
  const frame = card.closest(OS_WINDOW_SELECTOR);
  if (frame !== null && !frame.hasAttribute("data-focused")) return false;
  const composer = findSessionFocusTarget(frame ?? page, "composer");
  if (composer !== null && (composer.textContent ?? "").trim() !== "") return false;
  const active = page.activeElement;
  if (active === null || active === page.body) return true;
  if (focusIsInOtherOverlay(card)) return false;
  return composer?.contains(active) === true || !isEditableTarget(active);
}

/** Moves the caret into a card that has just arrived, when nothing speaks against it. */
export function offerSessionTerminalInputFocus(card: HTMLElement): void {
  const field = card.querySelector<HTMLElement>("[data-terminal-answer]");
  if (field !== null && sessionTerminalInputMayTakeFocus(card)) {
    field.focus({ preventScroll: true });
  }
}

/**
 * Whether an answered card may pass the caret on: the caret is still in the card, or nowhere. A
 * pressed button loses the focus when it turns off.
 */
export function sessionTerminalInputMayPassFocus(requestId: string): boolean {
  if (typeof document === "undefined") return false;
  const active = document.activeElement;
  if (active === null || active === document.body) return true;
  const card = active.closest<HTMLElement>("[data-terminal-input-card]");
  return card?.dataset.terminalInputCard === requestId;
}
