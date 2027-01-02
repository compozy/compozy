import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_inspector";
import { useLocale } from "@compozy/i18n/react";

import { isGoalStarting } from "../../lib/linked-goal";
import { GoalConversationLink } from "./goal-conversation-link";
import type { SessionGoalSnapshot } from "./goal-status-types";

/** Where the Goal works. A Goal without a run never got a place. */
function goalPlace(snapshot: SessionGoalSnapshot, locale: Locale): string {
  if (isGoalStarting(snapshot)) return m.session_inspector_goal_preparing({}, { locale });
  if (!snapshot.run_id) return m.session_inspector_goal_did_not_start({}, { locale });
  if (snapshot.shared_folder) return m.session_inspector_goal_shared_folder({}, { locale });
  return snapshot.branch
    ? m.session_inspector_goal_own_place_branch({ branch: snapshot.branch }, { locale })
    : m.session_inspector_goal_own_place({}, { locale });
}

/** The second line of a linked Goal: its place, and the way to its conversation. */
export function LinkedGoalLine({ snapshot }: { snapshot: SessionGoalSnapshot }) {
  const locale = useLocale();
  const conversation = snapshot.run_id ? snapshot.goal_session_id : undefined;
  return (
    <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 px-1 pt-1 text-transcript-caption text-subtle">
      <span className="min-w-0 wrap-anywhere" data-testid="goal-place">
        {goalPlace(snapshot, locale)}
      </span>
      {conversation ? (
        <GoalConversationLink
          className="-me-2 max-sm:-ms-2"
          sessionId={conversation}
          size="xs"
          variant="quiet"
        />
      ) : null}
    </div>
  );
}
