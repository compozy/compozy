import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type {
  LoopDefinition,
  LoopNodeControl,
  LoopNodeWait,
  LoopRequest,
  LoopRunGeneration,
  LoopRunRecord,
} from "../types";
import { type LoopNodeLifecycle, projectNodeLifecycles, waitingNodes } from "./loop-node-lifecycle";
import type { LoopApprovalFact, LoopApprovalRequest, LoopRunLiveState } from "./loop-events";
import { isLiveLoopRun } from "./loop-formatters";
import { type LoopGraph, readLoopGraph } from "./loop-graph";
import { type LoopRunInputRow, buildInputRows, humanizeStartOrigin } from "./loop-run-about";
import { projectLoopRequest, type LoopRequestView } from "./loop-request-model";
import {
  type LoopRunUsageRow,
  buildRunUsage,
  formatClockDuration,
  runBudgetElapsedSeconds,
  runElapsedSeconds,
  usageNote,
  usageSnapshotFacts,
} from "./loop-run-usage";

export interface LoopRunPageViewInput {
  run: LoopRunRecord;
  generations: readonly LoopRunGeneration[] | undefined;
  live: LoopRunLiveState;
  definition: LoopDefinition | undefined;
  nowMs: number;
  /** Durable per-node control truth from the run detail. */
  nodeControls?: readonly LoopNodeControl[];
  /** Durable wait cells from the run detail. */
  waits?: readonly LoopNodeWait[];

  requests?: readonly LoopRequest[];
}

/**
 * What the run page still derives from the run detail and the stream.
 *
 * Everything the two-register redesign moved onto task_03's reads left with the
 * cockpit that read it: the client-side story, the now card, the next note, the
 * strategy panel and the node→session map are all projections of a page that no
 * longer exists.
 */
export interface LoopRunPageView {
  /** Run with max(polled, streamed) tokens_used so Usage never steps backward. */
  effectiveRun: LoopRunRecord;
  graph: LoopGraph | null;
  isLive: boolean;
  elapsedLabel: string;
  usageRows: LoopRunUsageRow[];
  usageNote: string | null;
  approvalRequest: LoopApprovalRequest | null;
  approvalFallbackFacts: LoopApprovalFact[];
  inputRows: LoopRunInputRow[];
  /** Unprefixed origin/actor from `humanizeStartOrigin` for the About rail. */
  startedBy: string;
  /** One row per node the daemon reports control, wait, or retry state for. */
  nodeLifecycles: LoopNodeLifecycle[];
  /** Nodes holding an open wait cell — the window chrome's waiting count. */
  waitingNodes: LoopNodeLifecycle[];

  requests: LoopRequestView[];
}

export function projectLoopRunPageView(
  input: LoopRunPageViewInput,
  locale = getLocale()
): LoopRunPageView {
  const { run, generations, live, definition, nowMs } = input;
  // Node lifecycle truth joins the three durable sources the run detail returns.
  // It gates the parked accounting in Progress, the Waiting/Needs-attention
  // panels, and every control the page is allowed to offer.
  const nodeLifecycles = projectNodeLifecycles({
    controls: input.nodeControls,
    waits: input.waits,
    generations,
    runGeneration: run.generation,
  });
  // A lifecycle refetch can return tokens newer than the latest streamed tick;
  // take the max so Usage never steps backward between a tick and a poll.
  const effectiveRun =
    live.tokensUsed !== null
      ? { ...run, tokens_used: Math.max(run.tokens_used, live.tokensUsed) }
      : run;

  const graph = definition ? readLoopGraph(definition) : null;
  const elapsedSeconds = runElapsedSeconds(run, nowMs);
  const budgetElapsedSeconds = runBudgetElapsedSeconds(run, nowMs);

  return {
    effectiveRun,
    graph,
    isLive: isLiveLoopRun(run),
    elapsedLabel: formatClockDuration(elapsedSeconds, locale),
    usageRows: buildRunUsage(effectiveRun, budgetElapsedSeconds, locale),
    usageNote: usageNote(run, locale),
    approvalRequest: projectApprovalRequest(run, generations, live.needsApproval, locale),
    approvalFallbackFacts: usageSnapshotFacts(effectiveRun, budgetElapsedSeconds, locale),
    inputRows: buildInputRows(run, definition),
    startedBy: humanizeStartOrigin(run, locale),
    nodeLifecycles,
    waitingNodes: waitingNodes(nodeLifecycles),

    requests: (input.requests ?? []).map(request =>
      projectLoopRequest(request, { nowMs, runStatus: run.status }, locale)
    ),
  };
}

function projectApprovalRequest(
  run: LoopRunRecord,
  generations: readonly LoopRunGeneration[] | undefined,
  streamed: LoopApprovalRequest | null,
  locale = getLocale()
): LoopApprovalRequest | null {
  if (run.status !== "needs-approval" || !run.active_gate_id) return null;

  const generation = generations?.find(item => item.generation === run.generation);
  const prompts: string[] = [];
  let criterionCount = 0;
  for (const verdict of generation?.verdicts ?? []) {
    if (verdict.gate_id !== run.active_gate_id || verdict.outcome !== "awaiting_approval") continue;
    for (const criterion of verdict.criteria) {
      if (criterion.type !== "human" || criterion.outcome !== "awaiting_approval") continue;
      criterionCount += 1;
      const prompt = criterion.prompt?.trim();
      if (prompt) prompts.push(prompt);
    }
  }
  if (criterionCount > 0) {
    return {
      gateId: run.active_gate_id,
      generation: run.generation,
      title: m.loops_human_approval_requested({}, { locale }),
      prompt: prompts.join("\n\n") || undefined,
      facts: [
        { label: m.loops_gate({}, { locale }), value: run.active_gate_id },
        { label: m.loops_criteria({}, { locale }), value: String(criterionCount) },
      ],
    };
  }

  return streamed?.gateId === run.active_gate_id && streamed.generation === run.generation
    ? streamed.title
      ? streamed
      : { ...streamed, title: m.loops_approval_resume({}, { locale }) }
    : null;
}
