import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type { LoopRosterNode, LoopRun, LoopRunGeneration } from "../types";
import { isTerminalLoopStatus } from "./loop-formatters";
import { isFailedRosterState, isUnsettledRosterState } from "./loop-run-state-copy";
import { deriveCostEstimate } from "./loop-run-usage";

const originLabelsForLocale = (
  locale = getLocale()
): Record<LoopRunGeneration["origin"], string> => ({
  initial: m.loops_first_round({}, { locale }),
  stop_when: m.loops_stop_condition({}, { locale }),
  reattempt: m.loops_re_attempt({}, { locale }),
  gate_revise: m.loops_gate_revision({}, { locale }),
  gate_next_generation: m.loops_gate_continuation({}, { locale }),
  dod_retry: m.loops_retry_to_meet_the_finish_line({}, { locale }),
  ratchet_restore: m.loops_restored_best_round({}, { locale }),
  requeue: m.loops_retried_by_you({}, { locale }),
  operator_rerun: m.loops_rerun_by_you({}, { locale }),
  fork_seed: m.loops_forked_run({}, { locale }),
});

/** Formats persisted metric values consistently across run summaries and detail. */
export function formatLoopScore(
  score: number | null | undefined,
  locale = getLocale()
): string | null {
  return typeof score === "number" && Number.isFinite(score)
    ? score.toLocaleString(locale, {
        minimumFractionDigits: 2,
        maximumFractionDigits: 2,
        useGrouping: false,
      })
    : null;
}

/** The daemon-owned best-generation projection; the client never recomputes it. */
export function loopRunBestLabel(
  run: Pick<LoopRun, "best_generation" | "best_score">,
  locale = getLocale()
): string | null {
  if (run.best_generation === null || run.best_generation === undefined) return null;
  const score = formatLoopScore(run.best_score, locale);
  return score
    ? m.loops_round_best_generation_score(
        { best_generation: run.best_generation, score },
        { locale }
      )
    : m.loops_round_best_generation({ best_generation: run.best_generation }, { locale });
}

/** Human-readable provenance for one persisted generation. */
export function loopGenerationOriginLabel(
  origin: LoopRunGeneration["origin"],
  parentGeneration: number,
  locale = getLocale()
): string {
  if (origin === "ratchet_restore")
    return m.loops_restored_from_round_parentgeneration({ parentGeneration }, { locale });
  return originLabelsForLocale(locale)[origin];
}

/** A Loop allows one metric criterion, so at most one persisted verdict carries a score. */
export function loopGenerationScore(generation: LoopRunGeneration | undefined): number | undefined {
  return (
    generation?.verdicts.find(verdict => verdict.score !== null && verdict.score !== undefined)
      ?.score ?? undefined
  );
}

type LoopVerdictOutcome = LoopRunGeneration["verdicts"][number]["outcome"];

/**
 * The gate's verdict in words. The enum is closed, so this map is exhaustive by
 * type — a new outcome fails the build here rather than leaking `invalid_output`
 * into the page as a sentence nobody wrote (UT-044).
 */
const verdictOutcomeLabelsForLocale = (locale = getLocale()) =>
  ({
    approved: m.loops_verdict_accepted({}, { locale }),
    rejected: m.loops_verdict_rejected({}, { locale }),
    awaiting_approval: m.loops_waiting_for_a_decision({}, { locale }),
    blocked: m.loops_verdict_blocked({}, { locale }),
    error: m.loops_the_check_errored({}, { locale }),
    timeout: m.loops_the_check_timed_out({}, { locale }),
    invalid_output: m.loops_the_output_did_not_match_its_schema({}, { locale }),
  }) as const satisfies Record<LoopVerdictOutcome, string>;

const VERDICT_OUTCOME_TONES = {
  approved: "success",
  rejected: "destructive",
  awaiting_approval: "warning",
  blocked: "warning",
  error: "destructive",
  timeout: "destructive",
  invalid_output: "destructive",
} as const satisfies Record<LoopVerdictOutcome, LoopGenerationTone>;

export type LoopGenerationTone = "success" | "destructive" | "warning" | "neutral";

/**
 * What happened to the round, beyond its verdict.
 *
 * `interrupted` is the one that has to be earned: a terminal run holding an
 * unsettled step means the round never finished, and dressing that as a settled
 * outcome is the most misleading thing this view could do (US-013.EC-1).
 */
export type LoopGenerationProgressState = "settled" | "in-progress" | "partial" | "interrupted";

/** Rounds that never reached an end, so no timestamp of theirs is an ending. */
const ROUND_NEVER_ENDED = new Set<LoopGenerationProgressState>(["in-progress", "interrupted"]);

