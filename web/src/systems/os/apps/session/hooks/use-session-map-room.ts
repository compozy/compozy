import { useEffect, useState } from "react";

import { sessionsIn, type FleetSnapshot, type MapRoom } from "@/systems/fleet";
import type { AllComputersSessionCatalog } from "@/systems/session/catalog";

import { keepWindowMapRoom, windowMapRoom } from "./use-session-map-memory";
import { useSessionMapSnapshot } from "./use-session-map-snapshot";

export interface SessionMapRoom {
  /** The whole map, also while a room shows. */
  snapshot: FleetSnapshot;
  /** Null: the whole map. */
  room: MapRoom | null;
  onOpenRoom: (room: MapRoom | null) => void;
}

/** The map of this window, and the team or the group that it shows from the inside. */
export function useSessionMapRoom(
  windowId: string,
  catalog: AllComputersSessionCatalog
): SessionMapRoom {
  const snapshot = useSessionMapSnapshot(catalog);
  const [room, onOpenRoom] = useState(() => windowMapRoom(windowId));
  // An archive, a delete or a filter can take the last session of the room away.
  const isEmpty =
    room !== null && snapshot.status === "ready" && sessionsIn(snapshot, room).length === 0;
  if (isEmpty) onOpenRoom(null);
  useEffect(() => keepWindowMapRoom(windowId, room), [windowId, room]);
  return { snapshot, room, onOpenRoom };
}
