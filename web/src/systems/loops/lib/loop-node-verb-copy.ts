import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { formatRelativeTime } from "@compozy/ui";

import { loopStatusLabel } from "./loop-formatters";
import type { LoopNodePauseMode, LoopNodeVerb, LoopRunVerb } from "./loop-node-controls";
import type { LoopNodeLifecycle } from "./loop-node-lifecycle";

/**
 * Confirm copy for every state-changing verb (PRD UI/UX: "every destructive or
 * state-changing action confirms with the current state it acts on").
 *
 * `state` is the strip the dialog shows above its footer — it restates what the
 * daemon currently says about the subject, so the operator confirms against
 * present truth rather than the state they last saw on screen.
 */

export interface LoopVerbConfirmCopy {
  eyebrow: string;
  title: string;
  body: string;
  confirmLabel: string;
  cancelLabel: string;
  tone: "destructive" | "warning" | "brand" | "neutral";
  /** Mono trail naming the event the verb will produce. */
  micro: string;
}

function attentionClause(node: LoopNodeLifecycle, now: number, locale: Locale): string | null {
  if (node.attentionFlag === "") return null;
  const flag = node.attentionReason || node.attentionFlag;
  const evidence =
    node.lastEvidenceAt === null
      ? null
      : m.loops_last_evidence_value(
          { value: formatRelativeTime(node.lastEvidenceAt, now, locale) },
          { locale }
        );
  return [m.loops_flagged_flag({ flag }, { locale }), evidence].filter(Boolean).join(" · ");
}

function withAttention(base: string, node: LoopNodeLifecycle, now: number, locale: Locale): string {
  const attention = attentionClause(node, now, locale);
  return attention ? `${base} · ${attention}` : base;
}

/**
 * The one-line current-state strip: what the daemon says right now. A dialog passes
 * `useRelativeTick` as `now`, so its relative times advance while it is open.
 */
export function loopNodeStateStrip(
  node: LoopNodeLifecycle,
  now: number,
  locale = getLocale()
): string {
  switch (node.state) {
    case "quarantined": {
      const attempts = node.quarantineEntry?.attemptCount ?? 0;
      const episodes = node.quarantineEntry?.episodes.length ?? 0;
      return withAttention(
        [
          m.loops_label_needs_a_decision({ label: node.label }, { locale }),
          attempts > 0 ? m.loops_attempts_tries({ attempts }, { locale }) : null,
          episodes > 1 ? m.loops_episodes_times({ episodes }, { locale }) : null,
        ]
          .filter(Boolean)
          .join(" · "),
        node,
        now,
        locale
      );
    }
    case "paused":
      return withAttention(
        m.loops_nodeid_is_paused_value(
          {
            nodeId: node.nodeId,
            value: node.pauseProvenance?.actor_id
              ? m.loops_by_actor_id({ actor_id: node.pauseProvenance.actor_id }, { locale })
              : "",
          },
          { locale }
        ),
        node,
        now,
        locale
      );
    case "waiting": {
      const wait = node.waits[0];
      return withAttention(
        m.loops_nodeid_is_waiting_value(
          { nodeId: node.nodeId, value: wait ? ` · ${wait.kind}` : "" },
          { locale }
        ),
        node,
        now,
        locale
      );
    }
    case "retrying":
      return withAttention(
        [
          m.loops_nodeid_is_retrying({ nodeId: node.nodeId }, { locale }),
          node.attempt ? m.loops_attempt_attempt({ attempt: node.attempt }, { locale }) : null,
          node.nextAttemptAt
            ? m.loops_next_value(
                { value: formatRelativeTime(node.nextAttemptAt, now, locale) },
                { locale }
              )
            : null,
        ]
          .filter(Boolean)
          .join(" · "),
        node,
        now,
        locale
      );
    case "canceling":
      return withAttention(
        m.loops_nodeid_is_cancelstate(
          { nodeId: node.nodeId, cancelState: node.cancelState },
          { locale }
        ),
        node,
        now,
        locale
      );
    case "canceled":
      return withAttention(
        m.loops_nodeid_is_canceled({ nodeId: node.nodeId }, { locale }),
        node,
        now,
        locale
      );
    default:
      return withAttention(
        m.loops_nodeid_is_value(
          { nodeId: node.nodeId, value: node.outputStatus || m.loops_running({}, { locale }) },
          { locale }
        ),
        node,
        now,
        locale
      );
  }
}

export interface LoopRunStateStripInput {
  runId: string;
  status: string;
  generation: number;
  inFlightCount?: number;
  waitingOnYouCount?: number;
  elapsedLabel?: string;
}

/** Run confirm strip: identity + non-zero lane counts + elapsed. */
export function loopRunStateStrip(input: LoopRunStateStripInput, locale = getLocale()): string {
  const inFlight = input.inFlightCount ?? 0;
  const waiting = input.waitingOnYouCount ?? 0;
  return [
    m.loops_runid_is_value(
      { runId: input.runId, value: loopStatusLabel(input.status, locale).toLowerCase() },
      { locale }
    ),
    inFlight > 0
      ? m.loops_inflight_value_in_flight(
          {
            inFlight,
            value: inFlight === 1 ? m.loops_lane({}, { locale }) : m.loops_lanes({}, { locale }),
          },
          { locale }
        )
      : null,
    waiting > 0 ? m.loops_waiting_waiting_on_you({ waiting }, { locale }) : null,
    m.loops_round_generation({ generation: input.generation }, { locale }),
    input.elapsedLabel ? input.elapsedLabel : null,
  ]
    .filter(Boolean)
    .join(" · ");
}

