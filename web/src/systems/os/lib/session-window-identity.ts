import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import type { OsWindow, OsWindowRoute } from "./os-types";

export function sessionWindowRouteComputer(
  route: Pick<OsWindowRoute, "search"> | undefined
): ComputerId {
  const computer = route?.search?.computer;
  return normalizeComputerId(typeof computer === "string" ? computer : undefined);
}

export function sessionWindowInstanceKey(sessionId: string, computerId: ComputerId): string {
  if (!isRemoteComputerId(computerId) || sessionId.length === 0) return sessionId;
  const prefix = `${computerId}:`;
  return sessionId.startsWith(prefix) ? sessionId : `${prefix}${sessionId}`;
}

/**
 * The session id a session window shows: the inverse of `sessionWindowInstanceKey`. Session
 * hosts listen on the session id, while a remote window's instance key carries its computer.
 */
export function sessionIdOfWindowInstanceKey(
  instanceKey: string | null,
  computerId: ComputerId | undefined
): string | null {
  const computer = normalizeComputerId(computerId);
  if (instanceKey === null || !isRemoteComputerId(computer)) return instanceKey;
  const prefix = `${computer}:`;
  return instanceKey.startsWith(prefix) ? instanceKey.slice(prefix.length) : instanceKey;
}

/** Includes the route owner while a saved window still uses its previous instance key. */
export function sessionWindowLookupKey(window: Pick<OsWindow, "instanceKey" | "route">): string {
  return sessionWindowInstanceKey(
    window.instanceKey ?? "",
    sessionWindowRouteComputer(window.route)
  );
}
