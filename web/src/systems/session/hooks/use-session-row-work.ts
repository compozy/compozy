import { useRef, useState } from "react";

import { sessionOwnerKeyFor } from "../lib/session-row-ref";
import type { SessionPayload } from "../types";

export interface SessionRowWork {
  /** The owner keys of the rows with a single action in progress. */
  workingIds: readonly string[];
  /** Whether the row has an action in progress, also before the next render. */
  held: (session: SessionPayload) => boolean;
  /**
   * Runs one action on one row. Rows do not wait for each other. A second action on a row that
   * still works does nothing, also in the same turn as the first.
   */
  run: (
    session: SessionPayload,
    work: () => Promise<unknown>,
    onError: (error: unknown) => void
  ) => void;
}

/** A host that closes aborts its requests. Nobody waits for that answer, so nothing reports it. */
function isAbortError(error: unknown): boolean {
  return (
    typeof error === "object" && error !== null && "name" in error && error.name === "AbortError"
  );
}

/** The single actions of a lifecycle host, each with a lock on its own row. */
export function useSessionRowWork(): SessionRowWork {
  const admitted = useRef<Set<string> | null>(null);
  if (admitted.current === null) admitted.current = new Set();
  const [workingIds, setWorkingIds] = useState<readonly string[]>([]);

  return {
    workingIds,
    held: session => admitted.current?.has(sessionOwnerKeyFor(session)) === true,
    run: (session, work, onError) => {
      const rows = admitted.current;
      const key = sessionOwnerKeyFor(session);
      if (rows === null || rows.has(key)) return;
      rows.add(key);
      setWorkingIds([...rows]);
      void work()
        .catch((error: unknown) => {
          if (!isAbortError(error)) onError(error);
        })
        .finally(() => {
          rows.delete(key);
          setWorkingIds([...rows]);
        });
    },
  };
}