const NODE_VERB_COPY = (
  locale = getLocale()
): Record<
  Exclude<LoopNodeVerb, "amend" | "open-quarantine" | "rerun">,
  (node: LoopNodeLifecycle, pauseMode: LoopNodePauseMode) => LoopVerbConfirmCopy
> => ({
  pause: (node, pauseMode) => ({
    eyebrow: m.loops_pause_node({}, { locale }),
    title: m.loops_pause_nodeid({ nodeId: node.nodeId }, { locale }),
    body: m.loops_the_lane_stops_being_scheduled_the_rest_of({}, { locale }),
    confirmLabel: m.loops_pause_lane({}, { locale }),
    cancelLabel: m.loops_keep_running({}, { locale }),
    tone: "brand",
    micro: m.loops_mode_pausemode({ pauseMode }, { locale }),
  }),
  resume: node => ({
    eyebrow: m.loops_resume_node({}, { locale }),
    title: m.loops_resume_nodeid({ nodeId: node.nodeId }, { locale }),
    body: m.loops_the_schedule_and_attempt_counter_from_pause_time({}, { locale }),
    confirmLabel: m.loops_resume_lane({}, { locale }),
    cancelLabel: m.loops_keep_paused({}, { locale }),
    tone: "brand",
    micro: m.loops_picks_up_where_it_left_off({}, { locale }),
  }),
  "resume-reset-attempts": node => ({
    eyebrow: m.loops_resume_node({}, { locale }),
    title: m.loops_resume_nodeid_with_a_clean_attempt_count({ nodeId: node.nodeId }, { locale }),
    body: m.loops_the_retry_delay_is_cleared_and_the_attempt({}, { locale }),
    confirmLabel: m.loops_reset_and_resume({}, { locale }),
    cancelLabel: m.loops_keep_paused({}, { locale }),
    tone: "warning",
    micro: m.loops_attempt_count_starts_over({}, { locale }),
  }),
  "resume-immediate": node => ({
    eyebrow: m.loops_resume_node({}, { locale }),
    title: m.loops_resume_nodeid_now({ nodeId: node.nodeId }, { locale }),
    body: m.loops_the_remaining_backoff_is_skipped_and_the_next({}, { locale }),
    confirmLabel: m.loops_resume_now({}, { locale }),
    cancelLabel: m.loops_keep_paused({}, { locale }),
    tone: "brand",
    micro: m.loops_skips_the_wait_before_the_next_try({}, { locale }),
  }),
  "resume-wait": node => ({
    eyebrow: m.loops_resume_wait({}, { locale }),
    title: m.loops_resume_nodeid_by_hand({ nodeId: node.nodeId }, { locale }),
    body: m.loops_resuming_by_hand_stands_in_for_the_event({}, { locale }),
    confirmLabel: m.loops_resume_lane({}, { locale }),
    cancelLabel: m.loops_keep_waiting({}, { locale }),
    tone: "brand",
    micro: m.loops_resumed_by_you({}, { locale }),
  }),
  cancel: node => ({
    eyebrow: m.loops_cancel_node({}, { locale }),
    title: m.loops_cancel_nodeid({ nodeId: node.nodeId }, { locale }),
    body: m.loops_the_lane_closes_immediately_active_work_is_stopped({}, { locale }),
    confirmLabel: m.loops_cancel_lane({}, { locale }),
    cancelLabel: m.loops_keep_it({}, { locale }),
    tone: "destructive",
    micro: m.loops_stops_immediately({}, { locale }),
  }),
  requeue: node => {
    const episodes = node.quarantineEntry?.episodes.length;
    const nextEpisode =
      episodes === undefined ? "" : m.loops_if_it_fails_again_it_will_need_a({}, { locale });
    return {
      eyebrow: m.loops_retry_step({}, { locale }),
      title: m.loops_retry_label({ label: node.label }, { locale }),
      body: m.loops_the_step_leaves_its_decision_queue_and_runs({ nextEpisode }, { locale }),
      confirmLabel: m.loops_retry_step({}, { locale }),
      cancelLabel: m.loops_keep_waiting({}, { locale }),
      tone: "brand",
      micro: m.loops_recorded_as_retried_by_you({}, { locale }),
    };
  },
});

export function loopNodeVerbConfirmCopy(
  verb: LoopNodeVerb,
  node: LoopNodeLifecycle,
  options?: { pauseMode?: LoopNodePauseMode },
  locale = getLocale()
): LoopVerbConfirmCopy | null {
  if (verb === "open-quarantine" || verb === "amend" || verb === "rerun") return null;
  return NODE_VERB_COPY(locale)[verb](node, options?.pauseMode ?? "drain");
}

const RUN_VERB_COPY = (
  locale = getLocale()
): Record<
  Extract<LoopRunVerb, "cancel">,
  (runId: string, status: string) => LoopVerbConfirmCopy
> => ({
  cancel: (runId, status) => ({
    eyebrow: m.loops_cancel_run({}, { locale }),
    title: m.loops_cancel_run_runid({ runId }, { locale }),
    body: m.loops_the_run_closes_immediately_active_sessions_are_stopped({}, { locale }),
    confirmLabel: m.loops_cancel_run({}, { locale }),
    cancelLabel: m.loops_keep_running({}, { locale }),
    tone: "destructive",
    micro: `status_changed · ${status} → canceled · cause operator_cancel`,
  }),
});

export function loopRunVerbConfirmCopy(
  verb: "cancel",
  runId: string,
  status: string,
  locale = getLocale()
): LoopVerbConfirmCopy {
  return RUN_VERB_COPY(locale)[verb](runId, status);
}
