import { useState } from "react";

import {
  sessionCredentialIsOpen,
  type SessionCredentialItem,
} from "../lib/session-credential-requests";

/** Which request is open in the dock, and whether the dock is folded to its first line. */
export function useCredentialDockFocus(items: readonly SessionCredentialItem[]) {
  const open = items.filter(sessionCredentialIsOpen);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [folded, setFolded] = useState(false);
  const [known, setKnown] = useState<ReadonlySet<string>>(() => new Set());
  const ids = open.map(item => item.request.request_id);
  // A new request opens the dock again. The request that the person reads stays open.
  if (ids.some(id => !known.has(id))) {
    setKnown(new Set(ids));
    setFolded(false);
  }
  const current = open.find(item => item.request.request_id === selectedId) ?? open[0] ?? null;
  if (current && current.request.request_id !== selectedId)
    setSelectedId(current.request.request_id);
  return {
    open,
    current,
    others: open.filter(item => item !== current),
    settled: items.filter(item => item.state.kind === "settled"),
    folded,
    toggleFold: () => setFolded(value => !value),
    review: setSelectedId,
  };
}
