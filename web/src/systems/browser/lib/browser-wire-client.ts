import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import { BROWSER_WIRE, type BrowserServerMessageType } from "@/generated/browser-wire";
import { isHostedBrowserMode } from "@/lib/hosted-browser-auth";
import { acquireHostedStreamTicket, appendHostedStreamTicket } from "@/lib/hosted-stream-auth";
import { browserApi } from "../adapters/browser-api";
import { BrowserApiError, browserStreamUrl } from "../adapters/browser-http";
import { browserClientId } from "./browser-client-id";
import { disconnectAfter } from "./browser-closing-pages";
import type {
  BrowserFrameViewport,
  BrowserWireEvent,
  BrowserWireInput,
  FrameMeta,
} from "./browser-wire-messages";
import type { BrowserScope } from "../types";

export type {
  BrowserFrameViewport,
  BrowserPoint,
  BrowserWireEvent,
  BrowserWireInput,
} from "./browser-wire-messages";

export interface StreamDisplay {
  dpr: number;
  cssWidth: number;
  cssHeight: number;
  deviceWidth: number;
  theme?: string;
}
const shownElsewhere = "browser_tab_shown_elsewhere";
export type BrowserStreamState =
  | "connecting"
  | "live"
  | "degraded"
  | "reconnecting"
  | "elsewhere"
  | "error";
export interface BrowserWireOptions {
  scope: BrowserScope;
  tabId: string;
  readOnly: boolean;
  wake?: {
    events: EventTarget;
    visibility: EventTarget & { readonly hidden: boolean };
  };
  onFrame: (
    jpeg: ArrayBuffer,
    signal: AbortSignal,
    viewport?: BrowserFrameViewport
  ) => Promise<void> | void;
  onEvent: (event: BrowserWireEvent) => void;
  onTabMissing?: () => void;
  onStatus: (state: BrowserStreamState, reason?: string) => void;
}

export function browserStreamError(message?: string, locale: Locale = getLocale()) {
  return message && !/agent:|sess-/i.test(message)
    ? message
    : m.browser_browser_action_failed({}, { locale });
}

function parseEvent(data: string): BrowserWireEvent | undefined {
  const event: unknown = JSON.parse(data);
  if (
    !event ||
    typeof event !== "object" ||
    !("type" in event) ||
    !BROWSER_WIRE.server.includes(event.type as BrowserServerMessageType)
  )
    return;
  return event as BrowserWireEvent;
}

/** The abort reason of a picture that only a new size replaces. The keyboard stays on the page. */
export const PAGE_RESIZED = "page_resized";

export class BrowserWireClient {
  private socket?: WebSocket;
  private controller?: AbortController;
  private retry?: ReturnType<typeof setTimeout>;
  private failures = 0;
  private paused = false;
  private loading = false;
  private dialogOpen = false;
  private fps?: number;
  private display?: StreamDisplay;
  private buttonHeld = false;
  private displayWaits = false;
  private supportsDisplay = false;
  private awaitingControl = false;
  private onScreen = { on_screen: false, focused: false };
  private offScreen = false;
  /** Ends the wait for the next connection. */
  private resume?: () => void;
  private supportsOnScreen = false;
  private painted = false;
  private supportsResizeKeys = false;
  /** The operator saw this document, so its keys do not wait for a picture of the new size. */
  private keysReady = false;
  private paint = new AbortController();
  private meta?: FrameMeta;
  private viewport?: BrowserFrameViewport;
  private revision = 0;
  private scale?: number;
  private watchdog?: ReturnType<typeof setTimeout>;

