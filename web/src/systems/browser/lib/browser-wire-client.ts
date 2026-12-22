import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import { BROWSER_WIRE, type BrowserServerMessageType } from "@/generated/browser-wire";
import { isHostedBrowserMode } from "@/lib/hosted-browser-auth";
import { acquireHostedStreamTicket, appendHostedStreamTicket } from "@/lib/hosted-stream-auth";
import { browserApi } from "../adapters/browser-api";
import { BrowserApiError, browserStreamUrl } from "../adapters/browser-http";
import { browserClientId } from "./browser-client-id";
import type { BrowserScope, BrowserTab, BrowserControl, BrowserViewport } from "../types";

export interface StreamDisplay {
  dpr: number;
  cssWidth: number;
  cssHeight: number;
  deviceWidth: number;
  theme?: string;
}
type FrameMeta = { revision: number; generation: number; scale: number };
export type BrowserFrameViewport = BrowserViewport & { zoom?: number };
export type BrowserPoint = { x: number; y: number };
export type BrowserWireInput =
  | { type: "ack" | "pause" | "resume" | "probe" | "take_control" | "release_control" }
  | { type: "display"; dpr: number; css_width: number; css_height: number; theme?: string }
  | { type: "frame_cap"; max_fps?: number; max_width?: number; max_quality?: number }
  | ({
      type: "mouse";
      action: "mouseMoved" | "mousePressed" | "mouseReleased";
      button: string;
      buttons: number;
      clickCount: number;
      modifiers: number;
    } & BrowserPoint)
  | ({ type: "wheel"; deltaX: number; deltaY: number; modifiers: number } & BrowserPoint)
  | {
      type: "key";
      action: "rawKeyDown" | "keyUp" | "keyDown";
      key: string;
      code: string;
      windowsVirtualKeyCode?: number;
      text: string;
      modifiers: number;
    }
  | { type: "text"; text: string }
  | { type: "on_screen"; client_id: string; on_screen: boolean; focused: boolean }
  | { type: "resize"; width: number; height: number }
  | { type: "navigate"; url: string }
  | {
      type: "dialog";
      dialog_id: string;
      document_gen: number;
      accept: boolean;
      prompt_text?: string;
      username?: string;
      password?: string;
    }
  | ({ type: "select_menu"; selector?: string } & (
      | { index: number; value?: string }
      | { value: string; index?: number }
    ));

export type BrowserWireEvent =
  | ({ type: "control"; features?: string[] } & BrowserControl)
  | {
      type: "viewport";
      viewport: BrowserViewport;
      width?: number;
      height?: number;
      revision?: number;
      scale?: number;
      zoom?: number;
    }
  | ({ type: "frame_meta" } & FrameMeta)
  | { type: "navigation" }
  | { type: "annotation_ended"; annotation_session_id: string; document_seq: number }
  | { type: "cursor"; css: string }
  | { type: "pointer"; x?: number; y?: number; active?: boolean; owner?: string; action?: string }
  | { type: "dialog"; dialog: BrowserTab["pending_dialog"] }
  | ({ type: "file_chooser" } & BrowserTab["pending_file_choosers"][number])
  | {
      type: "select_menu";
      options: { label: string; value?: string; disabled?: boolean; selected?: boolean }[];
      selector?: string;
      x?: number;
      y?: number;
    }
  | { type: "download"; filename: string; download_id?: string; doc_id?: string }
  | { type: "popup"; url: string; tab_id?: string; opener_tab_id?: string }
  | { type: "clipboard"; text: string }
  | { type: "login_request" | "host_setup" | "error"; message?: string; code?: string };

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

export class BrowserWireClient {
  private socket?: WebSocket;
  private controller?: AbortController;
  private retry?: ReturnType<typeof setTimeout>;
  private failures = 0;
  private paused = false;
  private fps?: number;
  private display?: StreamDisplay;
  private supportsDisplay = false;
  private awaitingControl = false;
  private onScreen = { on_screen: false, focused: false };
  private supportsOnScreen = false;
  private painted = false;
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
    this.publishDisplay();
  }
  /**
   * Tells the daemon whether this client shows the page, and whether the operator works in it.
   * Only a focused client gets what the page copies. The end of the stream clears both.
   */
  setOnScreen(shown: boolean, inFocus: boolean) {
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
      this.invalidatePaint();
      this.send({
        type: "display",
        dpr: display.dpr,
        css_width: display.cssWidth,
        css_height: display.cssHeight,
        theme: display.theme,
      });
    }
  }
  private invalidatePaint(paused = this.paused) {
    this.paint.abort();
    this.paint = new AbortController();
    this.painted = false;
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
    clearTimeout(this.retry);
    clearTimeout(this.watchdog);
    this.controller?.abort();
    this.paint.abort();
    this.paint = new AbortController();
    this.painted = false;
    this.meta = undefined;
    this.viewport = undefined;
    this.revision = 0;
    this.scale = undefined;
    this.supportsDisplay = false;
    this.supportsOnScreen = false;
    this.awaitingControl = false;
    this.socket?.close();
    this.socket = undefined;
  }
  send(input: BrowserWireInput): boolean {
    const socket = this.socket;
    if (!socket || socket.readyState !== WebSocket.OPEN) return false;
    if (this.options.readOnly && !BROWSER_WIRE.read.some(kind => kind === input.type)) return false;
    if (socket.bufferedAmount > BROWSER_WIRE.limits.max_buffered_bytes) {
      socket.close(4000, "Backpressure");
      return false;
    }
    const pageInput = ["mouse", "wheel", "text", "key"].includes(input.type);
    if (pageInput && (!this.painted || this.paused)) return false;
    const stamp = pageInput ? this.meta : undefined;
    socket.send(
      JSON.stringify(
        stamp ? { ...input, revision: stamp.revision, generation: stamp.generation } : input
      )
    );
    return true;
  }
  pause(paused: boolean) {
    if (paused === this.paused) return;
    this.invalidatePaint(paused);
    if (paused || !this.awaitingControl) this.send({ type: paused ? "pause" : "resume" });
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
    this.options.onStatus("reconnecting");
    // Only listen while a retry is pending. A burst of wake events spends one ticket.
    this.controller = new AbortController();
    const wake = this.controller;
    const retry = () => {
      if (wake.signal.aborted) return;
      wake.abort();
      clearTimeout(this.retry);
      void this.connect();
    };
    const resume = () => {
      this.failures = 0;
      retry();
    };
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
              this.failures = 0;
              onStatus("live");
            }
            if (this.painted) this.watch();
          } catch {
            if (!paint.aborted && !signal.aborted) {
              this.painted = false;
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
          if (event.features?.includes("display") && !this.supportsDisplay) {
            this.supportsDisplay = true;
            this.sendDisplay();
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
          this.invalidatePaint();
        }
        if (event.type === "frame_meta") {
          const previous = this.meta;
          if (
            (this.revision > 0 && event.revision !== this.revision) ||
            (this.scale !== undefined && event.scale !== this.scale) ||
            (previous && event.generation < previous.generation)
          ) {
            this.invalidatePaint();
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
            this.invalidatePaint();
          this.meta = event;
          return;
        }
        // Keep the replacement dialog or an already repainted display interactive.
        if (
          event.type === "error" &&
          event.code !== "browser_stale_ref" &&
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
