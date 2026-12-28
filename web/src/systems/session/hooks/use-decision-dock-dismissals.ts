import { useState } from "react";

/** What the operator already closed in the decision dock, before the daemon reports it. */
export function useDecisionDockDismissals() {
  const [dismissedError, dismissError] = useState<string>();
  // Locally-resolved ids hide a decided ask before the durable transcript /
  // pending-list catch up, so the next queued decision surfaces immediately.
  const [resolvedIds, setResolvedIds] = useState<ReadonlySet<string>>(() => new Set());
  const markResolved = (id: string) =>
    setResolvedIds(previous => {
      const next = new Set(previous);
      next.add(id);
      return next;
    });
  return { dismissedError, dismissError, resolvedIds, markResolved };
}
