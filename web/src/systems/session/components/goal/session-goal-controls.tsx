import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_inspector";
import { useLocale } from "@compozy/i18n/react";
import { useId, useState } from "react";
import { CheckCircle2, Pause, Play, Square, X } from "@compozy/ui/icons";

import {
  Button,
  ConfirmDialog,
  Spinner,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";

import type { SessionGoalSnapshot } from "./goal-status-types";
import type { GoalControlAction } from "@/systems/loops";

export interface SessionGoalControlsProps {
  snapshot: SessionGoalSnapshot | null;
  pendingAction?: GoalControlAction;
  continuationDisabledReason?: string;
  onPause?: () => void;
  onResume?: () => void;
  onApprove?: () => void;
  onStop?: () => void;
  onClear?: () => void;
}

/** Selects the permitted Goal control, retaining Pause while external work is live. */
function primaryAction(
  { snapshot, onPause, onResume, onApprove, onClear }: SessionGoalControlsProps,
  locale: Locale
) {
  if (!snapshot) return null;
  if (!snapshot.live) {
    return onClear
      ? {
          action: "clear" as const,
          label: m.session_inspector_clear_goal({}, { locale }),
          pending: m.session_inspector_clearing({}, { locale }),
          Icon: X,
          onAct: onClear,
          hint: m.session_inspector_hide_this_goal_its_run_history_is_kept({}, { locale }),
        }
      : null;
  }
  if (snapshot.run_status === "needs-approval") {
    return onApprove
      ? {
          action: "approve" as const,
          label: m.session_inspector_approve_goal({}, { locale }),
          pending: m.session_inspector_approving({}, { locale }),
          Icon: CheckCircle2,
          onAct: onApprove,
          hint: m.session_inspector_approve_the_requested_continuation_of_this_goal({}, { locale }),
        }
      : null;
  }
  if (snapshot.status === "paused" || snapshot.run_status === "paused") {
    return onResume
      ? {
          action: "resume" as const,
          label: m.session_inspector_resume_goal({}, { locale }),
          pending: m.session_inspector_resuming({}, { locale }),
          Icon: Play,
          onAct: onResume,
          hint: m.session_inspector_continue_this_goal_from_its_saved_progress({}, { locale }),
        }
      : null;
  }
  if (snapshot.pause_requested && onPause)
    return {
      action: "pause" as const,
      label: m.session_inspector_pausing({}, { locale }),
      pending: m.session_inspector_pausing({}, { locale }),
      Icon: Pause,
      onAct: onPause,
      hint: m.session_inspector_the_current_goal_turn_is_being_interrupted_no({}, { locale }),
    };
  return (snapshot.status === "active" || snapshot.status === "waiting") && onPause
    ? {
        action: "pause" as const,
        label: m.session_inspector_pause_goal({}, { locale }),
        pending: m.session_inspector_pausing({}, { locale }),
        Icon: Pause,
        onAct: onPause,
        hint: m.session_inspector_interrupt_the_current_goal_turn_no_further_goal({}, { locale }),
      }
    : null;
}

type PrimaryGoalAction = NonNullable<ReturnType<typeof primaryAction>>;

function GoalPrimaryControl({
  primary,
  pendingAction,
  pauseRequested,
  continuationDisabledReason,
}: {
  primary: PrimaryGoalAction;
  pendingAction?: GoalControlAction;
  pauseRequested: boolean;
  continuationDisabledReason?: string;
}) {
  const [tooltipOpen, setTooltipOpen] = useState(false);
  const tooltipId = useId();
  const disabledReason =
    primary.action === "resume" || primary.action === "approve"
      ? continuationDisabledReason
      : undefined;
  const pending = pendingAction === primary.action;
  return (
    <Tooltip open={tooltipOpen} onOpenChange={setTooltipOpen}>
      <TooltipTrigger
        render={
          <Button
            type="button"
            size="sm"
            variant={primary.action === "clear" ? "quiet" : "secondary"}
            aria-disabled={disabledReason ? true : undefined}
            aria-describedby={tooltipOpen ? tooltipId : undefined}
            className="aria-disabled:text-subtle aria-disabled:hover:bg-surface-2"
            disabled={pendingAction !== undefined || (primary.action === "pause" && pauseRequested)}
            onClick={() => {
              if (!disabledReason) primary.onAct();
            }}
            data-testid={`goal-control-${primary.action}`}
          />
        }
      >
        {pending ? (
          <Spinner className="size-3" />
        ) : (
          <primary.Icon aria-hidden="true" className="size-3" />
        )}
        {pending ? primary.pending : primary.label}
      </TooltipTrigger>
      <TooltipContent role="tooltip" id={tooltipId}>
        {disabledReason ?? primary.hint}
      </TooltipContent>
    </Tooltip>
  );
}

/** Goal controls share their state and objective; stopping retains the run until explicitly cleared. */
export function SessionGoalControls(props: SessionGoalControlsProps) {
  const locale = useLocale();

  // A linked Goal keeps its session when it gets its run, so an open confirmation stays open.
  const goalId = props.snapshot?.goal_session_id || props.snapshot?.run_id || null;
  const [stopGoalId, setStopGoalId] = useState<string | null>(null);
  const primary = primaryAction(props, locale);
  const stoppable = props.snapshot?.live === true && props.onStop !== undefined;
  if (!primary && !stoppable) return null;
  const pending = props.pendingAction !== undefined;
  return (
    <div
      className="-me-2 flex min-w-0 flex-wrap items-center gap-1"
      aria-label={m.session_inspector_goal_controls({}, { locale })}
      role="group"
    >
      {primary ? (
        <GoalPrimaryControl
          primary={primary}
          pendingAction={props.pendingAction}
          pauseRequested={props.snapshot?.pause_requested === true}
          continuationDisabledReason={props.continuationDisabledReason}
        />
      ) : null}
      {stoppable ? (
        <Button
          type="button"
          size="sm"
          variant="quiet"
          disabled={pending}
          onClick={() => setStopGoalId(goalId)}
          data-testid="goal-control-stop"
        >
          {props.pendingAction === "stop" ? (
            <Spinner className="size-3" />
          ) : (
            <Square aria-hidden="true" className="size-3 fill-current" />
          )}
          {props.pendingAction === "stop"
            ? m.session_inspector_stopping({}, { locale })
            : m.session_inspector_stop_goal({}, { locale })}
        </Button>
      ) : null}
      <ConfirmDialog
        open={stopGoalId !== null && stopGoalId === goalId && stoppable}
        onOpenChange={open => {
          if (!open) setStopGoalId(null);
        }}
        title={m.session_inspector_stop_this_goal({}, { locale })}
        description={m.session_inspector_this_interrupts_the_current_goal_turn_and_ends(
          {},
          { locale }
        )}
        note={m.session_inspector_the_session_and_run_history_are_kept_use({}, { locale })}
        confirmLabel={m.session_inspector_stop_goal({}, { locale })}
        cancelLabel={m.session_inspector_keep_goal({}, { locale })}
        icon={Square}
        onConfirm={() => {
          setStopGoalId(null);
          props.onStop?.();
        }}
      />
    </div>
  );
}
