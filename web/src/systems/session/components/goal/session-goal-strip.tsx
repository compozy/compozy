import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_inspector";
import { useLocale } from "@compozy/i18n/react";
import { useId, useState } from "react";

import { Eyebrow, Pill, Spinner, TranscriptDisclosure, type PillTone } from "@compozy/ui";

import { isGoalStarting } from "../../lib/linked-goal";
import { describeGoalCommandFailure } from "../../lib/session-goal-chat-transport";

import type { GoalComposerAffordance, SessionGoalSnapshot } from "./goal-status-types";
import { LinkedGoalLine } from "./linked-goal-line";
import { SessionGoalControls, type SessionGoalControlsProps } from "./session-goal-controls";
import { SessionGoalStripBody } from "./session-goal-strip-body";

export interface SessionGoalStripProps extends SessionGoalControlsProps {
  snapshot: SessionGoalSnapshot;
  /** The Goal of an always-on agent, shown in the main chat while it runs in its own session. */
  linked?: boolean;
  composerAffordance?: GoalComposerAffordance;
  onPrefillComposer?: (text: string) => void;
}

/** Maps durable Goal and run state to the visible status and tone. */
function goalState(
  snapshot: SessionGoalSnapshot,
  locale: Locale
): {
  state: string;
  label: string;
  tone: PillTone;
} {
  if (snapshot.run_status === "canceled")
    return {
      state: "stopped",
      label: m.session_inspector_stopped({}, { locale }),
      tone: "neutral",
    };
  if (snapshot.run_status === "done" || snapshot.status === "complete")
    return { state: "done", label: m.session_inspector_complete({}, { locale }), tone: "success" };
  if (snapshot.run_status === "failed")
    return {
      state: "blocked",
      label: m.session_inspector_failed({}, { locale }),
      tone: "destructive",
    };
  if (snapshot.run_status === "needs-approval")
    return {
      state: "blocked",
      label: m.session_inspector_needs_approval({}, { locale }),
      tone: "warning",
    };
  if (snapshot.run_status === "paused" || snapshot.status === "paused")
    return { state: "paused", label: m.session_inspector_paused({}, { locale }), tone: "warning" };
  if (snapshot.pause_requested)
    return {
      state: "pausing",
      label: m.session_inspector_pausing({}, { locale }),
      tone: "warning",
    };
  if (snapshot.status === "waiting" && snapshot.live)
    return {
      state: "waiting",
      label: m.session_inspector_waiting({}, { locale }),
      tone: "neutral",
    };
  if (snapshot.status === "active" && snapshot.live)
    return { state: "active", label: m.session_inspector_active({}, { locale }), tone: "brand" };
  if (snapshot.status === "budget-limited")
    return {
      state: "blocked",
      label: m.session_inspector_budget_reached({}, { locale }),
      tone: "warning",
    };
  if (snapshot.status === "usage-limited")
    return {
      state: "blocked",
      label: m.session_inspector_usage_limit_reached({}, { locale }),
      tone: "warning",
    };
  return { state: "blocked", label: m.session_inspector_blocked({}, { locale }), tone: "warning" };
}

/** The words of a linked Goal: it works elsewhere, so its state names the work, not this chat. */
function linkedGoalState(
  snapshot: SessionGoalSnapshot,
  locale: Locale
): ReturnType<typeof goalState> {
  if (isGoalStarting(snapshot))
    return {
      state: "starting",
      label: m.session_inspector_goal_starting({}, { locale }),
      tone: "neutral",
    };
  const state = goalState(snapshot, locale);
  if (state.state === "active")
    return { ...state, label: m.session_inspector_goal_working({}, { locale }) };
  if (state.state === "done")
    return { ...state, label: m.session_inspector_goal_finished({}, { locale }) };
  return state;
}

/** Causes that hold a Goal and that the person can act on. */
const EXPLAINED_CAUSES: ReadonlySet<string> = new Set([
  "goal_wait_timeout",
  "goal_wait_unavailable",
  "instance_paused",
  "instance_budget_exhausted",
]);

