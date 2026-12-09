import { createStoreLogic } from "@xstate/store";

import type { ComponentLiveEnd } from "../lib/component-live-connection";
import type { ComponentLiveFrame } from "../lib/component-live-frame";

/** Delay before a visible card reopens a live session that ended without a client close. */
export const COMPONENT_LIVE_RECONNECT_MS = 3_000;
/** The longest delay between reopen attempts while the link stays down. */
export const COMPONENT_LIVE_RECONNECT_MAX_MS = 30_000;

/** The delay before the next reopen: 3 s, then doubled per failed attempt, at most 30 s. */
export function componentLiveReconnectDelay(failures: number): number {
  return Math.min(COMPONENT_LIVE_RECONNECT_MS * 2 ** failures, COMPONENT_LIVE_RECONNECT_MAX_MS);
}

/**
 * `snapshot`: the card shows its persisted block. `connected`: it shows the current frame and the
 * "Live" indicator. `paused`: the circuit broke, so it shows the snapshot with "Live updates paused".
 */
export type ComponentLivePhase = "snapshot" | "connected" | "paused";

interface ComponentLiveSessionState {
  phase: ComponentLivePhase;
  frame: ComponentLiveFrame | null;
  /** Increments to open a new live session after a lost one. */
  epoch: number;
  /** Lost sessions since the last frame. A frame resets it. */
  failures: number;
}

type ComponentLiveSessionEvents = {
  frameReceived: { frame: ComponentLiveFrame };
  ended: { end: ComponentLiveEnd };
  reconnectElapsed: { epoch: number };
  released: Record<never, never>;
};

const reconnectTimers = new WeakMap<object, ReturnType<typeof setTimeout>>();

function clearReconnect(trigger: object): void {
  const timer = reconnectTimers.get(trigger);
  if (timer !== undefined) clearTimeout(timer);
  reconnectTimers.delete(trigger);
}

export const componentLiveSessionLogic = createStoreLogic<
  ComponentLiveSessionState,
  ComponentLiveSessionEvents
>({
  context: { phase: "snapshot", frame: null, epoch: 0, failures: 0 },
  on: {
    frameReceived: (context, event) => ({
      ...context,
      phase: "connected",
      frame: event.frame,
      failures: 0,
    }),
    ended: (context, event, enqueue) => {
      if (event.end === "paused") return { ...context, phase: "paused", frame: null };
      if (event.end !== "lost") return { ...context, phase: "snapshot", frame: null };
      const epoch = context.epoch;
      const delay = componentLiveReconnectDelay(context.failures);
      enqueue.effect(({ trigger }) => {
        clearReconnect(trigger);
        reconnectTimers.set(
          trigger,
          setTimeout(() => trigger.reconnectElapsed({ epoch }), delay)
        );
      });
      return { ...context, phase: "snapshot", frame: null, failures: context.failures + 1 };
    },
    reconnectElapsed: (context, event, enqueue) => {
      if (event.epoch !== context.epoch) return;
      enqueue.effect(({ trigger }) => reconnectTimers.delete(trigger));
      return { ...context, epoch: context.epoch + 1 };
    },
    released: (context, _event, enqueue) => {
      enqueue.effect(({ trigger }) => clearReconnect(trigger));
      if (context.phase === "snapshot" && context.frame === null) return;
      return { ...context, phase: "snapshot", frame: null };
    },
  },
});
