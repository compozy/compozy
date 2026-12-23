import { hashKey, type QueryKey } from "@tanstack/react-query";
import { createStore } from "@xstate/store";

/**
 * Which terminal scopes have an open catalog stream now. The stream invalidates the request query
 * of its scope, so a reader polls only while its scope is absent here.
 */
export const terminalCatalogLiveStore = createStore({
  context: { sources: {} as Readonly<Record<string, number>> },
  on: {
    opened: (context, event: { scope: string }) => ({
      sources: { ...context.sources, [event.scope]: (context.sources[event.scope] ?? 0) + 1 },
    }),
    closed: (context, event: { scope: string }) => {
      const { [event.scope]: count = 0, ...rest } = context.sources;
      return { sources: count > 1 ? { ...rest, [event.scope]: count - 1 } : rest };
    },
  },
});

/** The identity of a scope: the key of the query that its stream keeps current. */
export function terminalCatalogLiveScope(inputRequestsKey: QueryKey): string {
  return hashKey(inputRequestsKey);
}

/** Records the open and closed moments of one source. Each call is safe to repeat. */
export function trackTerminalCatalogSource(inputRequestsKey: QueryKey): {
  opened: () => void;
  closed: () => void;
} {
  const scope = terminalCatalogLiveScope(inputRequestsKey);
  let open = false;
  return {
    opened: () => {
      if (open) return;
      open = true;
      terminalCatalogLiveStore.trigger.opened({ scope });
    },
    closed: () => {
      if (!open) return;
      open = false;
      terminalCatalogLiveStore.trigger.closed({ scope });
    },
  };
}
