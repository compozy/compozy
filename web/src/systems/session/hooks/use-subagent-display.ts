import { useLocale } from "@compozy/i18n/react";

import {
  isSubagentOffline,
  subagentDisplay,
  subagentWaitsForQuota,
  type SubagentDisplay,
} from "../components/subagents/subagent-format";
import type { SubagentView } from "../components/subagents/types";
import { useQuotaWaitClock } from "./use-quota-wait-clock";

/** The instant that a row's word reads: the quota countdown and the time since the last contact. */
export function useSubagentWordClock(subagent: SubagentView): number {
  return useQuotaWaitClock(subagentWaitsForQuota(subagent) || isSubagentOffline(subagent));
}

/** `subagentDisplay` for a surface that shows the state word: its times stay current. */
export function useSubagentDisplay(
  subagent: SubagentView,
  options: { stale?: boolean } = {}
): SubagentDisplay {
  const locale = useLocale();
  const now = useSubagentWordClock(subagent);
  return subagentDisplay(subagent, { stale: options.stale, now }, locale);
}