  setDisplay(next: StreamDisplay) {
    const last = this.display;
    if (
      last?.cssWidth === next.cssWidth &&
      last.cssHeight === next.cssHeight &&
      last.dpr === next.dpr &&
      last.deviceWidth === next.deviceWidth &&
      last.theme === next.theme
    )
      return;
    this.display = next;
    this.displayWaits = true;
    this.flushDisplay();
  }
  /**
   * A new size ends the picture and its input, so it waits until the operator releases the button.
   * A page with an open dialog does not answer a new size.
   */
  private flushDisplay() {
    if (!this.displayWaits || this.buttonHeld || this.dialogOpen) return;
    this.displayWaits = false;
    this.publishDisplay();
  }
  /**
   * Tells the daemon whether this client shows the page, and whether the operator works in it.
   * Only a focused client gets what the page copies. The end of the stream clears both.
   * A new connection wakes a sleeping page, so a lost stream waits until the page is on screen.
   */
  setOnScreen(shown: boolean, inFocus: boolean) {
    const returns = shown && this.offScreen;
    this.offScreen = !shown;
    if (returns) this.resume?.();
    const next = { on_screen: shown, focused: shown && inFocus };
    if (next.on_screen === this.onScreen.on_screen && next.focused === this.onScreen.focused)
      return;
    this.onScreen = next;
    void this.publishOnScreen();
  }
  private async publishOnScreen() {
    const signal = this.controller?.signal;
    if (!this.supportsOnScreen || !signal) return;
    const client_id = await browserClientId();
    if (!signal.aborted) this.send({ type: "on_screen", client_id, ...this.onScreen });
  }
  private publishDisplay() {
    const display = this.display;
    if (!display) return;
    this.sendDisplay();
    this.send({ type: "frame_cap", max_width: display.deviceWidth, max_fps: this.fps });
  }
  private sendDisplay() {
    const display = this.display;
    if (display && this.supportsDisplay) {
      this.invalidatePaint({ resized: true });
      this.send({
        type: "display",
        dpr: display.dpr,
        css_width: display.cssWidth,
        css_height: display.cssHeight,
        theme: display.theme,
      });
    }
  }
  private invalidatePaint({ paused = this.paused, resized = false } = {}) {
    const keepsKeys = resized && this.supportsResizeKeys;
    this.paint.abort(keepsKeys ? PAGE_RESIZED : undefined);
    this.paint = new AbortController();
    this.painted = false;
    if (!keepsKeys) this.keysReady = false;
    this.paused = paused;
    this.watch();
  }
  private watch() {
    clearTimeout(this.watchdog);
    const signal = this.controller?.signal;
    if (this.paused || !signal || signal.aborted || this.socket?.readyState !== WebSocket.OPEN)
      return;
    this.watchdog = setTimeout(() => {
      this.send({ type: "probe" });
      this.watchdog = setTimeout(() => this.reconnect(signal), 3000);
    }, 10000);
  }
  constructor(private readonly options: BrowserWireOptions) {}

