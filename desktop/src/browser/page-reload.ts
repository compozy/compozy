import type { WebContents } from "electron";

const request = "Network.requestWillBeSent";

interface DocumentRequest {
  type?: string;
  loaderId?: string;
  request?: { method?: string };
}

/**
 * Reloads the page of one webview. `Page.reload` of the debugger cannot: for a guest, Chromium
 * reloads the page that contains it, and that is the CompozyOS window.
 */
export class PageReload {
  readonly #guest: WebContents;
  /** The loaders of the documents that a form submission made. */
  readonly #posts = new Set<string>();
  #document = "";

  constructor(guest: WebContents) {
    this.#guest = guest;
  }

  /** Reads an event of the main session. */
  observe(method: string, params: DocumentRequest): void {
    if (method !== request || params.type !== "Document" || !params.loaderId) return;
    // A redirect reports the loader again, and it can change a POST into a GET.
    if (params.request?.method === "POST") this.#posts.add(params.loaderId);
    else this.#posts.delete(params.loaderId);
  }

  documentChanged(loader: string): void {
    this.#document = loader;
  }

  /**
   * Starts the reload. The events of the page tell when it ends, as for `Page.reload`. The daemon
   * sends null for a command without parameters.
   */
  start(params: { ignoreCache?: unknown } | null | undefined): void {
    const guest = this.#guest;
    if (this.#posts.has(this.#document)) {
      // Chromium asks before it sends a form again. Electron has no such dialog, so `reload` does
      // nothing here. The address loads without the form, as a saved page does.
      void guest.debugger
        .sendCommand("Page.navigate", { url: guest.getURL() })
        .catch(() => undefined);
    } else if (params?.ignoreCache === true) guest.reloadIgnoringCache();
    else guest.reload();
  }
}