export interface LoopGenerationRow {
  generation: number;
  isBest: boolean;
  outcomeLabel: string;
  tone: LoopGenerationTone;
  /** Only present when the loop defines scoring; no column of dashes otherwise. */
  scoreLabel: string | null;
  originLabel: string;
  stepResults: number;
  progressState: LoopGenerationProgressState;
  /** Summed from this round's roster rows — the only per-step usage there is. */
  tokens: number | null;
  /** `~$0.05`; an estimate, and the leading `~` says so. */
  costLabel: string | null;
  /** Latest settled step in the round; absent while anything is still running. */
  endedAt: string | null;
}

function outcomeOf(
  generation: LoopRunGeneration,
  locale = getLocale()
): { label: string; tone: LoopGenerationTone } {
  const verdicts = generation.verdicts;
  if (verdicts.length === 0)
    return { label: m.loops_no_verdict_recorded({}, { locale }), tone: "neutral" };
  const approved = verdicts.filter(verdict => verdict.outcome === "approved").length;
  if (approved === verdicts.length)
    return { label: m.loops_accepted({}, { locale }), tone: "success" };
  if (approved === 0) {
    const first = verdicts[0].outcome;
    return {
      label: verdictOutcomeLabelsForLocale(locale)[first],
      tone: VERDICT_OUTCOME_TONES[first],
    };
  }
  return {
    label: m.loops_partly_accepted_approved_of_count(
      { approved, count: verdicts.length },
      { locale }
    ),
    tone: "warning",
  };
}

/**
 * How far a round got, from the fate of its rows.
 *
 * A round with no rows at all is the case worth being careful about. On a live
 * run that is almost never "this round finished with nothing in it" — it is a
 * round whose rows have not been read yet, and calling it settled hands the
 * operator a conclusion the page has no evidence for. Only once the run itself
 * has stopped can an empty round be reported as over.
 */
function progressOf(
  nodes: readonly LoopRosterNode[],
  runStatus: string | undefined
): LoopGenerationProgressState {
  if (nodes.length === 0) return isTerminalLoopStatus(runStatus) ? "settled" : "in-progress";
  const unsettled = nodes.some(node => isUnsettledRosterState(node.state));
  if (unsettled) return isTerminalLoopStatus(runStatus) ? "interrupted" : "in-progress";
  const failed = nodes.some(node => isFailedRosterState(node.state));
  const succeeded = nodes.some(node => node.state === "succeeded");
  return failed && succeeded ? "partial" : "settled";
}

function latestEnd(nodes: readonly LoopRosterNode[]): string | null {
  let latest: string | null = null;
  let highest = Number.NEGATIVE_INFINITY;
  for (const node of nodes) {
    if (!node.ended_at) continue;
    const parsed = Date.parse(node.ended_at);
    if (Number.isNaN(parsed) || parsed <= highest) continue;
    highest = parsed;
    latest = node.ended_at;
  }
  return latest;
}

export interface BuildGenerationHistoryInput {
  generations: readonly LoopRunGeneration[];
  /** This run's roster rows; the per-round usage and settlement come from here. */
  nodes: readonly LoopRosterNode[];
  runStatus?: string;
  bestGeneration?: number | null;
}

/**
 * How the run converged, round by round.
 *
 * Usage is summed from the roster rather than restated from the run total,
 * because "this round cost that much" is a different fact from "the run has
 * spent this much", and only the roster records the first one.
 */
export function buildGenerationHistory(
  { generations, nodes, runStatus, bestGeneration }: BuildGenerationHistoryInput,
  locale = getLocale()
): LoopGenerationRow[] {
  // Indexed once: a run with many rounds and a large roster would otherwise
  // rescan every loaded row for every round it draws.
  const byRound = new Map<number, LoopRosterNode[]>();
  for (const node of nodes) {
    const bucket = byRound.get(node.generation);
    if (bucket) bucket.push(node);
    else byRound.set(node.generation, [node]);
  }
  return [...generations]
    .sort((left, right) => right.generation - left.generation)
    .map(generation => {
      const roundNodes = byRound.get(generation.generation) ?? [];
      const outcome = outcomeOf(generation, locale);
      const progressState = progressOf(roundNodes, runStatus);
      const tokens = roundNodes.reduce((total, node) => total + (node.usage?.tokens ?? 0), 0);
      const hasUsage = tokens > 0;
      return {
        generation: generation.generation,
        isBest: generation.generation === bestGeneration,
        outcomeLabel: outcome.label,
        tone: outcome.tone,
        scoreLabel: formatLoopScore(loopGenerationScore(generation), locale),
        originLabel: loopGenerationOriginLabel(
          generation.origin,
          generation.parent_generation,
          locale
        ),
        stepResults: generation.outputs.length,
        progressState,
        tokens: hasUsage ? tokens : null,
        costLabel: hasUsage ? deriveCostEstimate(tokens, locale) : null,
        // A round that never finished has no end time. An interrupted round is
        // the trap: its settled steps do have timestamps, and printing the last
        // of them reads as "the round ended here" when what actually happened is
        // that the run died holding it open.
        endedAt: ROUND_NEVER_ENDED.has(progressState) ? null : latestEnd(roundNodes),
      };
    });
}
