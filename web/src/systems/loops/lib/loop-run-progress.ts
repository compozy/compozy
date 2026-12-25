import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type { LoopFanoutRollup, LoopRosterNode, LoopStepProgress } from "../types";
import { type LoopGraph, type LoopNodeClass, topoOrder } from "./loop-graph";
import {
  type LoopFanOutBand,
  type LoopProgressSegment,
  buildFanOutBand,
  loopAttemptLabel,
  loopFanOutContainerState,
  progressSegmentForState,
  resolveFanOutBranches,
} from "./loop-run-fanout-band";
import { type LoopStepChildRun, stepChildRuns } from "./loop-run-child-runs";
import {
  type LoopStateChip,
  isParkedRosterState,
  loopParkReason,
  loopRosterStateChip,
} from "./loop-run-state-copy";

/**
 * Progress as steps and rounds — the signal a loop without fan-out was missing.
 *
 * The counts are the server's. `steps_done` / `steps_total` arrive on the
 * briefing already computed as settled action steps out of total action steps
 * for the round, and this model renders them rather than recounting (Safety
 * Invariant 12). What it derives is everything the numbers cannot say: which
 * step is which, how a fan-out spread, and — when nothing is moving — why.
 *
 * Two channels, deliberately: the segmented bar is magnitude, saying how much of
 * the round has settled. The alarm-bearing state lives one line below on each
 * step's chip, where tone, glyph and the literal word travel together. Colouring
 * the bar as well would be signal overload for one fact.
 */

/** How many fan-out branches a step row may name before it folds to lanes. */
const STEP_ROW_NAMED_BRANCH_LIMIT = 6;

export interface LoopStepRow {
  key: string;
  nodeId: string;
  chip: LoopStateChip;
  /** Attempts are metadata on the step, never sibling steps. */
  attemptLabel: string | null;
  /** Present only on a fan-out container; the branches live inside it. */
  fanOut: LoopFanOutBand | null;
  /** Loop runs this step started — one per branch on a fan-out. */
  childRuns: LoopStepChildRun[];
  /** The authored class; null for a roster row the definition does not name. */
  nodeClass: LoopNodeClass | null;
  /**
   * Foldable out of the default read: a control or source row that succeeded,
   * or a branch the route declined. Parked, failed, running and pending rows
   * are where the run is going and never fold.
   */
  quiet: boolean;
}

/** The folded rows' fates, counted, so hiding them never hides the fact. */
export interface LoopStepsFold {
  hiddenCount: number;
  /** "1 succeeded · 5 not taken" — the chips' own words, no class taxonomy. */
  summary: string;
}

export interface LoopStepsProgressModel {
  /** "Step 4 of 6 · round 2". The round clause is absent on a single-pass round. */
  label: string;
  round: number;
  showRound: boolean;
  stepsDone: number;
  stepsTotal: number;
  /** One segment per action step, fan-out branches counted individually. */
  segments: LoopProgressSegment[];
  leftMeta: string;
  rightMeta: string;
  /**
   * Set only when every action step of the round is parked. The label states the
   * dominant reason instead of a percentage that has stopped meaning anything.
   */
  parkedReason: string | null;
  /** Every row of the round in graph order; `quiet` marks the foldable ones. */
  steps: LoopStepRow[];
  /** Null when fewer than two rows are quiet, or every row is. */
  fold: LoopStepsFold | null;
  ariaLabel: string;
}

interface RosterIndex {
  byNode: Map<string, LoopRosterNode[]>;
  rollups: LoopFanoutRollup[];
  rollupByNode: Map<string, LoopFanoutRollup>;
  /** Roster rows already accounted for by a fan-out band. */
  claimed: Set<string>;
}

function rowKey(node: LoopRosterNode): string {
  return `${node.node_id}:${node.item_index}`;
}

function indexRoster(
  nodes: readonly LoopRosterNode[],
  rollups: readonly LoopFanoutRollup[],
  graph: LoopGraph | null,
  round: number
): RosterIndex {
  const inRound = nodes.filter(node => node.generation === round);
  const byNode = new Map<string, LoopRosterNode[]>();
  for (const node of inRound) {
    const bucket = byNode.get(node.node_id);
    if (bucket) bucket.push(node);
    else byNode.set(node.node_id, [node]);
  }
  const roundRollups = rollups.filter(rollup => rollup.generation === round);
  const rollupByNode = new Map(roundRollups.map(rollup => [rollup.node_id, rollup]));
  const claimed = new Set<string>();
  for (const rollup of roundRollups) {
    for (const branch of resolveFanOutBranches(rollup, inRound, graph)) {
      claimed.add(rowKey(branch));
    }
  }
  return { byNode, rollups: roundRollups, rollupByNode, claimed };
}

function authoredClass(graph: LoopGraph | null, nodeId: string): LoopNodeClass | null {
  return graph?.nodes.find(node => node.id === nodeId)?.nodeClass ?? null;
}

/**
 * Whether a row is one of the steps the served count counts. An unauthored row
 * executed, so it counts; `control` and `source` rows contribute no segment,
 * matching the daemon's `steps_total`.
 */
