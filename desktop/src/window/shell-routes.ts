import type { IpcMainEvent, WebContents } from "electron";

import { PRODUCT_ROUTE_CHANNEL, PRODUCT_ROUTES_LISTENING_CHANNEL } from "../product/product-routes";

/** Chromium's code for a load that another load or the operator replaced. The page stays. */
const LOAD_ABORTED = -3;

/** What the window holds: a page of the runtime, an error page, or no renderer after a crash. */
export type ShellDocument = "page" | "failed" | "gone";

/**
 * Follows the document of the product window. It sends product paths to the shell page, which opens
 * them in its own router. A page load would destroy every Browser guest and discard the state of
 * the shell.
 *
 * A page reports that it listens. A shell from an older runtime never does, and an error page has
 * no shell, so the caller loads the URL for them.
 */
export class ShellRoutes {
  readonly #contents: WebContents;
  #document: ShellDocument = "page";
  #listening = false;
  /** A page load is in flight: the current page can go before it opens a route. */
  #loading = false;

  constructor(contents: WebContents, fromShell: (event: IpcMainEvent) => boolean) {
    this.#contents = contents;
    contents.ipc.on(PRODUCT_ROUTES_LISTENING_CHANNEL, (event, listening: unknown) => {
      if (fromShell(event)) this.#listening = listening === true;
    });
    contents.on("did-start-navigation", event => {
      if (event.isMainFrame && !event.isSameDocument) this.#loading = true;
    });
    contents.on("did-navigate", (_event, _url, status) => {
      this.#replaceDocument(status >= 400 ? "failed" : "page");
    });
    contents.on("did-fail-load", (_event, code, _description, _url, isMainFrame) => {
      if (isMainFrame && code !== LOAD_ABORTED) this.#replaceDocument("failed");
    });
    contents.on("render-process-gone", () => this.#replaceDocument("gone"));
    const settled = () => {
      this.#loading = false;
    };
    contents.on("did-finish-load", settled);
    // A load that the page or the operator canceled leaves the current page in place.
    contents.on("did-stop-loading", settled);
  }

  /** Electron reports the end of a load for an error page too, so only this tells them apart. */
  get document(): ShellDocument {
    return this.#document;
  }

  /** Opens `url` in the current page. Returns `false` when only a page load can open it. */
  open(url: string): boolean {
    if (!this.#listening || this.#loading) return false;
    const { pathname, search } = new URL(url);
    this.#contents.send(PRODUCT_ROUTE_CHANNEL, `${pathname}${search}`);
    return true;
  }

  #replaceDocument(document: ShellDocument): void {
    this.#document = document;
    this.#listening = false;
  }
}
