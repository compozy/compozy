import { reportAccountGateSignal } from "./account-gate-signal";
import { acquireHostedStreamTicket, appendHostedStreamTicket } from "./hosted-stream-auth";
import { isHostedBrowserMode } from "./hosted-browser-auth";
import { createStreamSilence } from "./stream-silence";
import { listenForWake } from "./stream-wake";
import { WebSocketEventSource } from "./web-socket-event-source";

/**
 * The union of the `EventSource` surface the app's stream consumers rely on.
 * Every consumer's own source interface is structurally satisfied by this one,
 * so hooks keep their injectable-factory props and their test doubles.
 */
export interface StreamEventSource {
  addEventListener: (type: string, listener: EventListenerOrEventListenerObject) => void;
  removeEventListener: (type: string, listener: EventListenerOrEventListenerObject) => void;
  close: () => void;
  onmessage: ((event: MessageEvent) => void) | null;
  onerror: ((event: Event) => void) | null;
  onopen: ((event: Event) => void) | null;
}

interface StreamEventSourceOptions {
  /** Prefer WebSocket framing. A peer can still serve only the original SSE route. */
  transport?: "websocket";
  /** Resume a new connection from the last durable SSE event ID. */
  resumeWithLastEventId?: boolean;
}

const RECONNECT_BASE_MS = 500;
const RECONNECT_MAX_MS = 8_000;
const RECONNECT_MAX_EXPONENT = 4;
const RECONNECT_STABLE_MS = RECONNECT_MAX_MS;

/**
 * Opens a live event stream for the page's own origin.
 *
 * On a local same-origin session this is a native `EventSource` with its native
 * reconnect behaviour. On a hosted browser session the ticket is single-use, so
 * native reconnect would replay a spent credential and be rejected: the facade
 * closes the socket on error and reopens it with a freshly minted ticket
 * instead. Consumers see the same `open` / `error` sequence either way.
 * Document-wide streams opt into WebSocket framing and use this same ticket,
 * cursor, and backoff lifecycle on local and remote listeners. A WebSocket can
 * stay open after its peer is gone, so the heartbeats of the daemon prove that
 * it is alive, and a wake ends a pending wait at once.
 */
export function createStreamEventSource(
  url: string,
  options: StreamEventSourceOptions = {}
): StreamEventSource {
  return new TicketedEventSource(url, options);
}

class TicketedEventSource implements StreamEventSource {
  onmessage: ((event: MessageEvent) => void) | null = null;
  onerror: ((event: Event) => void) | null = null;
  onopen: ((event: Event) => void) | null = null;

  private readonly listeners = new Map<string, Set<EventListenerOrEventListenerObject>>();
  private readonly forwarders = new Map<string, EventListener>();
  private readonly onSignInRequiredFrame: EventListener = () => {
    reportAccountGateSignal({ kind: "sign_in_required", code: "sign_in_required" });
    this.close();
  };
  private native: (StreamEventSource & { readonly url: string }) | null = null;
  private attachedTypes = new Set<string>();
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null;
  private stableTimer: ReturnType<typeof setTimeout> | null = null;
  private controller: AbortController | null = null;
  private readonly lifetime = new AbortController();
  private readonly silence = createStreamSilence(() => this.dropSilentNative());
  private transport: "upgrade" | "websocket" | "sse";
  private attempt = 0;
  private closed = false;
  private lastEventId = "";

  constructor(
    private readonly url: string,
    private readonly options: StreamEventSourceOptions
  ) {
    this.transport =
      options.transport === "websocket" && typeof WebSocket !== "undefined" ? "upgrade" : "sse";
    listenForWake(() => this.wake(), this.lifetime.signal);
    void this.connect();
  }

  addEventListener(type: string, listener: EventListenerOrEventListenerObject): void {
    const existing = this.listeners.get(type);
    if (existing) {
      existing.add(listener);
    } else {
      this.listeners.set(type, new Set([listener]));
    }
    if (this.native && !this.attachedTypes.has(type)) {
      this.attachedTypes.add(type);
      this.native.addEventListener(type, this.forwarderFor(type));
    }
  }

  removeEventListener(type: string, listener: EventListenerOrEventListenerObject): void {
    this.listeners.get(type)?.delete(listener);
  }

  close(): void {
    this.closed = true;
    this.lifetime.abort();
    this.clearReconnect();
    this.controller?.abort();
    this.controller = null;
    this.teardownNative();
    this.listeners.clear();
  }

  private forwarderFor(type: string): EventListener {
    const existing = this.forwarders.get(type);
    if (existing) return existing;
    const forwarder: EventListener = event => {
      // Some consumers close the source on the first error. Keep negotiation internal.
      if (type === "error" && this.canUseSse()) return;
      this.observeEventId(event);
      this.dispatch(type, event);
    };
    this.forwarders.set(type, forwarder);
    return forwarder;
  }

  private dispatch(type: string, event: Event): void {
    const registered = this.listeners.get(type);
    if (!registered) return;
    for (const listener of Array.from(registered)) {
      if (typeof listener === "function") {
        listener.call(this, event);
      } else {
        listener.handleEvent(event);
      }
    }
  }

