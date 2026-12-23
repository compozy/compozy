import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/files";
import { toast } from "@compozy/ui";

import { openExternalLink } from "./file-preview";

/** How long browsers keep one user activation. */
const ACTIVATION_MS = 5_000;
/** Short enough to open several links of a report in a row. */
const LINK_COOL_DOWN_MS = 1_000;

const LINK_PROTOCOLS: readonly string[] = ["http:", "https:", "mailto:"];

const OPEN_LINK_TOAST_ID = "file-preview-open-link";
const HOST_LABEL_LIMIT = 48;

/** The events that the HTML standard counts as activation, whatever the pointer or the key. */
const ACTIVATION_EVENTS = ["pointerdown", "mousedown", "pointerup", "touchend", "keydown"] as const;

// The click that loaded this module came before the listeners, so it counts as an event of now.
let lastAppEventAt = Date.now();

if (typeof window !== "undefined") {
  const listeners = new AbortController();
  const onAppEvent = () => {
    lastAppEventAt = Date.now();
  };
  for (const type of ACTIVATION_EVENTS) {
    // Capture, so that no handler of the app can hide the event.
    window.addEventListener(type, onAppEvent, {
      capture: true,
      passive: true,
      signal: listeners.signal,
    });
  }
  import.meta.hot?.dispose(() => listeners.abort());
}

/**
 * Whether the operator clicked or pressed a key a moment ago, in the app or in one of its frames.
 * It does not tell which: only `appCanBeSource` does.
 */
function isActivated(): boolean {
  // An older browser reports nothing, which counts as no activation.
  return navigator.userActivation?.isActive === true;
}

/**
 * Whether an event in the app's own document can explain the activation. Events inside a preview's
 * frame never reach this document. Focus is no proof, because a page can take it.
 */
function appCanBeSource(): boolean {
  return Date.now() - lastAppEventAt <= ACTIVATION_MS;
}

/**
 * Returns a runner for actions that need an activation. An action that leaves the activation in
 * place holds back the next one for `coolDownMs`. The runner reports whether the action ran.
 */
function createActivationGuard(coolDownMs: number): (action: () => void) => boolean {
  let heldUntil = 0;
  return action => {
    if (!isActivated() || Date.now() < heldUntil) return false;
    action();
    heldUntil = isActivated() ? Date.now() + coolDownMs : 0;
    return true;
  };
}

// A browser consumes the activation when it opens a tab. The desktop app denies the tab and opens
// the URL itself, and then the activation stays: a page can open a few URLs after one click there.
const runForLink = createActivationGuard(LINK_COOL_DOWN_MS);

/**
 * Loads a page again after it went to a blocked URL. It runs once for each activation, so a page
 * that always leaves does not load in a loop. A click in the app counts too, and costs one load.
 */
export const recoverBlockedPage = createActivationGuard(ACTIVATION_MS);

/** The host, or the address of a `mailto:`. A long one keeps its end, which names the owner. */
function hostLabel(url: URL): string {
  const host = url.host || url.pathname;
  return host.length > HOST_LABEL_LIMIT ? `…${host.slice(1 - HOST_LABEL_LIMIT)}` : host;
}

/** Asks the operator. A new request replaces the last one, so a page cannot fill the screen. */
function askToOpen(url: URL): void {
  const locale = getLocale();
  toast.message(m.files_this_page_wants_to_open_host({ host: hostLabel(url) }, { locale }), {
    id: OPEN_LINK_TOAST_ID,
    action: { label: m.files_open({}, { locale }), onClick: () => openExternalLink(url.href) },
  });
}

/**
 * Opens a link that a preview page asked for. The page is not trusted, so neither is `href`: it
 * opens at once only after a click that cannot be one in the app, and never leads to the app.
 */
export function openPreviewLink(href: string): void {
  if (!URL.canParse(href)) return;
  const url = new URL(href);
  if (!LINK_PROTOCOLS.includes(url.protocol) || url.origin === window.location.origin) return;
  if (!isActivated()) return;
  if (appCanBeSource()) askToOpen(url);
  else runForLink(() => openExternalLink(url.href));
}
