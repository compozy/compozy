import { useLocale } from "@compozy/i18n/react";

import {
  subagentDisplay,
  subagentWaitsForQuota,
  type SubagentDisplay,
} from "../components/subagents/subagent-format";
import type { SubagentView } from "../components/subagents/types";
import { useQuotaWaitClock } from "./use-quota-wait-clock";

/** `subagentDisplay` for a surface that shows the state word: its quota countdown stays current. */
export function useSubagentDisplay(
  subagent: SubagentView,
  options: { stale?: boolean } = {}
): SubagentDisplay {
  const locale = useLocale();
  const now = useQuotaWaitClock(subagentWaitsForQuota(subagent));
  return subagentDisplay(subagent, { stale: options.stale, now }, locale);
}