  private async connect(): Promise<void> {
    if (this.closed) return;
    const socket = this.transport !== "sse";
    if (socket ? typeof window === "undefined" : typeof EventSource === "undefined") return;
    const controller = new AbortController();
    this.controller = controller;
    let authorizedUrl: string;
    try {
      const resumeUrl =
        this.options.resumeWithLastEventId && this.lastEventId !== ""
          ? appendEventCursor(
              this.url,
              this.lastEventId,
              socket ? "last_event_id" : "after_sequence"
            )
          : this.url;
      if (isHostedBrowserMode()) {
        const ticket = await acquireHostedStreamTicket(resumeUrl, controller.signal);
        authorizedUrl = appendHostedStreamTicket(resumeUrl, ticket);
      } else {
        authorizedUrl = resumeUrl;
      }
    } catch {
      // A failed mint is indistinguishable from a dropped stream to consumers:
      // report the error and retry on the same backoff curve. An ended session
      // is reported separately by the hosted access boundary, not by this path.
      this.handleFailure();
      return;
    }
    if (this.closed || controller.signal.aborted) return;

    const native = socket
      ? new WebSocketEventSource(authorizedUrl)
      : new EventSource(authorizedUrl);
    this.native = native;
    this.attachedTypes = new Set();
    native.onmessage = event => {
      this.observeEventId(event);
      this.onmessage?.(event);
    };
    native.onopen = event => {
      if (socket) this.transport = "websocket";
      this.scheduleStableReset(native);
      this.onopen?.(event);
    };
    native.onerror = event => {
      if (this.canUseSse()) {
        // A previous release can respond with HTTP 200 instead of 101. Reopen
        // from the original URL so hosted listeners always mint a fresh ticket.
        this.transport = "sse";
        this.teardownNative();
        void this.connect();
        return;
      }
      this.onerror?.(event);
      this.handleNativeError(native);
    };
    if (native instanceof WebSocketEventSource) {
      native.onframe = heartbeat => {
        this.transport = "websocket";
        this.silence.noteFrame(heartbeat);
      };
    }
    native.addEventListener("sign_in_required", this.onSignInRequiredFrame);
    for (const type of this.listeners.keys()) {
      this.attachedTypes.add(type);
      native.addEventListener(type, this.forwarderFor(type));
    }
  }

  private canUseSse(): boolean {
    return (
      this.transport === "upgrade" &&
      this.native instanceof WebSocketEventSource &&
      !this.native.closedForAccess &&
      typeof EventSource !== "undefined"
    );
  }

  /**
   * A local stream keeps the browser's own retry. A remote stream cannot: the
   * ticket in the current URL has already been consumed, so the socket is torn
   * down and reopened with a new one. WebSockets also reconnect here because
   * they have no native retry loop.
   */
  private handleNativeError(native: StreamEventSource & { readonly url: string }): void {
    if (this.closed || this.native !== native) return;
    if (native instanceof WebSocketEventSource && native.closedForAccess) {
      this.close();
      return;
    }
    if (this.transport === "sse" && !isTicketedUrl(native.url)) return;
    this.teardownNative();
    this.scheduleReconnect();
  }

  /** The computer or the document came back: do not wait for a timer to find out. */
  private wake(): void {
    if (this.silence.overdue()) this.dropSilentNative();
    if (this.closed || this.reconnectTimer === null) return;
    this.clearReconnect();
    void this.connect();
  }

  private dropSilentNative(): void {
    if (this.closed || this.native === null) return;
    if (this.native instanceof WebSocketEventSource && this.native.closedForAccess) {
      this.close();
      return;
    }
    this.teardownNative();
    this.handleFailure();
  }

  private handleFailure(): void {
    if (this.closed) return;
    this.onerror?.(new Event("error"));
    this.dispatch("error", new Event("error"));
    this.scheduleReconnect();
  }

  private scheduleReconnect(): void {
    if (this.closed || this.reconnectTimer !== null) return;
    const delay = Math.min(
      RECONNECT_MAX_MS,
      RECONNECT_BASE_MS * 2 ** Math.min(this.attempt, RECONNECT_MAX_EXPONENT)
    );
    this.attempt += 1;
    this.reconnectTimer = setTimeout(() => {
      this.reconnectTimer = null;
      void this.connect();
    }, delay);
  }

  private clearReconnect(): void {
    if (this.reconnectTimer === null) return;
    clearTimeout(this.reconnectTimer);
    this.reconnectTimer = null;
  }

  private scheduleStableReset(native: StreamEventSource): void {
    this.clearStableReset();
    this.stableTimer = setTimeout(() => {
      this.stableTimer = null;
      if (!this.closed && this.native === native) {
        this.attempt = 0;
      }
    }, RECONNECT_STABLE_MS);
  }

  private clearStableReset(): void {
    if (this.stableTimer === null) return;
    clearTimeout(this.stableTimer);
    this.stableTimer = null;
  }

  private teardownNative(): void {
    this.clearStableReset();
    this.silence.stop();
    const native = this.native;
    if (!native) return;
    native.onmessage = null;
    native.onerror = null;
    native.onopen = null;
    native.removeEventListener("sign_in_required", this.onSignInRequiredFrame);
    for (const type of this.attachedTypes) {
      native.removeEventListener(type, this.forwarderFor(type));
    }
    this.attachedTypes = new Set();
    this.native = null;
    native.close();
  }

  private observeEventId(event: Event): void {
    if (!(event instanceof MessageEvent)) return;
    const eventId = event.lastEventId.trim();
    if (eventId !== "") this.lastEventId = eventId;
  }
}

function isTicketedUrl(url: string): boolean {
  return url.includes("ticket=") || url.includes("remote_ticket=");
}

function appendEventCursor(url: string, cursor: string, parameter: string): string {
  const absolute = /^[a-z][a-z\d+.-]*:/iu.test(url);
  const parsed = new URL(url, "http://compozy.local");
  parsed.searchParams.set(parameter, cursor);
  return absolute ? parsed.toString() : `${parsed.pathname}${parsed.search}${parsed.hash}`;
}
