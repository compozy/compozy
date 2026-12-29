import * as m from "@compozy/i18n/messages/session_list";
import type { SessionPayload } from "../types";

/** COPY.md: the lineage label once a subagent's parent session is gone. */
export const getSubagentOfDeletedSession = m.session_list_subagent_of_a_deleted_session;

/** Chip counts, structurally the subagent components' `SubagentCounts`. */
export interface SessionSubagentCounts {
  live: number;
  total: number;
  failed: number;
  attention: number;
}

/**
 * The parent row's `subagent_summary` as chip counts; `null` when it has none.
 *
 * `failed` counts only failures that still ask for a look. The daemon keeps the
 * full count in the row but leaves a seen failure out of `most_urgent`. The chip
 * needs the parent's own turn to turn `running` into `delegated`, and the
 * stream-fed roster yields counts (`subagentCounts`) but no `most_urgent`, so
 * counts stay the one chip input.
 */
export function sessionSubagentCounts(session: SessionPayload): SessionSubagentCounts | null {
  const summary = session.subagent_summary;
  if (!summary || summary.total <= 0) return null;
  const urgent = summary.most_urgent === "failed" || summary.most_urgent === "attention";
  return {
    live: summary.live,
    total: summary.total,
    failed: urgent ? summary.failed : 0,
    attention: summary.attention,
  };
}
