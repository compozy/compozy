import type { WebContents } from "electron";

/** The saved place of a page. It has no form data and no request body. */
export interface PagePosition {
  entries: { url: string; title: string }[];
  index: number;
  scroll_x?: number;
  scroll_y?: number;
}

export function validPagePosition(raw: unknown): raw is PagePosition {
  if (!raw || typeof raw !== "object" || !("entries" in raw) || !("index" in raw)) return false;
  const { entries, index } = raw;
  return (
    Array.isArray(entries) &&
    entries.every(
      entry => entry && typeof entry.url === "string" && typeof entry.title === "string"
    ) &&
    typeof index === "number" &&
    Object.hasOwn(entries, index)
  );
}

/**
 * A webview needs a document before its first address, and Chromium keeps that document in the
 * history. Without this, **Back** from the first page and a restored history show a blank page.
 */
export function dropAttachEntry(guest: WebContents): void {
  guest.on("did-navigate", () => {
    const history = guest.navigationHistory;
    if (history.getActiveIndex() < 1) return;
    // The address of `attachURL`, also from an earlier run of the app.
    if (history.getEntryAtIndex(0).url.startsWith("about:blank#tab="))
      history.removeEntryAtIndex(0);
  });
}

/** Scrolls the restored entry. A redirect, an error page or a blank page keeps its own place. */
function restoreScroll(guest: WebContents, position: PagePosition): void {
  const { scroll_x: left = 0, scroll_y: top = 0 } = position;
  if (!left && !top) return;
  const url = JSON.stringify(position.entries[position.index]?.url);
  const target = JSON.stringify({ left, top, behavior: "instant" });
  guest.once("dom-ready", () => {
    void guest.mainFrame
      .executeJavaScript(`location.href === ${url} && scrollTo(${target})`)
      .catch(() => undefined);
  });
}

/**
 * Gives an empty page its saved history and loads the current entry with GET. Settles when the page
 * has a document: the entry, the error page of Chromium, or a blank page after an entry without a
 * document, such as a download.
 */
export async function restorePage(guest: WebContents, position: PagePosition): Promise<void> {
  const loaded = Promise.withResolvers<boolean>();
  const navigated = () => loaded.resolve(true);
  const failed = (_event: unknown, _code: number, _text: string, _url: string, main: boolean) => {
    if (main) loaded.resolve(true);
  };
  restoreScroll(guest, position);
  guest.on("did-navigate", navigated);
  guest.on("did-fail-provisional-load", failed);
  try {
    // A page state would restore form data, so Chromium gets the address and the title only.
    const entries = position.entries.map(({ url, title }) => ({ url, title }));
    guest.navigationHistory
      .restore({ entries, index: position.index })
      .then(navigated, () => loaded.resolve(false));
    if (await loaded.promise) return;
  } finally {
    guest.off("did-navigate", navigated);
    guest.off("did-fail-provisional-load", failed);
  }
  if (!guest.isDestroyed()) await guest.loadURL("about:blank").catch(() => undefined);
}
