import * as m from "@compozy/i18n/messages/session_inspector";
import { useLocale } from "@compozy/i18n/react";
import { Alert, AlertActions, AlertDescription, AlertTitle, Button, Spinner } from "@compozy/ui";
import { RefreshCw } from "@compozy/ui/icons";

import { useGoalReplacement } from "../../hooks/use-goal-replacement";
import { isGoalStarting, type GoalReplacement } from "../../lib/linked-goal";

/** A new Goal stops the open one, so the person answers first. */
export function SessionGoalReplaceQuestion({
  workspaceId,
  sessionId,
  question,
}: {
  workspaceId: string;
  sessionId: string;
  question: GoalReplacement;
}) {
  const locale = useLocale();
  const { error, pending, onKeep, onReplace } = useGoalReplacement(
    workspaceId,
    sessionId,
    question
  );
  const starting = isGoalStarting(question.open);
  return (
    <Alert data-testid="session-goal-replace" variant="warning">
      <RefreshCw aria-hidden="true" />
      <AlertTitle>{m.session_inspector_goal_replace_title({}, { locale })}</AlertTitle>
      <AlertDescription className="wrap-anywhere">
        <p>
          {m.session_inspector_goal_replace_open(
            { objective: question.open.objective },
            { locale }
          )}
        </p>
        <p>{m.session_inspector_goal_replace_new({ objective: question.objective }, { locale })}</p>
        <p>
          {starting
            ? m.session_inspector_goal_replace_starting({}, { locale })
            : m.session_inspector_goal_replace_effect({}, { locale })}
        </p>
        {error ? <p className="text-destructive">{error.message}</p> : null}
      </AlertDescription>
      <AlertActions>
        {starting ? null : (
          <Button
            disabled={pending}
            onClick={onReplace}
            size="sm"
            type="button"
            variant="secondary"
          >
            {pending ? <Spinner className="size-3" /> : null}
            {pending
              ? m.session_inspector_goal_replacing({}, { locale })
              : m.session_inspector_goal_replace({}, { locale })}
          </Button>
        )}
        <Button disabled={pending} onClick={onKeep} size="sm" type="button" variant="quiet">
          {m.session_inspector_goal_keep_open({}, { locale })}
        </Button>
      </AlertActions>
    </Alert>
  );
}
