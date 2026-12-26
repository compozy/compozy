import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { Check, RotateCcw, ShieldCheck, type LucideIcon } from "@compozy/ui/icons";

import { formatRelativeTime, type PillTone, type StateGlyphState } from "@compozy/ui";

import type { LoopNodeInventoryItem, LoopNodeInventoryState } from "../types";
import { readQuarantineEntry } from "./loop-quarantine-entry";
import { humanizeLoopNodeId } from "./loop-node-labels";

/**
 * Inventory presentation model (US-024 AC-2, VC-R5). The daemon owns the page,
 * its order, and its filters; this module only turns one row into the sentence
 * an operator reads — the reason it is in this state and how long it has been
 * there, both taken from the row's own fields.
 */

export const LOOP_NODE_INVENTORY_LABELS = (locale = getLocale()) =>
  ({
    waiting: m.loops_waiting_2({}, { locale }),
    quarantined: m.loops_needs_a_decision_2({}, { locale }),
    attention: m.loops_needs_attention({}, { locale }),
    retrying: m.loops_retrying_2({}, { locale }),
  }) as const satisfies Record<LoopNodeInventoryState, string>;

export const LOOP_NODE_INVENTORY_TONES = {
  waiting: "info",
  quarantined: "warning",
  attention: "warning",
  retrying: "neutral",
} as const satisfies Record<LoopNodeInventoryState, PillTone>;

/** Canonical `StateGlyph` per inventory state (quarantine needs a decision, retries wait their turn). */
export const LOOP_NODE_INVENTORY_GLYPHS = {
  waiting: "queued",
  quarantined: "attention",
  attention: "attention",
  retrying: "queued",
} as const satisfies Record<LoopNodeInventoryState, StateGlyphState>;

const INVENTORY_EMPTY_ICONS = {
  waiting: Check,
  quarantined: ShieldCheck,
  attention: Check,
  retrying: RotateCcw,
} as const satisfies Record<LoopNodeInventoryState, LucideIcon>;

export interface LoopNodeInventoryRowView {
  key: string;
  runId: string;
  loopName: string;
  nodeId: string;
  label: string;
  itemIndex: number;
  generation: number;
  state: LoopNodeInventoryState;
  /** Plain-language reason this row is in this state. */
  reason: string;
  /** `49m` — time in this state, from `state_at`. */
  age: string;
  /** Seconds in this state, from `state_at` or the daemon's `age_seconds`. */
  ageSeconds: number;
  /** Plain secondary line under the step name. */
  micro: string;
}

export { isLoopNodeInventoryState, LOOP_NODE_INVENTORY_STATES } from "./loop-node-inventory-state";

/** `1080` → `18m`; the inventory's age column form. */
export function inventoryAgeLabel(seconds: number, locale = getLocale()): string {
  if (!Number.isFinite(seconds) || seconds < 0) return "—";
  if (seconds < 60) return m.loops_value_s({ value: Math.floor(seconds) }, { locale });
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return m.loops_minutes_m({ minutes }, { locale });
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return m.loops_hours_h({ hours }, { locale });
  return m.loops_value_d({ value: Math.floor(hours / 24) }, { locale });
}

const waitReasonForLocale = (locale = getLocale()): Record<string, string> => ({
  timer: m.loops_timer({}, { locale }),
  event: m.loops_event({}, { locale }),
  approval_escalation: m.loops_approval({}, { locale }),
});

const attentionReasonForLocale = (locale = getLocale()): Record<string, string> => ({
  silence: m.loops_no_activity_for_a_while({}, { locale }),
  dependency_quarantined: m.loops_waiting_on_a_step_that_needs_a_decision({}, { locale }),
  expired_wait: m.loops_waited_too_long_with_no_fallback({}, { locale }),
});

const upgradeQuarantineSummaryForLocale = (locale = getLocale()): Record<string, string> => ({
  upgrade_unclassified: m.loops_stopped_during_upgrade({}, { locale }),
  retired_task_gate: m.loops_blocked_on_a_retired_task_check({}, { locale }),
  retired_watch_event: m.loops_waiting_on_a_retired_event({}, { locale }),
  retired_watch_field: m.loops_uses_a_retired_filter_field({}, { locale }),
});

function waitReason(item: LoopNodeInventoryItem, nowMs: number, locale = getLocale()): string {
  const wait = item.wait;
  if (!wait) return m.loops_waiting({}, { locale });
  const kind = waitReasonForLocale(locale)[wait.kind] ?? wait.kind;
  if (wait.kind === "timer" && wait.resume_at) {
    return m.loops_kind_resumes_value(
      { kind, value: formatRelativeTime(wait.resume_at, nowMs, locale) },
      { locale }
    );
  }
  if (wait.kind === "approval_escalation") {
    return wait.escalation_cursor > 0
      ? m.loops_kind_escalated_escalation_cursor(
          { kind, escalation_cursor: wait.escalation_cursor },
          { locale }
        )
      : m.loops_kind_awaiting_a_decision({ kind }, { locale });
  }
  return kind;
}

