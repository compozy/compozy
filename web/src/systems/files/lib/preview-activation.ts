import { openExternalLink } from "./file-preview";

/** How long browsers keep one user activation. */
const ACTIVATION_MS = 5_000;
/** Short enough to open several links of a report in a row. */
const LINK_COOL_DOWN_MS = 1_000;

const LINK_PROTOCOLS: readonly string[] = ["http:", "https:", "mailto:"];

function isActivated(): boolean {
  // An older browser reports nothing, which counts as no activation.
  return navigator.userActivation?.isActive === true;
}

/**
 * Returns a runner for actions that need a real click or key press. A press inside a preview's
 * frame activates the app too, and a timer in the page does not. An action that leaves the
 * activation in place holds back the next one for `coolDownMs`. The runner reports whether the
 * action ran.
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
 * Loads a page again after a click led it to a blocked URL. It runs once for each activation, so a
 * page that always leaves does not load in a loop.
 */
export const recoverBlockedPage = createActivationGuard(ACTIVATION_MS);

/** Opens a link that a preview page asked for. The page is not trusted, so neither is `href`. */
export function openPreviewLink(href: string): void {
  if (!URL.canParse(href)) return;
  const url = new URL(href);
  if (LINK_PROTOCOLS.includes(url.protocol)) runForLink(() => openExternalLink(url.href));
}
