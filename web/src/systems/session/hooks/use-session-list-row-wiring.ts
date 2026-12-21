import { useLayoutEffect, useState } from "react";

import type { SessionPayload } from "../types";

/**
 * Keeps the previous array while the next one holds the same ids in the same order. A catalog
 * refresh builds a new array each time, and row wiring that depends on it would wake every row.
 */
export function useStableIds(ids: readonly string[]): readonly string[] {
  const [stable, setStable] = useState(ids);
  if (stable.length === ids.length && stable.every((id, index) => id === ids[index])) return stable;
  setStable(ids);
  return ids;
}

export interface SessionRootLookup {
  get: (rowKey: string) => SessionPayload | undefined;
}

function createSessionRootLookup() {
  let current: ReadonlyMap<string, SessionPayload> = new Map();
  return {
    get: (rowKey: string) => current.get(rowKey),
    publish: (roots: ReadonlyMap<string, SessionPayload>) => {
      current = roots;
    },
  };
}

/**
 * Reads the committed root rows when a drag event asks for one. The lookup keeps its identity
 * across catalog refreshes, so one changed row does not rewire the others.
 */
export function useSessionRootLookup(
  roots: ReadonlyMap<string, SessionPayload>
): SessionRootLookup {
  const [lookup] = useState(createSessionRootLookup);
  useLayoutEffect(() => lookup.publish(roots), [lookup, roots]);
  return lookup;
}
