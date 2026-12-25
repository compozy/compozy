/** What had focus when each popup opened, then what had focus when the popup around it opened. */
const openersByPopup = new WeakMap<Element, readonly HTMLElement[]>();

/** The openers of a popup that left the document with focus, until something takes focus. */
let abandonedOpeners: readonly HTMLElement[] = [];

function forgetAbandonedOpeners(): void {
  abandonedOpeners = [];
}

/** The element that has focus now, then the openers of the popup that contains it. */
export function focusedOpeners(): readonly HTMLElement[] {
  const { activeElement, body } = document;
  // Without an exit animation, a menu leaves with its pressed item before the dialog mounts.
  if (!(activeElement instanceof HTMLElement) || activeElement === body) return abandonedOpeners;
  for (let node: Element | null = activeElement; node; node = node.parentElement) {
    const openers = openersByPopup.get(node);
    if (openers) return [activeElement, ...openers];
  }
  return [activeElement];
}

/** Remembers the openers of a popup in the document. Call the result when the popup leaves. */
export function registerPopupOpeners(popup: Element, openers: readonly HTMLElement[]): () => void {
  openersByPopup.set(popup, openers);
  return () => {
    const { activeElement, body } = document;
    if (activeElement !== body && !popup.contains(activeElement)) return;
    abandonedOpeners = openers;
    document.addEventListener("focusin", forgetAbandonedOpeners, { once: true });
  };
}

/**
 * Where focus returns when `popup` closes. A menu item that opened a dialog leaves the document
 * with its menu, so the nearest opener that remains is the trigger of the menu.
 */
export function connectedPopupOpener(popup: Element | null): HTMLElement | undefined {
  if (!popup) return undefined;
  return openersByPopup.get(popup)?.find(opener => opener.isConnected);
}
