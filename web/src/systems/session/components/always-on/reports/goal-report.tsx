import type { SessionReportData } from "@compozy/client-core";
import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";

import type { GoalEnding, GoalReportView } from "../../../lib/goal-report";
import { goalVerdictLabel } from "../../../lib/goal-verdict";
import { reportClock } from "../../../lib/session-away";
import type { ReportAgent } from "../../../lib/session-report-identity";
import { GoalConversationLink } from "../../goal/goal-conversation-link";
import { Notice } from "./report-entry";

const TITLES: Record<GoalEnding, typeof m.session_background_goal_result_done> = {
  done: m.session_background_goal_result_done,
  failed: m.session_background_goal_result_failed,
  stopped: m.session_background_goal_result_stopped,
  exhausted: m.session_background_goal_result_exhausted,
  unfinished: m.session_background_goal_result_unfinished,
};

function GoalReportDetail({ goal }: { goal: GoalReportView }) {
  const locale = useLocale();
  return (
    <div className="flex flex-col gap-2 text-small-body text-muted-foreground wrap-anywhere">
      {goal.failure ? <p className="text-fg">{goal.failure}</p> : null}
      {goal.outcome ? (
        <p>
          {m.session_background_goal_result_verdict(
            { verdict: goalVerdictLabel(goal.outcome, locale) },
            { locale }
          )}
        </p>
      ) : null}
      {goal.blockingIssues.length > 0 ? (
        <div className="flex flex-col gap-1">
          <p className="font-medium text-fg">
            {m.session_background_goal_result_issues({}, { locale })}
          </p>
          <ul className="list-disc ps-4">
            {goal.blockingIssues.map(issue => (
              <li key={issue}>{issue}</li>
            ))}
          </ul>
        </div>
      ) : null}
      {goal.branch ? (
        <p>{m.session_background_goal_result_branch({ branch: goal.branch }, { locale })}</p>
      ) : null}
    </div>
  );
}

/** The result of a linked Goal, told one time in the main chat. */
export function GoalReport({
  agent,
  data,
  goal,
}: {
  agent: ReportAgent;
  data: SessionReportData;
  goal: GoalReportView;
}) {
  const locale = useLocale();
  const hasDetail = goal.failure || goal.outcome || goal.branch || goal.blockingIssues.length > 0;
  return (
    <Notice
      actions={
        goal.sessionId ? (
          <GoalConversationLink sessionId={goal.sessionId} size="sm" variant="secondary" />
        ) : undefined
      }
      agent={agent}
      body={goal.objective}
      detail={hasDetail ? <GoalReportDetail goal={goal} /> : undefined}
      state={goal.ending === "failed" ? "failed" : undefined}
      title={TITLES[goal.ending]({}, { locale })}
      when={reportClock(data.created_at)}
    />
  );
}
