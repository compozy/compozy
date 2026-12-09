import type { ComponentLiveState, TranscriptBlock } from "@compozy/ui";
import { useSelector, useStore } from "@xstate/store-react";
import { use, useEffect, useEffectEvent, useId, useRef, type RefObject } from "react";

import { normalizeComputerId } from "@/lib/computer-scope";

import type { SessionComponentLiveTarget } from "../adapters/session-component-live-api";
import { ComponentLiveConnection } from "../lib/component-live-connection";
import type { ComponentLiveActions, ComponentLiveFrame } from "../lib/component-live-frame";
import { ComponentLivePoolContext } from "../lib/component-live-pool-context";
import { componentLiveSessionLogic } from "./component-live-session-store";

export interface ComponentLiveSessionView {
  /** The card element. Its viewport visibility opens and closes the live session. */
  ref: RefObject<HTMLDivElement | null>;
  /** The current frame while live; otherwise the persisted snapshot. */
  block: TranscriptBlock | null;
  live: ComponentLiveState;
  /**
   * The live frame, or `null` when the card shows its snapshot. Each frame is a new object, so
   * a changed reference marks the next frame.
   */
  frame: ComponentLiveFrame | null;
  /**
   * Sends a `handler` action of the current frame as a live event. The promise rejects when the
   * daemon refuses the event.
   */
  sendHandler: (handler: string, args?: readonly unknown[]) => Promise<void>;
  /** The frame the card's actions address; `null` while the card shows its snapshot. */
  actions: ComponentLiveActions | null;
}

const LIVE_NONE: ComponentLiveState = { status: "none" };
const LIVE_CONNECTED: ComponentLiveState = { status: "connected" };
const LIVE_PAUSED: ComponentLiveState = { status: "paused" };

/**
 * The pool key of one mounted card. Two mounts of one block hold separate slots and separate
 * live sessions, so one unmount never closes the other, and the slot cap counts each session.
 */
function liveKey(target: SessionComponentLiveTarget, mountId: string): string {
  return JSON.stringify([
    normalizeComputerId(target.computerId),
    target.sessionId,
    target.blockId,
    mountId,
  ]);
}

/**
 * The live session of one transcript card (US-008). While the card is visible and holds one of
 * the client's live slots, it opens a session and shows each frame. Leaving the viewport for 10 s,
 * losing the slot, or unmounting closes the session and shows the snapshot again. A broken
 * circuit shows "Live updates paused". A stream that ends otherwise reopens after a short delay
 * while the card stays visible. `target` is `null` for a card that is not live.
 */
export function useComponentLiveSession(
  target: SessionComponentLiveTarget | null,
  snapshot: TranscriptBlock | null
): ComponentLiveSessionView {
  const pool = use(ComponentLivePoolContext);
  const ref = useRef<HTMLDivElement>(null);
  const connectionRef = useRef<ComponentLiveConnection | null>(null);
  const mountId = useId();
  const key = target && snapshot ? liveKey(target, mountId) : "";
  const granted = useSelector(pool, state => key !== "" && state.context.granted.includes(key));
  const store = useStore(componentLiveSessionLogic);
  const state = useSelector(store, snapshotState => snapshotState.context);

  useEffect(() => {
    const node = ref.current;
    if (key === "" || !node || typeof IntersectionObserver === "undefined") return undefined;
    const observer = new IntersectionObserver(entries => {
      const entry = entries.at(-1);
      if (!entry) return;
      if (entry.isIntersecting) pool.trigger.entered({ key });
      else pool.trigger.left({ key });
    });
    observer.observe(node);
    return () => {
      observer.disconnect();
      pool.trigger.removed({ key });
    };
  }, [key, pool]);

  const connect = useEffectEvent((): ComponentLiveConnection | null => {
    if (!target || !snapshot) return null;
    return new ComponentLiveConnection(target, snapshot, {
      onFrame: frame => store.trigger.frameReceived({ frame }),
      onEnd: end => store.trigger.ended({ end }),
    });
  });

  useEffect(() => {
    if (!granted) return undefined;
    const connection = connect();
    if (!connection) return undefined;
    connectionRef.current = connection;
    connection.start();
    return () => {
      connection.close();
      if (connectionRef.current === connection) connectionRef.current = null;
      store.trigger.released({});
    };
  }, [granted, key, state.epoch, store]);

  const frame = state.phase === "connected" ? state.frame : null;
  const sendHandler = (handler: string, args: readonly unknown[] = []): Promise<void> =>
    connectionRef.current?.send(handler, args) ?? Promise.resolve();
  return {
    ref,
    block: frame?.block ?? snapshot,
    live: frame ? LIVE_CONNECTED : state.phase === "paused" ? LIVE_PAUSED : LIVE_NONE,
    frame,
    sendHandler,
    actions: frame ? { frame, sendHandler } : null,
  };
}