/** Explains waiting, control transitions, and wait attention causes on the Goal surface. */
function goalStateGuidance(
  state: string,
  { cause, run_status: runStatus }: SessionGoalSnapshot,
  linked: boolean,
  locale: Locale
): string | null {
  if (cause && EXPLAINED_CAUSES.has(cause)) return describeGoalCommandFailure(cause, locale);
  if (linked && runStatus === "needs-approval")
    return m.session_inspector_goal_waits_for_approval({}, { locale });
  if (linked && state === "paused") return m.session_inspector_goal_linked_paused({}, { locale });
  if (linked && state === "stopped") return m.session_inspector_goal_linked_stopped({}, { locale });
  switch (state) {
    case "paused":
      return m.session_inspector_goal_paused_resume_it_explicitly_to_continue({}, { locale });
    case "waiting":
      return m.session_inspector_waiting_for_a_registered_monitor_or_delegated_work({}, { locale });
    case "stopped":
      return m.session_inspector_goal_ended_your_session_and_run_history_are({}, { locale });
    case "pausing":
      return m.session_inspector_interrupting_the_current_goal_turn_no_further_goal({}, { locale });
    default:
      return null;
  }
}

const PENDING_LABEL = (locale: Locale) => ({
  get pause() {
    return m.session_inspector_pausing({}, { locale });
  },
  get resume() {
    return m.session_inspector_resuming({}, { locale });
  },
  get approve() {
    return m.session_inspector_approving({}, { locale });
  },
  get stop() {
    return m.session_inspector_stopping({}, { locale });
  },
  get clear() {
    return m.session_inspector_clearing({}, { locale });
  },
});

/** What the strip says: one state, its words, its step count and the help for a held Goal. */
function goalStripView(
  snapshot: SessionGoalSnapshot,
  linked: boolean,
  pendingAction: SessionGoalControlsProps["pendingAction"],
  locale: Locale
) {
  const { state, label, tone } = linked
    ? linkedGoalState(snapshot, locale)
    : goalState(snapshot, locale);
  const moved = snapshot.bound_session_id !== snapshot.origin_session_id;
  const steps = m.session_inspector_step_turns_used_of_turn_limit(
    { turns_used: snapshot.turns_used, turn_limit: snapshot.turn_limit },
    { locale }
  );
  // A Goal that waits for its run has no steps yet.
  const ownFacts = linked && !snapshot.run_id ? null : steps;
  const pending = pendingAction !== undefined || state === "pausing" || state === "starting";
  return {
    state,
    tone,
    moved,
    pending,
    label: pendingAction ? PENDING_LABEL(locale)[pendingAction] : label,
    facts: moved ? m.session_inspector_moved_facts({ facts: steps }, { locale }) : ownFacts,
    guidance:
      !pending || state === "pausing" ? goalStateGuidance(state, snapshot, linked, locale) : null,
  };
}

/** One control surface: explicit state and actions, followed by the objective and its details. */
export function SessionGoalStrip({
  snapshot,
  linked = false,
  composerAffordance,
  onPrefillComposer,
  ...controls
}: SessionGoalStripProps) {
  const locale = useLocale();

  const [open, setOpen] = useState(false);
  const detailsId = useId();
  const { state, label, tone, facts, guidance, moved, pending } = goalStripView(
    snapshot,
    linked,
    controls.pendingAction,
    locale
  );

  return (
    <section
      aria-label={m.session_inspector_goal_status({}, { locale })}
      data-testid="session-goal-strip"
      data-state={state}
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
            tone={tone}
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
            {facts}
          </span>
        }
      />
      {guidance ? (
        <p className="px-1 pt-1 text-transcript-caption text-subtle">{guidance}</p>
      ) : null}
      {linked ? <LinkedGoalLine snapshot={snapshot} /> : null}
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
