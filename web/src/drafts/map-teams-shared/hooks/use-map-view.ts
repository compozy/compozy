import { useState } from "react";

import type { MapRoom } from "@/systems/fleet/lib/rooms";

/** What the reviewer opened on the map: a room, a session and the computer that fills it. */
export function useMapView(start: { room?: MapRoom; sessionId?: string }) {
  const [room, setRoom] = useState<MapRoom | null>(start.room ?? null);
  const [sessionId, setSessionId] = useState<string | null>(start.sessionId ?? null);
  const [computerId, setComputerId] = useState<string | null>(null);
  return { room, setRoom, sessionId, setSessionId, computerId, setComputerId };
}
