import type { IpcMainEvent, WebContents } from "electron";

import { PRODUCT_ROUTE_CHANNEL, PRODUCT_ROUTES_LISTENING_CHANNEL } from "../product/product-routes";

/**
 * Sends product paths to the shell page, which opens them in its own router. A page load would
 * destroy every Browser guest and discard the state of the shell.
 *
 * A page reports that it listens. A shell from an older runtime never does, and an error page has
 * no shell, so the caller loads the URL for them.
 */
export class ShellRoutes {
  readonly #contents: WebContents;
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
    contents.on("did-navigate", () => {
      this.#listening = false;
    });
    const settled = () => {
      this.#loading = false;
    };
    contents.on("did-finish-load", settled);
    // A load that the page or the operator canceled leaves the current page in place.
    contents.on("did-stop-loading", settled);
  }

  /** Opens `url` in the current page. Returns `false` when only a page load can open it. */
  open(url: string): boolean {
    if (!this.#listening || this.#loading) return false;
    const { pathname, search } = new URL(url);
    this.#contents.send(PRODUCT_ROUTE_CHANNEL, `${pathname}${search}`);
    return true;
  }
}