function contributesStep(nodeClass: LoopNodeClass | null): boolean {
  return nodeClass !== "control" && nodeClass !== "source";
}

function isQuietStep(nodeClass: LoopNodeClass | null, state: string): boolean {
  if (state === "not_taken") return true;
  return !contributesStep(nodeClass) && state === "succeeded";
}

/** Graph order when the definition is readable, roster order otherwise. */
function orderedNodeIds(graph: LoopGraph | null, index: RosterIndex): string[] {
  const seen = new Set<string>();
  const ordered: string[] = [];
  const push = (nodeId: string) => {
    if (seen.has(nodeId)) return;
    seen.add(nodeId);
    ordered.push(nodeId);
  };
  if (graph) {
    for (const nodeId of topoOrder(graph)) {
      const isFanOut = index.rollupByNode.has(nodeId);
      if (index.byNode.has(nodeId) || isFanOut) push(nodeId);
    }
  }
  for (const rollup of index.rollups) push(rollup.node_id);
  for (const nodeId of index.byNode.keys()) push(nodeId);
  return ordered;
}

function buildSteps(
  index: RosterIndex,
  graph: LoopGraph | null,
  nodesInRound: readonly LoopRosterNode[],
  locale = getLocale()
): LoopStepRow[] {
  const steps: LoopStepRow[] = [];
  for (const nodeId of orderedNodeIds(graph, index)) {
    const rollup = index.rollupByNode.get(nodeId);
    if (rollup) {
      const band = buildFanOutBand(
        {
          rollup,
          nodes: nodesInRound,
          graph,
          namedLimit: STEP_ROW_NAMED_BRANCH_LIMIT,
        },
        locale
      );
      steps.push({
        key: nodeId,
        nodeId,
        chip: loopRosterStateChip(
          loopFanOutContainerState(
            band.branches.map(branch => branch.chip.state),
            rollup
          ),
          locale
        ),
        attemptLabel: null,
        fanOut: band,
        childRuns: stepChildRuns(
          band.branches.map(branch => ({
            key: branch.key,
            childRunId: branch.childRunId,
            slotLabel: branch.label,
            itemIndex: branch.itemIndex,
          }))
        ),
        nodeClass: authoredClass(graph, nodeId),
        // A fan-out never folds: the band is the only place its width is drawn.
        quiet: false,
      });
      continue;
    }
    const nodeClass = authoredClass(graph, nodeId);
    for (const node of index.byNode.get(nodeId) ?? []) {
      // A branch already drawn inside its fan-out never reappears as a sibling.
      if (index.claimed.has(rowKey(node))) continue;
      steps.push({
        key: rowKey(node),
        nodeId,
        chip: loopRosterStateChip(node.state, locale),
        attemptLabel: loopAttemptLabel(node.attempt, locale),
        fanOut: null,
        childRuns: stepChildRuns([
          {
            key: rowKey(node),
            childRunId: node.child_loop_run_id ?? null,
            slotLabel: null,
            itemIndex: node.item_index,
          },
        ]),
        nodeClass,
        quiet: isQuietStep(nodeClass, node.state),
      });
    }
  }
  return steps;
}

/** Folding one row behind a line of the same height would save nothing. */
const STEP_FOLD_MIN = 2;

/** Nothing folds when nothing would remain: an all-quiet round reads whole. */
function buildFold(steps: readonly LoopStepRow[], locale = getLocale()): LoopStepsFold | null {
  const quiet = steps.filter(step => step.quiet);
  if (quiet.length < STEP_FOLD_MIN || quiet.length === steps.length) return null;
  const notTaken = quiet.filter(step => step.chip.state === "not_taken").length;
  const succeeded = quiet.length - notTaken;
  const parts: string[] = [];
  if (succeeded > 0) parts.push(m.loops_succeeded_succeeded({ succeeded }, { locale }));
  if (notTaken > 0) parts.push(m.loops_nottaken_not_taken({ notTaken }, { locale }));
  return { hiddenCount: quiet.length, summary: parts.join(" · ") };
}

/**
 * The bar's population: action steps only, `not_taken` removed.
 *
 * A control segment between two action steps contributes nothing and leaves no
 * gap — the numbering closes over it (US-006.EC-4). A branch the route provably
 * never took leaves the denominator entirely, because counting a road not taken
 * against the run would be a lie about its size (US-006.EC-2).
 */
function buildSegments(steps: readonly LoopStepRow[]): LoopProgressSegment[] {
  const segments: LoopProgressSegment[] = [];
  for (const step of steps) {
    // A fan-out container is authored `control`; its lanes are the counted steps.
    if (step.fanOut) {
      segments.push(...step.fanOut.segments.filter(segment => segment !== "never"));
      continue;
    }
    if (!contributesStep(step.nodeClass)) continue;
    if (step.chip.state === "not_taken") continue;
    segments.push(progressSegmentForState(step.chip.state));
  }
  return segments;
}