function quarantineReason(item: LoopNodeInventoryItem, locale = getLocale()): string {
  const entry = readQuarantineEntry(item.control?.quarantine_entry);
  if (!entry) return m.loops_needs_a_decision({}, { locale });
  const upgradeSummary = entry.reason
    ? upgradeQuarantineSummaryForLocale(locale)[entry.reason]
    : undefined;
  if (upgradeSummary) {
    return entry.target ? `${upgradeSummary} · ${entry.target}` : upgradeSummary;
  }
  const episodes = entry.episodes.length;
  const attempts = entry.attemptCount;
  const parts = [
    attempts === 1
      ? m.loops_attempts_one({}, { locale })
      : attempts > 0
        ? m.loops_attempts_tries({ attempts }, { locale })
        : null,
    episodes > 1 ? m.loops_episodes_times({ episodes }, { locale }) : null,
    entry.target === "" ? null : entry.target,
  ].filter(Boolean);
  return parts.length === 0 ? m.loops_needs_a_decision({}, { locale }) : parts.join(" · ");
}

function retryReason(item: LoopNodeInventoryItem, nowMs: number, locale = getLocale()): string {
  const output = item.output;
  if (!output) return m.loops_retrying({}, { locale });
  const parts = [
    output.attempt ? m.loops_attempt_attempt({ attempt: output.attempt }, { locale }) : null,
    output.failure_class
      ? m.loops_failure_class_failure({ failure_class: output.failure_class }, { locale })
      : null,
    output.next_attempt_at
      ? m.loops_next_value(
          { value: formatRelativeTime(output.next_attempt_at, nowMs, locale) },
          { locale }
        )
      : null,
  ].filter(Boolean);
  return parts.length === 0 ? m.loops_retrying({}, { locale }) : parts.join(" · ");
}

function rowReason(item: LoopNodeInventoryItem, nowMs: number, locale = getLocale()): string {
  switch (item.state) {
    case "waiting":
      return waitReason(item, nowMs, locale);
    case "quarantined":
      return quarantineReason(item, locale);
    case "attention":
      return (
        attentionReasonForLocale(locale)[item.control?.attention_flag ?? ""] ??
        item.control?.attention_reason ??
        m.loops_flagged_for_attention({}, { locale })
      );
    case "retrying":
      return retryReason(item, nowMs, locale);
    default:
      return item.state;
  }
}

/**
 * Seconds this row has been in its state. `waiting` rows carry the daemon's own
 * `age_seconds`; everything else derives from `state_at` against the supplied
 * clock, so a fixture and the live page agree without a wall-clock read here.
 */
export function inventoryAgeSeconds(item: LoopNodeInventoryItem, nowMs: number): number {
  if (item.state === "waiting" && item.wait) return item.wait.age_seconds;
  const stateAt = Date.parse(item.state_at);
  if (Number.isNaN(stateAt)) return 0;
  return Math.max(0, Math.floor((nowMs - stateAt) / 1000));
}

export function buildInventoryRow(
  item: LoopNodeInventoryItem,
  nowMs: number,
  locale = getLocale()
): LoopNodeInventoryRowView {
  const ageSeconds = inventoryAgeSeconds(item, nowMs);
  return {
    key: `${item.loop_run_id}:${item.node_id}:${item.item_index}`,
    runId: item.loop_run_id,
    loopName: item.loop_name,
    nodeId: item.node_id,
    label: humanizeLoopNodeId(item.node_id),
    itemIndex: item.item_index,
    generation: item.generation,
    state: item.state,
    reason: rowReason(item, nowMs, locale),
    age: inventoryAgeLabel(ageSeconds, locale),
    ageSeconds,
    micro: m.loops_round_generation_2({ generation: item.generation }, { locale }),
  };
}

/** Truthful, filter-aware empty copy — never "nothing is waiting" under a filter. */
export function inventoryEmptyCopy(
  state: LoopNodeInventoryState,
  filtered: boolean,
  locale = getLocale()
): { title: string; description: string; icon: LucideIcon } {
  const icon = INVENTORY_EMPTY_ICONS[state];
  if (filtered) {
    return {
      title: m.loops_nothing_matches_these_filters({}, { locale }),
      description: m.loops_no_value_steps_match_the_loop_and_run(
        { value: LOOP_NODE_INVENTORY_LABELS(locale)[state].toLowerCase() },
        { locale }
      ),
      icon,
    };
  }
  switch (state) {
    case "waiting":
      return {
        title: m.loops_nothing_is_waiting({}, { locale }),
        description: m.loops_no_step_in_this_project_is_waiting_on({}, { locale }),
        icon,
      };
    case "quarantined":
      return {
        title: m.loops_nothing_needs_a_decision({}, { locale }),
        description: m.loops_no_step_is_waiting_for_a_decision_right({}, { locale }),
        icon,
      };
    case "attention":
      return {
        title: m.loops_nothing_needs_attention({}, { locale }),
        description: m.loops_no_step_is_flagged_steps_show_up_here({}, { locale }),
        icon,
      };
    case "retrying":
      return {
        title: m.loops_nothing_is_retrying({}, { locale }),
        description: m.loops_no_step_is_retrying_retrying_steps_show_their({}, { locale }),
        icon,
      };
    default:
      return { title: m.loops_nothing_here({}, { locale }), description: "", icon: Check };
  }
}
