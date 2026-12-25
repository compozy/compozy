import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type { PillTone } from "@compozy/ui";

import type { LoopRunStatus, LoopTimelineEntry } from "../types";
import { isLoopRunStatus, loopStatusLabel } from "./loop-formatters";
import { loopAttemptLabel } from "./loop-run-fanout-band";
import type { LoopStoryIcon } from "./loop-story-icons";

/**
 * The story, told as beats.
 *
 * Titles arrive already written: the daemon renders each timeline entry into
 * plain English at read time, so the same sentence reaches the page, the CLI and
 * an agent. What this model adds is register — a tone and a glyph per kind — and
 * the arithmetic of coalescing. A status title is the exception: it carries the
 * wire status, so the page says the status by its label, as the CLI does.
 *
 * The one hard rule, in the narrated default register: an event kind is never
 * user-visible text. `node_failed` is a wire value; "the style reviewer failed"
 * is a beat. If a title ever arrives empty, the fallback below writes a sentence
 * rather than printing the enum. The disclosed raw-events lane is the documented
 * exception — it renders `kind` on purpose, so an operator can line the timeline
 * up against the CLI or the logs (`_uiux.md` S5).
 */

export interface LoopStoryBeat {
  key: string;
  /**
   * The wire kind. Never rendered as text in the narrated register; the
   * disclosed raw-events lane shows it deliberately, for CLI/log correlation.
   */
  kind: string;
  seq: number;
  /** Earliest raw sequence this beat covers; equals `seq` unless coalesced. */
  firstSeq: number;
  at: string;
  tone: PillTone;
  icon: LoopStoryIcon;
  title: string;
  /** Raw events folded into this beat. Greater than 1 only for chatter runs. */
  count: number;
  nodeId: string | null;
  generation: number | null;
  /** Attempts are metadata on the beat, never a beat of their own. */
  attemptLabel: string | null;
  /**
   * The run on the other side of a fork, when this beat is one (US-009.EC-3).
   *
   * The timeline entry does not carry it — the daemon records the branch on the
   * run itself — so it is resolved from the run's own `forked_from` / `forks`
   * lineage by matching the round the beat happened in. Null whenever that match
   * cannot be made, because a fork beat pointing at a guessed run is worse than
   * one that only names the fork.
   */
  relatedRunId: string | null;
}

/** A run's fork lineage, exactly as the run projection carries it. */
export interface LoopRunLineage {
  forkedFrom: { run_id: string; generation: number } | null;
  forks: readonly { run_id: string; generation: number }[];
}

interface BeatRegister {
  tone: PillTone;
  icon: LoopStoryIcon;
}

/**
 * Every kind the timeline can carry, classified once.
 *
 * Exhaustive over the generated event-kind union, and typed to stay that way: a
 * kind added to the contract fails typecheck here until its tone and glyph have
 * been chosen. The runtime fallback below stays regardless, for a daemon newer
 * than the client — that is a forward-compatibility question, not a licence to
 * leave a known kind unclassified.
 */
const BEAT_REGISTER: Record<LoopTimelineEntry["kind"], BeatRegister> = {
  // Lifecycle
  generation_started: { tone: "neutral", icon: "round" },
  status_changed: { tone: "neutral", icon: "started" },
  node_running: { tone: "neutral", icon: "started" },
  node_succeeded: { tone: "success", icon: "node-done" },
  node_failed: { tone: "destructive", icon: "node-failed" },
  node_retry_scheduled: { tone: "neutral", icon: "retry" },
  node_paused: { tone: "neutral", icon: "paused" },
  node_resumed: { tone: "info", icon: "resumed" },
  node_canceled: { tone: "neutral", icon: "canceled" },
  node_quarantined: { tone: "attn", icon: "quarantined" },
  node_requeued: { tone: "info", icon: "requeued" },
  node_amended: { tone: "info", icon: "amended" },
  // Waiting on people or on the world
  needs_approval: { tone: "attn", icon: "approval" },
  request_opened: { tone: "attn", icon: "request-opened" },
  request_answered: { tone: "info", icon: "request-answered" },
  request_expired: { tone: "destructive", icon: "request-expired" },
  request_canceled: { tone: "neutral", icon: "canceled" },
  node_wait_started: { tone: "neutral", icon: "waiting" },
  node_wait_resumed: { tone: "info", icon: "resumed" },
  node_attention_flagged: { tone: "attn", icon: "attention" },
  node_attention_cleared: { tone: "info", icon: "attention-cleared" },
  // Shape
  gate_verdict: { tone: "info", icon: "check-pass" },
  route_taken: { tone: "neutral", icon: "route-taken" },
  branch_pruned: { tone: "neutral", icon: "pruned" },
  run_forked: { tone: "info", icon: "forked" },
  // Goals
  goal_turn_started: { tone: "neutral", icon: "started" },
  goal_turn_completed: { tone: "neutral", icon: "done" },
  goal_status_changed: { tone: "neutral", icon: "started" },
  // Machinery — chatter tier; present under `all`, coalesced by the daemon.
  token_tick: { tone: "neutral", icon: "effect" },
  runtime_applied: { tone: "neutral", icon: "effect" },
  predicate_diagnostic: { tone: "neutral", icon: "check-warn" },
  effect_results: { tone: "neutral", icon: "effect" },
  custom_event: { tone: "neutral", icon: "effect" },
  duplicate_suppressed: { tone: "neutral", icon: "suppressed" },
  target_breaker_transition: { tone: "warning", icon: "breaker-open" },
  stale_schedule_dropped: { tone: "neutral", icon: "suppressed" },
  late_arrival: { tone: "neutral", icon: "suppressed" },
  // Execution lifecycle
  "execution.completed": { tone: "success", icon: "node-done" },
  "execution.failed": { tone: "destructive", icon: "node-failed" },
};

