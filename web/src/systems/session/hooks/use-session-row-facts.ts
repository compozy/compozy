import type { SessionLaterDetails } from "../lib/session-later";
import { sessionWaitsForQuota } from "../lib/session-quota-wait";
import type { SessionPayload } from "../types";
import { useQuotaWaitClock } from "./use-quota-wait-clock";
import { useSessionLaterDetails } from "./use-session-later-details";

/** What a list row or a board card says about time: the Later facts and the quota countdown. */
export function useSessionRowFacts(session: SessionPayload): {
  details: SessionLaterDetails | null;
  /** The instant that the quota countdown reads. */
  now: number;
} {
  const details = useSessionLaterDetails(session);
  const now = useQuotaWaitClock(sessionWaitsForQuota(session));
  return { details, now };
}
