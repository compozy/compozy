import { useEffect, useState } from "react";

import { useMinuteClock } from "@/systems/agent";
import { MESSAGE_WINDOW_SECONDS, type FleetMessageItem } from "@/systems/fleet";
import { useSessionMessages, type ComputerSessionCatalog } from "@/systems/session/catalog";

const TICK_MS = 5_000;
const WINDOW_MS = MESSAGE_WINDOW_SECONDS * 1_000;

/** The time of the newest message, or 0. */
function newestMessageMs(lists: Iterable<readonly FleetMessageItem[]>): number {
  let newest = 0;
  for (const messages of lists) {
    for (const { created_at } of messages) newest = Math.max(newest, Date.parse(created_at) || 0);
  }
  return newest;
}

/** The time of the last tick. It ticks only until the newest message leaves the map. */
function useMessageTick(newestMs: number): number {
  const [tickMs, setTickMs] = useState(0);
  useEffect(() => {
    const endMs = newestMs + WINDOW_MS + TICK_MS;
    if (Date.now() > endMs) return;
    const timer = setInterval(() => {
      const nowMs = Date.now();
      setTickMs(nowMs);
      if (nowMs > endMs) clearInterval(timer);
    }, TICK_MS);
    return () => clearInterval(timer);
  }, [newestMs]);
  return tickMs;
}

/**
 * The recent messages of each computer, and the time for the map. A message stays on the map for
 * one minute, so the time is more exact than a minute while there is a recent message.
 */
export function useSessionMapMessages(computers: readonly ComputerSessionCatalog[]) {
  const minuteMs = useMinuteClock().getTime();
  const { byComputer, updatedAtMs } = useSessionMessages(computers.map(({ computer }) => computer));
  const tickMs = useMessageTick(newestMessageMs(byComputer.values()));
  return { byComputer, nowMs: Math.max(minuteMs, updatedAtMs, tickMs) };
}
