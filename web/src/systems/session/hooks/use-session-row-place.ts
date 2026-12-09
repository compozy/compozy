import { useContext } from "react";

import { SessionListBadgeContext } from "../lib/session-list-row-badge";
import { SessionListLocationContext } from "../lib/session-row-location";
import type { SessionPayload } from "../types";

/**
 * Where a session row names its project. A Pinned row names it on its own location line, a row
 * carried under its pin names none, and other rows show the list's project badge.
 */
export function useSessionRowPlace(session: SessionPayload, inheritsProject: boolean) {
  const badgeOf = useContext(SessionListBadgeContext);
  const locationOf = useContext(SessionListLocationContext);
  return {
    location: inheritsProject ? undefined : locationOf?.(session),
    badge: inheritsProject || locationOf ? undefined : badgeOf?.(session),
  };
}
