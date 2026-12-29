import { createStore } from "@xstate/store";

import type { ComputerId } from "@/lib/computer-scope";

/**
 * Which linked computers have a live catalog stream now. That stream wakes the catalog reads of
 * its computer, so a read polls only while its computer is absent here.
 */
export const remoteCatalogLiveStore = createStore({
  context: { sources: {} as Readonly<Record<string, number>> },
  on: {
    opened: (context, event: { computerId: ComputerId }) => ({
      sources: {
        ...context.sources,
        [event.computerId]: (context.sources[event.computerId] ?? 0) + 1,
      },
    }),
    closed: (context, event: { computerId: ComputerId }) => {
      const { [event.computerId]: count = 0, ...rest } = context.sources;
      return { sources: count > 1 ? { ...rest, [event.computerId]: count - 1 } : rest };
    },
  },
});

export function isRemoteCatalogLive(
  sources: Readonly<Record<string, number>>,
  computerId: ComputerId
): boolean {
  return (sources[computerId] ?? 0) > 0;
}

/** Records the live and lost moments of one stream. Each call is safe to repeat. */
export function trackRemoteCatalogSource(computerId: ComputerId) {
  let open = false;
  return {
    opened() {
      if (open) return;
      open = true;
      remoteCatalogLiveStore.trigger.opened({ computerId });
    },
    /** Tells whether the stream was live until now. */
    closed(): boolean {
      if (!open) return false;
      open = false;
      remoteCatalogLiveStore.trigger.closed({ computerId });
      return true;
    },
  };
}

/**
 * The poll of a catalog read of a linked computer: off while the stream of that computer is live.
 * A failed read keeps it, because no event tells that a refused or broken read can work again.
 * TanStack asks again after each change of the query, so the stream touches its reads when it goes.
 */
export function remoteCatalogRefetchInterval(computerId: ComputerId, intervalMs: number) {
  return (query: { state: { status: "pending" | "error" | "success" } }): number | false =>
    query.state.status !== "error" &&
    isRemoteCatalogLive(remoteCatalogLiveStore.getSnapshot().context.sources, computerId)
      ? false
      : intervalMs;
}
