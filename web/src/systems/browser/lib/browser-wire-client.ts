import { BROWSER_WIRE, type BrowserServerMessageType } from "@/generated/browser-wire";
import { isHostedBrowserMode } from "@/lib/hosted-browser-auth";
import { acquireHostedStreamTicket, appendHostedStreamTicket } from "@/lib/hosted-stream-auth";
import { browserApi } from "../adapters/browser-api";
import { BrowserApiError, browserStreamUrl } from "../adapters/browser-http";
import type { BrowserScope, BrowserTab, BrowserControl, BrowserViewport } from "../types";

export type BrowserPoint = { x: number; y: number };
export type BrowserWireInput =
  | { type: "ack" | "pause" | "resume" | "probe" | "take_control" | "release_control" }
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
      text: string;
      modifiers: number;
    }
  | { type: "text"; text: string }
  | { type: "resize"; width: number; height: number }
  | { type: "navigate"; url: string }
  | { type: "dialog"; accept: boolean; prompt_text?: string; username?: string; password?: string }
  | ({ type: "select_menu"; selector?: string } & (
      | { index: number; value?: string }
      | { value: string; index?: number }
    ));

export type BrowserWireEvent =
  | ({ type: "control" } & BrowserControl)
  | { type: "viewport"; viewport: BrowserViewport }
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
  | { type: "popup"; url: string }
  | { type: "clipboard"; text: string }
  | { type: "login_request" | "host_setup" | "gone" | "error"; message?: string; code?: string };

export type BrowserStreamState =
  | "connecting"
  | "live"
  | "degraded"
  | "reconnecting"
  | "gone"
  | "error";
export interface BrowserWireOptions {
  scope: BrowserScope;
  tabId: string;
  readOnly: boolean;
  onFrame: (jpeg: ArrayBuffer, signal: AbortSignal) => Promise<void> | void;
  onEvent: (event: BrowserWireEvent) => void;
  onStatus: (state: BrowserStreamState, reason?: string) => void;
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
  constructor(private readonly options: BrowserWireOptions) {}

  start() {
    this.close();
    this.failures = 0;
    this.options.onStatus("connecting");
    void this.connect();
  }
  close() {
    clearTimeout(this.retry);
    this.controller?.abort();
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
    socket.send(JSON.stringify(input));
    return true;
  }
  pause(paused: boolean) {
    if (paused === this.paused) return;
    this.paused = paused;
    this.send({ type: paused ? "pause" : "resume" });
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
    for (const name of ["focus", "online", "pageshow"]) {
      window.addEventListener(name, resume, { signal: wake.signal });
    }
    document.addEventListener(
      "visibilitychange",
      () => {
        if (!document.hidden) resume();
      },
      { signal: wake.signal }
    );
    this.retry = setTimeout(retry, delay);
  }
  private async connect() {
    const { scope, tabId, readOnly, onStatus } = this.options;
    this.controller = new AbortController();
    const { signal } = this.controller;
    try {
      const { ticket } = await browserApi.attachTicket(
        scope,
        tabId,
        readOnly ? "read" : "operate",
        signal
      );
      if (signal.aborted) return;
      let url = browserStreamUrl(scope, tabId, ticket);
      if (isHostedBrowserMode())
        url = appendHostedStreamTicket(url, await acquireHostedStreamTicket(url, signal));
      if (signal.aborted) return;
      const socket = new WebSocket(url);
      this.socket = socket;
      this.listen(socket, signal);
    } catch (error) {
      if (signal.aborted) return;
      if (error instanceof BrowserApiError && [400, 401, 403, 404, 410].includes(error.status)) {
        onStatus([404, 410].includes(error.status) ? "gone" : "error", error.message);
      } else this.reconnect(signal);
    }
  }
  private listen(socket: WebSocket, signal: AbortSignal) {
    const { onStatus, onEvent, onFrame } = this.options;
    socket.binaryType = "arraybuffer";
    socket.onopen = () => {
      if (signal.aborted) return;
      onStatus("live");
      if (this.paused) this.send({ type: "pause" });
      if (this.fps !== undefined) this.send({ type: "frame_cap", max_fps: this.fps });
    };
    socket.onclose = () => this.reconnect(signal);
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
        queue = queue.then(async () => {
          if (signal.aborted) return;
          try {
            if (data.byteLength && !this.paused) await onFrame(data, signal);
            if (!signal.aborted && data.byteLength) {
              this.failures = 0;
              onStatus("live");
            }
          } catch {
            if (!signal.aborted) onStatus("degraded", "The last frame could not be displayed.");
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
        if (event.type === "gone") {
          this.close();
          onStatus("gone", event.message);
        } else if (event.type === "error") {
          onStatus("degraded", event.message ?? event.code);
        }
        onEvent(event);
      } catch {
        onStatus("degraded", "The browser sent an invalid message.");
      }
    };
  }
}
