/** The grouped read of one period. A rolling window is fixed when the screen opens. */
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";

import { useProfileReadScope } from "@/systems/profiles";

import { quietReadOptions } from "../lib/query-options";
import { DEFAULT_QUIET_PERIOD, quietSince, type QuietSearch } from "../lib/quiet-search";
import { useMinuteNow } from "./use-minute-now";

export function useQuietHeartbeats(search: QuietSearch) {
  const now = useMinuteNow();
  const [openedAt] = useState(() => Date.now());
  const { params } = useProfileReadScope();
  const period = search.period ?? DEFAULT_QUIET_PERIOD;
  // "Today" follows the clock, so a window left open overnight does not keep yesterday.
  const since = quietSince(period, period === "today" ? now : openedAt);
  const read = useQuery(
    quietReadOptions({
      ...params,
      since,
      ...(search.instance ? { instance: search.instance } : {}),
      ...(search.reason ? { reason: search.reason } : {}),
    })
  );
  return { read, since, scope: params, now };
}
