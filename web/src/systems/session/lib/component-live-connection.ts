// One live session of a visible transcript block (`_spec.md` "Live data flow"): open, stream
// frames, send handler events, and close. The owning hook decides when a block holds a session;
// this connection only reports frames and how the session ended.

import { getLocale } from "@compozy/i18n";
import type { TranscriptBlock } from "@compozy/ui";

import type { StreamEventSource } from "@/lib/ticketed-event-source";

import {
  admitSessionComponentLiveEvent,
  closeSessionComponentLive,
  COMPONENT_LIVE_CLOSED_EVENT,
  COMPONENT_LIVE_FRAME_EVENT,
  openSessionComponentLive,
  openSessionComponentLiveStream,
  type SessionComponentLiveFrame,
  type SessionComponentLiveTarget,
} from "../adapters/session-component-live-api";
import { SessionApiError } from "../adapters/session-api-errors";
import { runComponentLiveEffect } from "./component-live-effects";
import { applyComponentLiveFrame, type ComponentLiveFrame } from "./component-live-frame";

/** The daemon's close reason after three missed handler acknowledgement budgets. */
export const COMPONENT_LIVE_CIRCUIT_BROKEN = "circuit_broken";

/**
 * How a live session ended without a client close. `paused`: the circuit broke, so the card
 * shows "Live updates paused". `lost`: the stream ended, the link dropped, or an open failed in
 * transport, so the card shows its snapshot and reopens while it holds a slot. `unavailable`:
 * the daemon refused the open.
 */
export type ComponentLiveEnd = "paused" | "lost" | "unavailable";

/** HTTP statuses that report a passing condition, not a refusal of this block. */
const TRANSIENT_STATUSES: ReadonlySet<number> = new Set([408, 429, 502, 503, 504]);

/**
 * True when an open failed in transport: the request did not reach the daemon, or a proxy or
 * the daemon reported a passing condition. A refusal of the block itself is terminal.
 */
export function isComponentLiveTransportFailure(error: unknown): boolean {
  if (!(error instanceof SessionApiError)) return true;
  return error.status === 0 || TRANSIENT_STATUSES.has(error.status);
}

export interface ComponentLiveCallbacks {
  onFrame: (frame: ComponentLiveFrame) => void;
  onEnd: (end: ComponentLiveEnd) => void;
}

interface OpenedSession {
  viewSession: string;
  liveToken: string;
}

export class ComponentLiveConnection {
  private readonly controller = new AbortController();
  private session: OpenedSession | null = null;
  private source: StreamEventSource | null = null;
  private frame: ComponentLiveFrame | null = null;
  private readonly executedEffects = new Set<string>();
  private acknowledgedEffects: string[] = [];
  private seq = 0;
  private ended = false;

  constructor(
    private readonly target: SessionComponentLiveTarget,
    private readonly snapshot: TranscriptBlock,
    private readonly callbacks: ComponentLiveCallbacks
  ) {}

  /** The frame handler actions and frame-authority actions address. */
  get current(): ComponentLiveFrame | null {
    return this.frame;
  }

  start(): void {
    void openSessionComponentLive(this.target, this.controller.signal).then(
      opened => {
        this.session = { viewSession: opened.view_session, liveToken: opened.live_token };
        if (this.ended) {
          this.release();
          return;
        }
        this.receive(opened.first_frame);
        if (!this.ended) this.listen(opened.view_session, opened.stream_token);
      },
      (error: unknown) => {
        this.end(isComponentLiveTransportFailure(error) ? "lost" : "unavailable");
      }
    );
  }

  /**
   * Sends one handler event at the current revision. `seq` grows for each event. The promise
   * settles when the daemon admits or refuses the event. A closed live session (410) ends this
   * connection and reads as admitted, because the card falls back to its snapshot.
   */
  async send(handler: string, args: readonly unknown[]): Promise<void> {
    const session = this.session;
    const frame = this.frame;
    if (this.ended || !session || !frame) return;
    this.seq += 1;
    const ackEffects = this.acknowledgedEffects;
    this.acknowledgedEffects = [];
    try {
      await admitSessionComponentLiveEvent(this.target, session.viewSession, session.liveToken, {
        handler,
        args: [...args],
        revision: frame.revision,
        seq: this.seq,
        ...(ackEffects.length > 0 ? { ack_effects: ackEffects } : {}),
      });
    } catch (error: unknown) {
      if (error instanceof SessionApiError && error.status === 410) {
        this.end("lost");
        return;
      }
      throw error;
    }
  }

  /** The client close: the block left the viewport, lost its slot, or unmounted. */
  close(): void {
    if (this.ended) return;
    this.ended = true;
    this.release();
  }

  private listen(viewSession: string, streamToken: string): void {
    const source = openSessionComponentLiveStream(this.target, viewSession, streamToken);
    this.source = source;
    source.addEventListener(COMPONENT_LIVE_FRAME_EVENT, event => {
      if (!(event instanceof MessageEvent)) return;
      const frame = parseJSON(event.data) as SessionComponentLiveFrame | null;
      if (frame?.view_session === viewSession) this.receive(frame);
    });
    source.addEventListener(COMPONENT_LIVE_CLOSED_EVENT, event => {
      const closed = event instanceof MessageEvent ? parseJSON(event.data) : null;
      const reason = isReason(closed) ? closed.reason : "";
      this.end(reason === COMPONENT_LIVE_CIRCUIT_BROKEN ? "paused" : "lost");
    });
    source.onerror = () => this.end("lost");
  }

  private receive(frame: SessionComponentLiveFrame): void {
    if (this.ended) return;
    try {
      this.frame = applyComponentLiveFrame(this.frame, frame, this.snapshot.footer, getLocale());
    } catch (error) {
      console.warn("Live component frame was not applied", error);
      this.end("lost");
      return;
    }
    this.runEffects(frame);
    this.callbacks.onFrame(this.frame);
  }

  private runEffects(frame: SessionComponentLiveFrame): void {
    for (const effect of frame.effects ?? []) {
      if (this.executedEffects.has(effect.id)) continue;
      this.executedEffects.add(effect.id);
      void runComponentLiveEffect(effect).then(() => {
        this.acknowledgedEffects.push(effect.id);
      });
    }
  }

  private end(end: ComponentLiveEnd): void {
    if (this.ended) return;
    this.ended = true;
    this.release();
    this.callbacks.onEnd(end);
  }

  /** Stops the stream and closes the daemon session. A gone session already reads as closed. */
  private release(): void {
    this.controller.abort();
    this.source?.close();
    this.source = null;
    const session = this.session;
    this.session = null;
    if (!session) return;
    void closeSessionComponentLive(this.target, session.viewSession, session.liveToken).catch(
      () => undefined
    );
  }
}

function parseJSON(data: unknown): unknown {
  if (typeof data !== "string") return null;
  try {
    return JSON.parse(data);
  } catch {
    return null;
  }
}

function isReason(value: unknown): value is { reason: string } {
  return (
    typeof value === "object" && value !== null && typeof Reflect.get(value, "reason") === "string"
  );
}
