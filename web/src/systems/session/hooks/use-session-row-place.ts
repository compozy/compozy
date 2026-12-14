import { useContext } from "react";

import { SessionListBadgeContext } from "../lib/session-list-row-badge";
import { SessionListLocationContext } from "../lib/session-row-location";
import type { SessionPayload } from "../types";

/** Preserve the richer pinned path and suppress projects inherited from the parent or group. */
export function useSessionRowPlace(session: SessionPayload, inheritsProject: boolean) {
  const badgeOf = useContext(SessionListBadgeContext);
  const locationOf = useContext(SessionListLocationContext);
  if (inheritsProject) return undefined;
  if (locationOf) return locationOf(session);
  return badgeOf ? { project: badgeOf(session) } : undefined;
}
