import { useLocale } from "@compozy/i18n/react";
import { useQuery } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
// Deep imports: the session barrel imports this system.
import {
  SESSION_NAME_STALE_TIME_MS,
  sessionScopedDetailOptions,
} from "@/systems/session/lib/query-options";
import { getSessionDisplayTitle } from "@/systems/session/lib/session-display-title";

/** The title of a session of the profile. Its ID stands in while the title is not known. */
export function useSessionName(computerId: ComputerId, profile: string, sessionId: string): string {
  const locale = useLocale();
  const { data } = useQuery({
    ...sessionScopedDetailOptions(sessionId, { profile }, { computerId, liveTail: false }),
    staleTime: SESSION_NAME_STALE_TIME_MS,
  });
  return data ? getSessionDisplayTitle(data, undefined, locale) : sessionId;
}
