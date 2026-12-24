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
 * Lets the debugger reach a page that has no document. While a DevTools window or another debugger
 * looks for targets, Chromium makes the debugger endpoint of a page before the page has a renderer.
 * Only the end of a navigation connects them. Without it, no command of the daemon gets a reply, and
 * the daemon never sends the position. This navigation ends before its commit, so the history of the
 * page stays empty and Chromium can still restore the saved one.
 */
export function connectEmptyPage(guest: WebContents): void {
  void guest.loadURL("data:,").catch(() => undefined);
  guest.stop();
}

/**
 * A webview needs a document before its first address, and Chromium keeps that document in the
 * history. Without this, **Back** from the first page and a restored history show a blank page.
 */
export function dropAttachEntry(guest: WebContents): void {
  const drop = () => {
    const history = guest.navigationHistory;
    if (history.getActiveIndex() < 1) return;
    // The address of `attachURL`, also from an earlier run of the app.
    if (history.getEntryAtIndex(0).url.startsWith("about:blank#tab="))
      history.removeEntryAtIndex(0);
  };
  guest.on("did-navigate", drop);
  // The first page can be an error page, and Electron reports it only with this event.
  guest.on("did-fail-provisional-load", drop);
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
 * Gives an empty page its saved history and loads the current entry with GET. The page then has a
 * document: the entry, the error page of Chromium, or a blank page after an entry without a
 * document, such as a download.
 */
export class PageRestore {
  /** Set until the page has a document. */
  ready: Promise<void> | undefined;
  readonly #guest: WebContents;
  /** The step that makes or ends the navigation of Chromium to the saved entry. */
  #step: "restore" | "reload" | undefined;

  constructor(guest: WebContents) {
    this.#guest = guest;
  }

  start(position: PagePosition): void {
    const ready = this.#load(position).finally(() => {
      this.ready = undefined;
    });
    this.ready = ready;
  }

  /**
   * Tells if an event of the main session belongs to the navigation that the reload replaces. The
   * daemon must see one navigation: the end of its request would remove **Stop** from the toolbar.
   */
  hides(method: string): boolean {
    if (this.#step === "restore") return method.startsWith("Network.");
    return this.#step === "reload" && method === "Network.loadingFailed";
  }

  async #load(position: PagePosition): Promise<void> {
    const guest = this.#guest;
    const loaded = Promise.withResolvers<boolean>();
    const navigated = () => loaded.resolve(true);
    const failed = (_event: unknown, _code: number, _text: string, _url: string, main: boolean) => {
      if (main) loaded.resolve(true);
    };
    // Chromium reports this only after the last navigation, not when one replaces another.
    const ended = () => loaded.resolve(false);
    restoreScroll(guest, position);
    guest.on("did-navigate", navigated);
    guest.on("did-fail-provisional-load", failed);
    guest.on("did-stop-loading", ended);
    guest.on("destroyed", ended);
    try {
      this.#navigate(position).then(navigated, error => {
        // Another navigation took the place of this one, and its end decides.
        if (error?.code !== "ERR_ABORTED") ended();
      });
      if (await loaded.promise) return;
    } finally {
      guest.off("did-navigate", navigated);
      guest.off("did-fail-provisional-load", failed);
      guest.off("did-stop-loading", ended);
      guest.off("destroyed", ended);
    }
    if (!guest.isDestroyed()) await guest.loadURL("about:blank").catch(() => undefined);
  }

  #navigate({ entries: saved, index }: PagePosition): Promise<void> {
    const guest = this.#guest;
    // A page state would restore form data, so Chromium gets the address and the title only.
    const entries = saved.map(({ url, title }) => ({ url, title }));
    try {
      this.#step = "restore";
      const restored = guest.navigationHistory.restore({ entries, index });
      // Chromium loads a restored entry and its files from the cache, also when they are old. A
      // reload in the same tick replaces that load before its request, and asks the server.
      this.#step = "reload";
      if (/^https?:/iu.test(entries[index]?.url ?? "")) guest.reload();
      return restored;
    } finally {
      this.#step = undefined;
    }
  }
}