const DEFAULT_REGISTER: BeatRegister = { tone: "neutral", icon: "started" };

/** A status beat takes its register from the state the run entered. */
const STATUS_REGISTER: Record<LoopRunStatus, BeatRegister> = {
  queued: { tone: "neutral", icon: "waiting" },
  running: { tone: "neutral", icon: "started" },
  watching: { tone: "neutral", icon: "watching" },
  "needs-approval": { tone: "neutral", icon: "waiting" },
  paused: { tone: "neutral", icon: "paused" },
  done: { tone: "success", icon: "done" },
  "no-op": { tone: "neutral", icon: "circle-slash" },
  blocked: { tone: "neutral", icon: "waiting" },
  failed: { tone: "destructive", icon: "node-failed" },
  exhausted: { tone: "destructive", icon: "node-failed" },
  stalled: { tone: "destructive", icon: "node-failed" },
  canceled: { tone: "neutral", icon: "canceled" },
};

/** The daemon writes a status beat as this prefix and the wire status. */
const STATUS_TITLE_PREFIX = "Run is now ";

function beatStatus(kind: string, title: string | undefined): string | null {
  if (kind !== "status_changed" || !title?.startsWith(STATUS_TITLE_PREFIX)) return null;
  return title.slice(STATUS_TITLE_PREFIX.length);
}

function beatRegister(kind: string, status: string | null): BeatRegister {
  if (isLoopRunStatus(status)) return STATUS_REGISTER[status];
  return (BEAT_REGISTER as Record<string, BeatRegister>)[kind] ?? DEFAULT_REGISTER;
}

function beatTitle(
  kind: string,
  title: string | undefined,
  status: string | null,
  locale = getLocale()
): string {
  if (status) {
    return m.loops_run_status_status({ status: loopStatusLabel(status, locale) }, { locale });
  }
  return title ? title : fallbackTitle(kind, locale);
}

/**
 * Sentences for the case where a title never arrived. These are deliberately
 * vague rather than mechanical: saying "a step finished" without naming which is
 * honest, where printing `node_succeeded` would be a leak.
 */
