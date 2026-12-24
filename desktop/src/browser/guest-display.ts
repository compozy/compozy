import type { WebContents } from "electron";

import type { PageSize } from "./window-moves";

interface DisplayHost {
  closed: () => boolean;
  devTools: () => boolean;
  report: (size: { width: number; height: number }) => void;
}

/** The size and the zoom of a page. In Fill, the page has the size of its place in the window. */
export class GuestDisplay {
  readonly #guest: WebContents;
  readonly #host: DisplayHost;
  #size = "";
  #reporting = false;
  #resized = false;
  #nativeFill = true;
  #zoom: number | undefined;
  #lastMetrics: Record<string, unknown> | undefined;
  #held: PageSize | undefined;

  constructor(guest: WebContents, host: DisplayHost) {
    this.#guest = guest;
    this.#host = host;
    guest.on("did-navigate", () => {
      if (this.#zoom !== undefined) this.report();
    });
  }

  report() {
    if (this.#host.closed() || this.#host.devTools() || !this.#nativeFill) return;
    if (this.#reporting) {
      this.#resized = true;
      return;
    }
    this.#reporting = true;
    void this.#guest.debugger
      .sendCommand("Page.getLayoutMetrics")
      .then(({ cssLayoutViewport }) => {
        if (!cssLayoutViewport || this.#host.closed() || !this.#nativeFill) return;
        const { clientWidth: width, clientHeight: height } = cssLayoutViewport;
        if (
          !Number.isSafeInteger(width) ||
          !Number.isSafeInteger(height) ||
          width < 100 ||
          height < 100
        )
          return;
        const key = width + "x" + height;
        if (this.#size === key) return;
        this.#size = key;
        this.#host.report({ width, height });
      })
      .catch(() => {
        this.#size = "";
      })
      .finally(() => {
        this.#reporting = false;
        if (this.#resized) {
          this.#resized = false;
          this.report();
        }
      });
  }

  async set(fill: boolean, zoom: number) {
    if (this.#host.closed()) return;
    // The daemon can receive the initial resize before it creates the viewport.
    // The first display update comes from the ready tab and confirms its size.
    if (this.#zoom === undefined) this.#size = "";
    if (this.#zoom !== zoom) {
      this.#guest.setZoomFactor(zoom);
      this.#zoom = zoom;
    }
    if (this.#nativeFill === fill) {
      this.report();
      return;
    }
    this.#nativeFill = fill;
    this.#size = "";
    if (this.#lastMetrics) await this.setMetrics(this.#lastMetrics);
    else this.report();
  }

  /** Sets the size again in a new debugger session. A held size ended with the earlier session. */
  async restore() {
    this.#held = undefined;
    if (this.#lastMetrics) await this.setMetrics(this.#lastMetrics);
  }

  keepZoom() {
    if (!this.#host.closed() && this.#zoom !== undefined) this.#guest.setZoomFactor(this.#zoom);
  }

  /** Keeps this size, also when Chromium gives another size to the page. Only Fill needs it. */
  hold(size: PageSize) {
    if (this.#host.closed() || this.#host.devTools() || !this.#fills()) return;
    if (this.#held?.width === size.width && this.#held.height === size.height) return;
    this.#held = size;
    void this.#applyFill().catch(() => {
      // The page can close, or DevTools can take the debugger.
    });
  }

  free() {
    if (!this.#held) return;
    this.#held = undefined;
    if (this.#host.closed() || this.#host.devTools()) return;
    void this.#applyFill().catch(() => {
      // The debugger detached, and Chromium removed the held size with it.
    });
  }

  #fills() {
    return this.#nativeFill && !this.#lastMetrics?.mobile;
  }

  async #applyFill() {
    const result = await this.#sendFill();
    this.report();
    return result;
  }

  #sendFill(): Promise<unknown> {
    const debug = this.#guest.debugger;
    return this.#held
      ? debug.sendCommand("Emulation.setDeviceMetricsOverride", {
          ...this.#held,
          mobile: false,
          deviceScaleFactor: 0,
          // Chromium keeps the size of the view, which the shell sets.
          dontSetVisibleSize: true,
        })
      : debug.sendCommand("Emulation.clearDeviceMetricsOverride");
  }

  async setMetrics(params: Record<string, unknown>) {
    this.#lastMetrics = params;
    if (this.#fills()) return this.#applyFill();
    this.#held = undefined;
    return this.#guest.debugger.sendCommand("Emulation.setDeviceMetricsOverride", {
      ...params,
      deviceScaleFactor: 0,
    });
  }

  async clearMetrics(send: () => Promise<unknown>) {
    // The renderer can switch to Fill before the main frame acknowledges the clear.
    this.#lastMetrics = undefined;
    // An agent or the toolbar can select Fill again while a move holds the size.
    const result = await (this.#held ? this.#sendFill() : send());
    // Another client can set its own size for the page. The daemon needs the size of this guest.
    this.#size = "";
    this.report();
    return result;
  }
}