/** The park reason shared by every action step, when there is exactly one. */
function dominantParkReason(
  nodesInRound: readonly LoopRosterNode[],
  graph: LoopGraph | null,
  locale = getLocale()
): string | null {
  const actionable = nodesInRound.filter(
    node => contributesStep(authoredClass(graph, node.node_id)) && node.state !== "not_taken"
  );
  if (actionable.length === 0) return null;
  if (!actionable.every(node => isParkedRosterState(node.state))) return null;
  const counts = new Map<string, number>();
  for (const node of actionable) {
    counts.set(node.state, (counts.get(node.state) ?? 0) + 1);
  }
  let dominant = actionable[0].state;
  let best = 0;
  for (const [state, count] of counts) {
    if (count > best) {
      best = count;
      dominant = state;
    }
  }
  return loopParkReason(dominant, locale);
}

/**
 * The summary under the bar. `settled` is the served count, never a recount of
 * the rows this page happens to hold: the roster stops at a page budget, so a
 * client tally would describe the loaded prefix while the headline beside it
 * describes the whole round.
 */
function leftMeta(
  segments: readonly LoopProgressSegment[],
  settled: number,
  parkedReason: string | null,
  locale = getLocale()
): string {
  if (parkedReason) return m.loops_nothing_is_moving_parkedreason({ parkedReason }, { locale });
  const parked = segments.filter(segment => segment === "parked").length;
  const settledClause = m.loops_settled_settled({ settled }, { locale });
  return parked > 0
    ? m.loops_settledclause_parked_waiting({ settledClause, parked }, { locale })
    : settledClause;
}

export interface BuildStepsProgressInput {
  /** The served counts. Rendered, never recomputed. */
  progress: LoopStepProgress;
  nodes: readonly LoopRosterNode[];
  rollups: readonly LoopFanoutRollup[];
  graph: LoopGraph | null;
  /** False while roster pages are still arriving — the bar says so out loud. */
  rosterIsComplete: boolean;
}

export function buildStepsProgress(
  { progress, nodes, rollups, graph, rosterIsComplete }: BuildStepsProgressInput,
  locale = getLocale()
): LoopStepsProgressModel {
  const round = progress.round;
  const index = indexRoster(nodes, rollups, graph, round);
  const nodesInRound = nodes.filter(node => node.generation === round);
  const steps = buildSteps(index, graph, nodesInRound, locale);
  const segments = buildSegments(steps);
  const parkedReason = dominantParkReason(nodesInRound, graph, locale);
  // Past round 1 the counter earns its place; on a single-pass run it is noise.
  const showRound = round > 1;
  const remaining = Math.max(progress.steps_total - progress.steps_done, 0);
  return {
    label: stepsLabel(progress, showRound, locale),
    round,
    showRound,
    stepsDone: progress.steps_done,
    stepsTotal: progress.steps_total,
    segments,
    leftMeta: leftMeta(segments, progress.steps_done, parkedReason, locale),
    rightMeta: remaining > 0 ? m.loops_remaining_to_go({ remaining }, { locale }) : "",
    parkedReason,
    steps,
    fold: buildFold(steps, locale),
    ariaLabel: ariaLabel(progress, segments, rosterIsComplete, locale),
  };
}

function stepsLabel(progress: LoopStepProgress, showRound: boolean, locale = getLocale()): string {
  const base =
    progress.steps_total > 0
      ? m.loops_step_steps_done_of_steps_total_2(
          { steps_done: progress.steps_done, steps_total: progress.steps_total },
          { locale }
        )
      : m.loops_no_steps_in_this_round_yet({}, { locale });
  return showRound ? m.loops_base_round_round({ base, round: progress.round }, { locale }) : base;
}

/**
 * The bar's only accessible name.
 *
 * It opens on the same served counts the sighted label carries, because a
 * screen-reader user hearing the number of drawn segments while the visible
 * label reads "Step 3 of 6" is being told about a smaller run than the one on
 * screen. The lane breakdown follows, and it says when it describes only what
 * has been read so far.
 */
function ariaLabel(
  progress: LoopStepProgress,
  segments: readonly LoopProgressSegment[],
  rosterIsComplete: boolean,
  locale = getLocale()
): string {
  const heading = stepsLabel(progress, progress.round > 1, locale);
  if (segments.length === 0) return heading;
  const counts = new Map<LoopProgressSegment, number>();
  for (const segment of segments) counts.set(segment, (counts.get(segment) ?? 0) + 1);
  const spoken: Record<LoopProgressSegment, string> = {
    clean: m.loops_settled({}, { locale }),
    active: m.loops_running({}, { locale }),
    parked: m.loops_waiting({}, { locale }),
    failed: m.loops_failed({}, { locale }),
    canceled: m.loops_canceled({}, { locale }),
    never: m.loops_skipped({}, { locale }),
    pending: m.loops_not_started({}, { locale }),
  };
  const parts = [...counts.entries()].map(([segment, count]) => `${count} ${spoken[segment]}`);
  const breakdown = rosterIsComplete
    ? parts.join(", ")
    : m.loops_value_still_reading({ value: parts.join(", ") }, { locale });
  return `${heading}: ${breakdown}`;
}
