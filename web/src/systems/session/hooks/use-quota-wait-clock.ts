import { useSyncExternalStore } from "react";

import { subscribeSecondClock } from "@/hooks/use-second-clock";

const STEP_MS = 10_000;

function subscribePaused(): () => void {
  return () => undefined;
}

function snapshot(): number {
  return Math.floor(Date.now() / STEP_MS) * STEP_MS;
}

/**
 * The time for a quota countdown. It changes every 10 s, and only while `waiting`, so a list
 * renders again only the rows that show a countdown.
 */
export function useQuotaWaitClock(waiting: boolean): number {
  return useSyncExternalStore(waiting ? subscribeSecondClock : subscribePaused, snapshot, snapshot);
}
