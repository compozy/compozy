import * as m from "@compozy/i18n/messages/session_inspector";
import { useLocale } from "@compozy/i18n/react";
import { useId, useState } from "react";

import { Eyebrow, Pill, Spinner, TranscriptDisclosure, type PillTone } from "@compozy/ui";

import { describeGoalCommandFailure } from "../../lib/session-goal-chat-transport";

import type { GoalComposerAffordance, SessionGoalSnapshot } from "./goal-status-types";
import { SessionGoalControls, type SessionGoalControlsProps } from "./session-goal-controls";
import { SessionGoalStripBody } from "./session-goal-strip-body";

export interface SessionGoalStripProps extends SessionGoalControlsProps {
  snapshot: SessionGoalSnapshot;
  composerAffordance?: GoalComposerAffordance;
  onPrefillComposer?: (text: string) => void;
}

/** Maps durable Goal and run state to the visible status and tone. */
function goalState(snapshot: SessionGoalSnapshot): {
  state: string;
  label: string;
  tone: PillTone;
} {
  if (snapshot.run_status === "canceled")
    return { state: "stopped", label: m.session_inspector_stopped(), tone: "neutral" };
  if (snapshot.run_status === "done" || snapshot.status === "complete")
    return { state: "done", label: m.session_inspector_complete(), tone: "success" };
  if (snapshot.run_status === "failed")
    return { state: "blocked", label: m.session_inspector_failed(), tone: "destructive" };
  if (snapshot.run_status === "needs-approval")
    return { state: "blocked", label: m.session_inspector_needs_approval(), tone: "warning" };
  if (snapshot.run_status === "paused" || snapshot.status === "paused")
    return { state: "paused", label: m.session_inspector_paused(), tone: "warning" };
  if (snapshot.pause_requested)
    return { state: "pausing", label: m.session_inspector_pausing(), tone: "warning" };
  if (snapshot.status === "waiting" && snapshot.live)
    return { state: "waiting", label: m.session_inspector_waiting(), tone: "neutral" };
  if (snapshot.status === "active" && snapshot.live)
    return { state: "active", label: m.session_inspector_active(), tone: "brand" };
  if (snapshot.status === "budget-limited")
    return { state: "blocked", label: m.session_inspector_budget_reached(), tone: "warning" };
  if (snapshot.status === "usage-limited")
    return { state: "blocked", label: m.session_inspector_usage_limit_reached(), tone: "warning" };
  return { state: "blocked", label: m.session_inspector_blocked(), tone: "warning" };
}

/** Explains waiting, control transitions, and wait attention causes on the Goal surface. */
function goalStateGuidance(state: string, cause: SessionGoalSnapshot["cause"]): string | null {
  if (cause === "goal_wait_timeout" || cause === "goal_wait_unavailable") {
    return describeGoalCommandFailure(cause);
  }
  switch (state) {
    case "paused":
      return m.session_inspector_goal_paused_resume_it_explicitly_to_continue();
    case "waiting":
      return m.session_inspector_waiting_for_a_registered_monitor_or_delegated_work();
    case "stopped":
      return m.session_inspector_goal_ended_your_session_and_run_history_are();
    case "pausing":
      return m.session_inspector_interrupting_the_current_goal_turn_no_further_goal();
    default:
      return null;
  }
}

const PENDING_LABEL = {
  get pause() {
    return m.session_inspector_pausing();
  },
  get resume() {
    return m.session_inspector_resuming();
  },
  get approve() {
    return m.session_inspector_approving();
  },
  get stop() {
    return m.session_inspector_stopping();
  },
  get clear() {
    return m.session_inspector_clearing();
  },
};

/** One control surface: explicit state and actions, followed by the objective and its details. */
export function SessionGoalStrip({
  snapshot,
  composerAffordance,
  onPrefillComposer,
  ...controls
}: SessionGoalStripProps) {
  const locale = useLocale();

  const [open, setOpen] = useState(false);
  const detailsId = useId();
  const state = goalState(snapshot);
  const moved = snapshot.bound_session_id !== snapshot.origin_session_id;
  const facts = m.session_inspector_step_turns_used_of_turn_limit(
    { turns_used: snapshot.turns_used, turn_limit: snapshot.turn_limit },
    { locale }
  );
  const pending = controls.pendingAction !== undefined || state.state === "pausing";
  const guidance = goalStateGuidance(state.state, snapshot.cause);
  const label = controls.pendingAction ? PENDING_LABEL[controls.pendingAction] : state.label;

  return (
    <section
      aria-label={m.session_inspector_goal_status({}, { locale })}
      data-testid="session-goal-strip"
      data-state={state.state}
      data-goal-status={snapshot.status}
      data-run-status={snapshot.run_status}
      data-live={snapshot.live ? "true" : "false"}
      data-goal-node={snapshot.node_id}
      data-goal-cause={snapshot.cause || undefined}
      className="min-w-0 border-b border-line py-2"
    >
      <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-2 px-1 pb-1">
        <div className="flex min-w-0 items-center gap-3">
          <Eyebrow className="shrink-0 text-subtle">
            {m.session_inspector_goal({}, { locale })}
          </Eyebrow>
          <Pill
            form="plain"
            tone={state.tone}
            aria-live="polite"
            aria-atomic="true"
            data-testid="goal-control-state"
          >
            {pending ? <Spinner className="size-3" /> : <Pill.Dot data-testid="goal-strip-dot" />}
            {label}
          </Pill>
        </div>
        <SessionGoalControls snapshot={snapshot} {...controls} />
      </div>
      <TranscriptDisclosure
        className="w-full min-w-0 gap-2 font-normal"
        icon={null}
        variant="turn"
        aria-controls={open ? detailsId : undefined}
        data-testid="goal-strip-line"
        expanded={open}
        label={
          <span className="block max-w-full truncate text-small-body text-fg">
            {snapshot.objective}
          </span>
        }
        onToggle={() => setOpen(value => !value)}
        trailing={
          <span
            aria-atomic="true"
            aria-live="polite"
            data-testid="goal-strip-facts"
            className="ml-auto shrink-0 text-transcript-meta text-subtle tabular-nums"
          >
            {moved ? m.session_inspector_moved_facts({ facts }, { locale }) : facts}
          </span>
        }
      />
      {guidance && (!pending || state.state === "pausing") ? (
        <p className="px-1 pt-1 text-transcript-caption text-subtle">{guidance}</p>
      ) : null}
      {snapshot.context.diagnostic ? (
        <p role="status" className="px-1 pt-1 text-transcript-caption text-subtle">
          {m.session_inspector_context_usage_is_unavailable_goal_controls_remain_available(
            {},
            { locale }
          )}
        </p>
      ) : null}
      {open ? (
        <SessionGoalStripBody
          id={detailsId}
          snapshot={snapshot}
          moved={moved}
          composerAffordance={composerAffordance}
          onPrefillComposer={onPrefillComposer}
        />
      ) : null}
    </section>
  );
}