  start(options?: { takeover: true }) {
    this.close();
    this.failures = 0;
    this.options.onStatus("connecting");
    void this.connect(options?.takeover);
  }
  close() {
    this.resume = undefined;
    clearTimeout(this.retry);
    clearTimeout(this.watchdog);
    this.controller?.abort();
    this.paint.abort();
    this.paint = new AbortController();
    this.painted = false;
    this.keysReady = false;
    this.supportsResizeKeys = false;
    this.meta = undefined;
    this.viewport = undefined;
    this.revision = 0;
    this.scale = undefined;
    this.supportsDisplay = false;
    this.supportsOnScreen = false;
    this.awaitingControl = false;
    this.buttonHeld = false;
    this.displayWaits = false;
    this.socket?.close();
    this.socket = undefined;
  }
  /** Keeps only the control of a page that closes. Nothing more goes to it or comes from it. */
  closeAfter(close: Promise<unknown>) {
    const socket = this.socket;
    if (socket?.readyState === WebSocket.OPEN) {
      this.send({ type: "pause" });
      this.socket = undefined;
      disconnectAfter(close, socket);
    }
    this.close();
  }
  send(input: BrowserWireInput): boolean {
    // The button is up, also when the page cannot get this message.
    if (input.type === "mouse" && !input.buttons) this.releaseButton();
    const socket = this.socket;
    if (!socket || socket.readyState !== WebSocket.OPEN) return false;
    if (this.options.readOnly && !BROWSER_WIRE.read.some(kind => kind === input.type)) return false;
    if (socket.bufferedAmount > BROWSER_WIRE.limits.max_buffered_bytes) {
      socket.close(4000, "Backpressure");
      return false;
    }
    const pageInput =
      ["mouse", "wheel", "text", "key"].includes(input.type) ||
      // A reader gets no frames. The daemon checks its wheel against the page of this moment.
      (input.type === "passive_action" && input.action === "wheel" && !this.options.readOnly);
    const ready = this.painted || (this.keysReady && ["text", "key"].includes(input.type));
    if (pageInput && (!ready || this.paused)) return false;
    const stamp = pageInput ? this.meta : undefined;
    socket.send(
      JSON.stringify(
        stamp ? { ...input, revision: stamp.revision, generation: stamp.generation } : input
      )
    );
    // Only a press on the page has a release that is sure to follow.
    if (input.type === "mouse" && input.action === "mousePressed") this.buttonHeld = true;
    return true;
  }
  private releaseButton() {
    this.buttonHeld = false;
    if (!this.displayWaits) return;
    // This release, and the buttons and keys that end with it in the same task, go first.
    queueMicrotask(() => this.flushDisplay());
  }
  pause(paused: boolean) {
    if (paused === this.paused) return;
    this.invalidatePaint({ paused });
    this.releaseButton();
    if (paused || !this.awaitingControl) this.send({ type: paused ? "pause" : "resume" });
  }
  /** The daemon sends no picture while the page loads. The end of the load starts the wait for it. */
  setLoading(loading: boolean) {
    if (loading === this.loading) return;
    this.loading = loading;
    this.watch();
  }
  /** An open dialog stops the pictures too. The connection stays while the daemon answers. */
  setDialogOpen(open: boolean) {
    if (open === this.dialogOpen) return;
    this.dialogOpen = open;
    this.watch();
    this.flushDisplay();
  }
  setFrameCap(fps: number) {
    if (!Number.isFinite(fps)) return;
    this.fps = Math.max(0, Math.min(60, Math.round(fps)));
    this.send({ type: "frame_cap", max_fps: this.fps });
  }
  private reconnect(signal: AbortSignal) {
    if (signal.aborted) return;
    this.close();
    const delay = Math.min(15000, 400 * 2 ** this.failures++);
    this.options.onStatus(this.offScreen ? "connecting" : "reconnecting");
    // Only listen while a retry is pending. A burst of wake events spends one ticket.
    this.controller = new AbortController();
    const wake = this.controller;
    const retry = () => {
      if (wake.signal.aborted || this.offScreen) return;
      this.resume = undefined;
      wake.abort();
      clearTimeout(this.retry);
      void this.connect();
    };
    const resume = () => {
      this.failures = 0;
      retry();
    };
    this.resume = resume;
    const events = this.options.wake?.events ?? globalThis.window;
    const visibility = this.options.wake?.visibility ?? globalThis.document;
    for (const name of ["focus", "online", "pageshow"]) {
      events?.addEventListener(name, resume, { signal: wake.signal });
    }
    visibility?.addEventListener(
      "visibilitychange",
      () => {
        if (!visibility.hidden) resume();
      },
      { signal: wake.signal }
    );
    this.retry = setTimeout(retry, delay);
  }
  private showElsewhere() {
    this.close();
    this.options.onStatus("elsewhere");
  }
  private async connect(takeover = false) {
    const { scope, tabId, readOnly, onStatus } = this.options;
    this.controller = new AbortController();
    const { signal } = this.controller;
    try {
      const { ticket } = await browserApi.attachTicket(
        scope,
        tabId,
        readOnly ? { mode: "read" } : { mode: "operate", ...(takeover && { takeover }) },
        signal
      );
      if (signal.aborted) return;
      let url = browserStreamUrl(scope, tabId, ticket);
      // Receive the daemon's capabilities and apply the display before the first capture.
      this.awaitingControl = this.display !== undefined;
      const initiallyPaused = this.paused;
      if (initiallyPaused || this.awaitingControl) url += "&paused=true";
      if (isHostedBrowserMode())
        url = appendHostedStreamTicket(url, await acquireHostedStreamTicket(url, signal));
      if (signal.aborted) return;
      const socket = new WebSocket(url);
      this.socket = socket;
      this.listen(socket, signal, initiallyPaused);
    } catch (error) {
      if (signal.aborted) return;
      if (error instanceof BrowserApiError && error.code === shownElsewhere) {
        this.showElsewhere();
        return;
      }
      if (error instanceof BrowserApiError && [400, 401, 403, 404, 410].includes(error.status)) {
        onStatus("error", browserStreamError(error.message, getLocale()));
        if (error.status === 404 || error.status === 410) this.options.onTabMissing?.();
      } else this.reconnect(signal);
    }
  }
  private listen(socket: WebSocket, signal: AbortSignal, initiallyPaused: boolean) {
    const { onStatus, onEvent, onFrame } = this.options;
    socket.binaryType = "arraybuffer";
    socket.onopen = () => {
      if (signal.aborted) return;
      this.watch();
      if (this.paused) this.send({ type: "pause" });
      else if (initiallyPaused && !this.awaitingControl) this.send({ type: "resume" });
      if (this.display) this.publishDisplay();
      else if (this.fps !== undefined) this.send({ type: "frame_cap", max_fps: this.fps });
    };
    socket.onclose = event => {
      if (signal.aborted) return;
      if (event.reason === shownElsewhere) this.showElsewhere();
      else this.reconnect(signal);
    };
    socket.onerror = () => {
      if (!signal.aborted) socket.close();
    };
    // Preserve the server's FIFO, including the empty RTT probes.
    let queue = Promise.resolve();
    let outstanding = 0;
    socket.onmessage = ({ data }: MessageEvent<unknown>) => {
      if (signal.aborted) return;
      if (data instanceof ArrayBuffer) {
        if (
          ++outstanding > BROWSER_WIRE.limits.max_in_flight + 1 ||
          data.byteLength > BROWSER_WIRE.limits.max_buffered_bytes
        ) {
          this.reconnect(signal);
          return;
        }
        const paint = this.paint.signal;
        const viewport = this.viewport;
        queue = queue.then(async () => {
          if (signal.aborted) return;
          try {
            if (paint.aborted || this.paused) return;
            if (data.byteLength) {
              await onFrame(data, paint, viewport);
              if (paint.aborted || signal.aborted) return;
              this.painted = true;
              this.keysReady = true;
              this.failures = 0;
              onStatus("live");
            }
            if (this.painted || this.loading || this.dialogOpen) this.watch();
          } catch {
            if (!paint.aborted && !signal.aborted) {
              this.painted = false;
              this.keysReady = false;
              this.watch();
              onStatus(
                "degraded",
                m.browser_the_last_frame_could_not_be_displayed({}, { locale: getLocale() })
              );
            }
          } finally {
            outstanding--;
            if (!signal.aborted) this.send({ type: "ack" });
          }
        });
        return;
      }
      if (typeof data !== "string") return;
      try {
        const event = parseEvent(data);
        if (!event) return;
        if (event.type === "control") {
          if (event.features?.includes("resize_keys")) this.supportsResizeKeys = true;
          if (event.features?.includes("display") && !this.supportsDisplay) {
            this.supportsDisplay = true;
            if (this.dialogOpen) this.displayWaits = true;
            else this.sendDisplay();
          }
          if (event.features?.includes("on_screen") && !this.supportsOnScreen) {
            this.supportsOnScreen = true;
            void this.publishOnScreen();
          }
          if (this.awaitingControl) {
            this.awaitingControl = false;
            if (!this.paused) this.send({ type: "resume" });
          }
        }
        if (event.type === "navigation") this.invalidatePaint();
        if (event.type === "viewport") {
          if (event.revision !== undefined && event.revision < this.revision) return;
          // The preview keeps its configured size. Input follows the page in CSS pixels.
          const { viewport, width, height, zoom } = event;
          const page = width && height ? { ...viewport, width, height } : viewport;
          this.viewport = zoom ? { ...page, zoom } : page;
          this.revision = event.revision ?? 0;
          this.scale = event.scale;
          this.invalidatePaint({ resized: true });
        }
        if (event.type === "frame_meta") {
          const previous = this.meta;
          const resized = event.generation === previous?.generation;
          if (
            (this.revision > 0 && event.revision !== this.revision) ||
            (this.scale !== undefined && event.scale !== this.scale) ||
            (previous && event.generation < previous.generation)
          ) {
            this.invalidatePaint({ resized });
            this.paint.abort();
            return;
          }
          if (
            this.paint.signal.aborted ||
            (previous &&
              (event.revision !== previous.revision ||
                event.generation !== previous.generation ||
                event.scale !== previous.scale))
          )
            this.invalidatePaint({ resized });
          this.meta = event;
          return;
        }
        // Keep the page interactive after a stale answer, a refused copy or a repainted display.
        if (
          event.type === "error" &&
          event.code !== "browser_stale_ref" &&
          event.code !== "browser_result_too_large" &&
          (event.code !== "browser_display_failed" || !this.painted)
        ) {
          onStatus("degraded", browserStreamError(event.message || event.code, getLocale()));
        }
        onEvent(event);
      } catch {
        onStatus(
          "degraded",
          m.browser_the_browser_sent_an_invalid_message({}, { locale: getLocale() })
        );
      }
    };
  }
}