const fallbackTitlesForLocale = (locale = getLocale()): Record<string, string> => ({
  generation_started: m.loops_a_new_round_started({}, { locale }),
  status_changed: m.loops_the_run_changed_state({}, { locale }),
  node_running: m.loops_a_step_started({}, { locale }),
  node_succeeded: m.loops_a_step_finished({}, { locale }),
  node_failed: m.loops_a_step_failed({}, { locale }),
  node_retry_scheduled: m.loops_a_step_will_try_again({}, { locale }),
  node_paused: m.loops_a_step_was_paused({}, { locale }),
  node_resumed: m.loops_a_step_resumed({}, { locale }),
  node_canceled: m.loops_a_step_was_canceled({}, { locale }),
  node_quarantined: m.loops_a_step_needs_a_decision_2({}, { locale }),
  node_requeued: m.loops_a_step_was_queued_again({}, { locale }),
  node_amended: m.loops_a_step_was_amended({}, { locale }),
  needs_approval: m.loops_an_approval_opened({}, { locale }),
  request_opened: m.loops_a_question_was_asked({}, { locale }),
  request_answered: m.loops_a_question_was_answered({}, { locale }),
  request_expired: m.loops_a_question_expired({}, { locale }),
  request_canceled: m.loops_a_question_was_withdrawn({}, { locale }),
  node_wait_started: m.loops_a_step_started_waiting({}, { locale }),
  node_wait_resumed: m.loops_a_step_stopped_waiting({}, { locale }),
  node_attention_flagged: m.loops_a_step_was_flagged_for_attention({}, { locale }),
  node_attention_cleared: m.loops_a_step_no_longer_needs_attention({}, { locale }),
  gate_verdict: m.loops_a_gate_reached_a_verdict({}, { locale }),
  route_taken: m.loops_the_run_chose_a_route({}, { locale }),
  branch_pruned: m.loops_a_branch_was_dropped({}, { locale }),
  run_forked: m.loops_the_run_was_forked({}, { locale }),
  "execution.completed": m.loops_an_attempt_finished({}, { locale }),
  "execution.failed": m.loops_an_attempt_failed({}, { locale }),
});

function fallbackTitle(kind: string, locale = getLocale()): string {
  return (
    fallbackTitlesForLocale(locale)[kind] ?? m.loops_something_happened_in_this_run({}, { locale })
  );
}

/**
 * Server-side coalescing folds a run of heartbeat-class events into one entry
 * spanning `first_seq..seq`. The count is the span, so resuming after the beat
 * never replays what it folded.
 */
function beatCount(entry: LoopTimelineEntry): number {
  const first = entry.first_seq;
  if (typeof first !== "number" || first >= entry.seq) return 1;
  return entry.seq - first + 1;
}

/**
 * Which run a fork beat points at, from the run's own lineage.
 *
 * A fork beat in round R is either the point this run was forked *from* — the
 * parent recorded that same round — or the point a child was forked *to*. Both
 * sides are server-owned; the round is the only thing that ties a beat to one of
 * them, so an unmatched beat resolves to nothing rather than to the first fork
 * in the list.
 */
function relatedForkRunId(
  entry: LoopTimelineEntry,
  lineage: LoopRunLineage | undefined
): string | null {
  if (entry.kind !== "run_forked" || !lineage) return null;
  const generation = typeof entry.generation === "number" ? entry.generation : null;
  if (generation === null) return null;
  if (lineage.forkedFrom?.generation === generation) return lineage.forkedFrom.run_id;
  return lineage.forks.find(fork => fork.generation === generation)?.run_id ?? null;
}

export function buildStoryBeat(
  entry: LoopTimelineEntry,
  lineage?: LoopRunLineage,
  locale = getLocale()
): LoopStoryBeat {
  const title = entry.title?.trim();
  const status = beatStatus(entry.kind, title);
  const register = beatRegister(entry.kind, status);
  const attempt = entry.attempt;
  return {
    key: `${entry.seq}`,
    kind: entry.kind,
    seq: entry.seq,
    firstSeq: typeof entry.first_seq === "number" ? entry.first_seq : entry.seq,
    at: entry.at,
    tone: register.tone,
    icon: register.icon,
    title: beatTitle(entry.kind, title, status, locale),
    count: beatCount(entry),
    nodeId: entry.node_id ?? null,
    generation: typeof entry.generation === "number" ? entry.generation : null,
    attemptLabel: typeof attempt === "number" ? loopAttemptLabel(attempt, locale) : null,
    relatedRunId: relatedForkRunId(entry, lineage),
  };
}

/**
 * Beats in display order, newest first, one per sequence.
 *
 * De-duplication is by `seq` because that is the only identity the run
 * guarantees: the durable pages and the live stream overlap by design at the
 * seam, and the same event must not appear twice because it arrived twice.
 */
export function buildStoryBeats(
  entries: readonly LoopTimelineEntry[],
  lineage?: LoopRunLineage,
  locale = getLocale()
): LoopStoryBeat[] {
  const bySeq = new Map<number, LoopStoryBeat>();
  for (const entry of entries) {
    const beat = buildStoryBeat(entry, lineage, locale);
    // Later writers win: a live frame is fresher than the page that preceded it.
    bySeq.set(beat.seq, beat);
  }
  return [...bySeq.values()].sort((left, right) => right.seq - left.seq);
}
