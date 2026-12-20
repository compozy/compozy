import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
import { formatRelativeClock } from "./agent-time";
import type { AgentTeamPlace } from "./agent-team";
import type { AgentInstanceReport } from "../types";

export interface AgentFinding {
  id: string;
  title: string;
  scope: string;
  when: string;
  /** Waiting for a decision from you. */
  waiting: boolean;
  sessionId?: string | null;
  workspaceId: string;
}

const FINDINGS_SHOWN = 5;

const FAILURE_TITLE = (locale: Locale): Record<string, string> => ({
  get failure() {
    return m.agent_a_heartbeat_failed({}, { locale });
  },
  get approval_expired() {
    return m.agent_an_approval_expired({}, { locale });
  },
  get interrupted() {
    return m.agent_a_run_was_interrupted({}, { locale });
  },
  get rotation_failed() {
    return m.agent_it_couldnt_start_a_fresh_conversation({}, { locale });
  },
  get rotation_deferred() {
    return m.agent_a_fresh_conversation_is_waiting({}, { locale });
  },
});

/** Newest proposals first, read from each place's reports. */
export function agentFindings(
  reports: readonly { place: AgentTeamPlace; report: AgentInstanceReport }[],
  now = Date.now(),
  locale: Locale = getLocale()
): AgentFinding[] {
  return [...reports]
    .sort((left, right) => right.report.created_at.localeCompare(left.report.created_at))
    .flatMap(({ place, report }) => {
      const titles =
        report.kind === "proposal"
          ? (report.proposals ?? []).map(proposal => proposal.title)
          : [FAILURE_TITLE(locale)[report.kind] ?? m.agent_it_told_you_something({}, { locale })];
      return titles.map((title, index) => ({
        id: `${report.id}-${index}`,
        title,
        scope: place.label,
        when: formatRelativeClock(report.created_at, now, locale) ?? "",
        waiting: report.state === "pending",
        sessionId: place.instance.main_session_id,
        workspaceId: place.instance.workspace_id,
      }));
    })
    .slice(0, FINDINGS_SHOWN);
}
