/** The current minute. Elapsed times on the case screens move once a minute, not every second. */
import { useSyncExternalStore } from "react";

import { subscribeSecondClock } from "@/hooks/use-second-clock";

const minuteOf = () => Math.floor(Date.now() / 60_000) * 60_000;

const subscribe = (listener: () => void) => subscribeSecondClock(() => listener());

export function useMinuteNow(): number {
  return useSyncExternalStore(subscribe, minuteOf, minuteOf);
}
