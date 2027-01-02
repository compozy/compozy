import * as m from "@compozy/i18n/messages/session_inspector";
import { useLocale } from "@compozy/i18n/react";
import { TriangleAlert } from "@compozy/ui/icons";

import { Alert, AlertAction, AlertDescription, AlertTitle, Button } from "@compozy/ui";

import type { GoalComposerAffordance, SessionGoalSnapshot } from "./goal-status-types";
import { SessionGoalStrip } from "./session-goal-strip";
import type { SessionGoalControlsProps } from "./session-goal-controls";

interface SessionGoalHeaderProps extends SessionGoalControlsProps {
  linked?: boolean;
  composerAffordance?: GoalComposerAffordance;
  error?: Error | null;
  actionError?: Error | null;
  refreshing?: boolean;
  onRefresh?: () => void;
  onPrefillComposer?: (text: string) => void;
  snapshot: SessionGoalSnapshot | null;
}

/** Keeps Goal state, controls, and their feedback together above the transcript. */
export function SessionGoalHeader({
  linked,
  composerAffordance,
  error,
  actionError,
  refreshing,
  onRefresh,
  onPrefillComposer,
  snapshot,
  ...controls
}: SessionGoalHeaderProps) {
  const locale = useLocale();

  if (!snapshot && !error && !actionError) return null;
  return (
    <div className="pt-2" data-testid="session-goal-header">
      {snapshot ? (
        <SessionGoalStrip
          snapshot={snapshot}
          linked={linked}
          composerAffordance={composerAffordance}
          onPrefillComposer={onPrefillComposer}
          {...controls}
        />
      ) : null}
      {error ? (
        <Alert
          aria-live="assertive"
          className="mt-2 mb-1"
          data-testid="session-goal-header-error"
          role="alert"
          variant="destructive"
        >
          <TriangleAlert aria-hidden="true" className="size-3.5" />
          <AlertTitle>
            {snapshot
              ? m.session_inspector_couldnt_refresh_the_goal({}, { locale })
              : m.session_inspector_couldnt_load_the_goal({}, { locale })}
          </AlertTitle>
          <AlertDescription>
            {snapshot ? m.session_inspector_showing_the_last_confirmed_state({}, { locale }) : ""}
            {error.message}
          </AlertDescription>
          {onRefresh ? (
            <AlertAction>
              <Button variant="ghost" size="sm" onClick={onRefresh} disabled={refreshing}>
                {refreshing
                  ? m.session_inspector_refreshing({}, { locale })
                  : m.session_inspector_retry({}, { locale })}
              </Button>
            </AlertAction>
          ) : null}
        </Alert>
      ) : null}
      {actionError ? (
        <Alert
          variant="destructive"
          role="alert"
          className="mt-2 mb-1"
          data-testid="session-goal-control-error"
        >
          <TriangleAlert aria-hidden="true" className="size-3.5" />
          <AlertTitle>{m.session_inspector_goal_control_failed({}, { locale })}</AlertTitle>
          <AlertDescription>{actionError.message}</AlertDescription>
        </Alert>
      ) : null}
    </div>
  );
}
