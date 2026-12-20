import { useLocale } from "@compozy/i18n/react";
import { useQuery } from "@tanstack/react-query";

import { daemonReadiness, daemonRecovery, type DaemonRecovery } from "../lib/daemon-readiness";
import { runtimeIdentityOptions } from "../lib/query-options";
import type { RuntimeIdentityPayload } from "../types";

const RECOVERING_REFETCH_INTERVAL_MS = 2_000;
const SETTLED_REFETCH_INTERVAL_MS = 10_000;

/** The shared identity query is read faster while the runtime recovers. */
export function recoveryRefetchInterval(query: {
  state: { data?: RuntimeIdentityPayload };
}): number {
  const recovering = daemonReadiness(query.state.data?.daemon)?.phase === "serving";
  return recovering ? RECOVERING_REFETCH_INTERVAL_MS : SETTLED_REFETCH_INTERVAL_MS;
}

/**
 * The runtime's session recovery after a restart, or null once it is fully ready. The shared
 * identity query is read faster while recovery runs, so the notice clears soon after it ends.
 * A failed identity read says nothing about the runtime's phase, so the last answer's notice is
 * hidden until the next successful response.
 */
export function useDaemonRecovery(): DaemonRecovery | null {
  const locale = useLocale();
  const query = useQuery({
    ...runtimeIdentityOptions(),
    select: (status: RuntimeIdentityPayload) => daemonRecovery(status.daemon, locale),
    refetchInterval: recoveryRefetchInterval,
  });
  if (query.isError) return null;
  return query.data ?? null;
}
