import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type { LoopRosterAttempt, LoopRosterNode } from "../types";
import { executionDisplayStatus, executionStatusChip } from "./loop-execution-view";
import { type LoopGraph, type LoopGraphNode } from "./loop-graph";
import { loopDagKindLabel } from "./loop-node-labels";
import {
  type LoopStateChip,
  isNeverMaterializedRosterState,
  loopRosterStateChip,
} from "./loop-run-state-copy";

/**
 * One node, opened.
 *
 * Navigation from here must never dead-end (US-015). A session that outlived the
 * run still opens; a session retention has pruned degrades to a sentence rather
 * than an error page; and a node that never materialised offers no links at all,
 * because a link to a record that was never written is a lie the operator only
 * discovers by clicking it.
 */

export interface LoopNodeLink {
  kind: "session" | "record" | "child-run";
  label: string;
  /** The identifier the link resolves; never a fabricated one. */
  id: string;
}

/** A link that cannot be followed any more, with the reason it cannot. */
export interface LoopNodeDegradedLink {
  kind: "session" | "record" | "child-run";
  note: string;
}

export interface LoopNodeAttemptRow {
  key: string;
  attempt: number;
  chip: LoopStateChip;
  /** The failure class in plain words, when the attempt recorded one. */
  failureLabel: string | null;
  startedAt: string;
  endedAt: string | null;
}

export interface LoopNodeCancellationView {
  /** Strategy-canceled and operator-canceled are different dispositions. */
  disposition: string;
  label: string;
  actorLabel: string | null;
  cause: string | null;
}

export interface LoopNodePanelModel {
  nodeId: string;
  itemIndex: number;
  generation: number;
  kindLabel: string;
  chip: LoopStateChip;
  /** "attempt 2 of 3" when the definition declares a ceiling, "attempt 2" otherwise. */
  attemptLabel: string | null;
  nextRetryAt: string | null;
  startedAt: string | null;
  endedAt: string | null;
  attempts: LoopNodeAttemptRow[];
  cancellation: LoopNodeCancellationView | null;
  links: LoopNodeLink[];
  degradedLinks: LoopNodeDegradedLink[];
  /** Latest execution id recorded for this node, when any attempt ran. */
  latestExecutionId: string | null;
  /** True for a node the run never reached — no links, no fabricated timing. */
  neverMaterialized: boolean;
}

const failureLabelsForLocale = (locale = getLocale()): Record<string, string> => ({
  tool_error: m.loops_tool_error({}, { locale }),
  timeout: m.loops_timed_out({}, { locale }),
  model_refusal: m.loops_the_model_refused({}, { locale }),
  invalid_output: m.loops_invalid_output({}, { locale }),
  canceled: "canceled",
  budget_exceeded: m.loops_budget_exceeded({}, { locale }),
});

function failureLabel(attempt: LoopRosterAttempt, locale = getLocale()): string | null {
  const raw = attempt.failure_class?.trim();
  if (!raw) return null;
  // An unmapped class still reads better as spaced words than as a wire value.
  return failureLabelsForLocale(locale)[raw] ?? raw.replaceAll("_", " ");
}

const cancellationLabelsForLocale = (locale = getLocale()): Record<string, string> => ({
  strategy: m.loops_canceled_by_the_loops_strategy({}, { locale }),
  operator: m.loops_canceled_by_an_operator({}, { locale }),
  run_terminal: m.loops_canceled_when_the_run_ended({}, { locale }),
  drained: m.loops_canceled_when_its_siblings_settled({}, { locale }),
});

/**
 * Reason codes the runtime writes for its own cancellations.
 *
 * The daemon puts these in `cause` so an agent can match on them, but the label
 * above already says the same thing in words — rendering both would print
 * `canceled_by_strategy` underneath "Canceled by the loop's strategy". A named
 * set rather than a snake_case regex: an operator's own reason may contain
 * underscores, and swallowing their sentence would be worse than the leak.
 */
const RUNTIME_CANCELLATION_CAUSES = new Set(["canceled_by_strategy", "canceled_never_started"]);

/**
 * Exported because the roster needs the same reading.
 *
 * `nr-cancel` locks cause and actor to the row itself — "not a tooltip" — so a
 * strategy cancellation and an operator one have to read differently without
 * opening anything. Sharing this builder keeps the runtime-reason suppression
 * above from having to be remembered twice.
 */
export function buildNodeCancellationView(
  node: LoopRosterNode,
  locale = getLocale()
): LoopNodeCancellationView | null {
  const cancellation = node.cancellation;
  if (!cancellation) return null;
  const actorRef = cancellation.actor_ref?.trim();
  const actorKind = cancellation.actor_kind?.trim();
  const cause = cancellation.cause?.trim() ?? "";
  return {
    disposition: cancellation.disposition,
    label:
      cancellationLabelsForLocale(locale)[cancellation.disposition] ??
      m.loops_canceled_3({}, { locale }),
    actorLabel: actorRef ? actorRef : actorKind || null,
    cause: cause && !RUNTIME_CANCELLATION_CAUSES.has(cause) ? cause : null,
  };
}

/** The panel lists up to 4 attempts; the attempts sheet holds the full history. */
const PANEL_ATTEMPTS_LIMIT = 4;

function attemptLinkLabel(node: LoopRosterNode, locale = getLocale()): string {
  const total = Math.max(node.attempt, node.attempts.length);
  if (total <= 1) return m.loops_view_attempt({}, { locale });
  return total > PANEL_ATTEMPTS_LIMIT
    ? m.loops_view_all_total_attempts({ total }, { locale })
    : m.loops_view_attempts({}, { locale });
}

function attemptRows(node: LoopRosterNode, locale = getLocale()): LoopNodeAttemptRow[] {
  return [...node.attempts]
    .sort((left, right) => right.attempt - left.attempt)
    .slice(0, PANEL_ATTEMPTS_LIMIT)
    .map(attempt => ({
      key: `${node.node_id}:${node.item_index}:${attempt.attempt}`,
      attempt: attempt.attempt,
      chip:
        attempt.state === "completed" || attempt.state === "superseded"
          ? executionStatusChip(executionDisplayStatus(attempt.state, false), locale)
          : loopRosterStateChip(attempt.state, locale),
      failureLabel: failureLabel(attempt, locale),
      startedAt: attempt.started_at,
      endedAt: attempt.ended_at ?? null,
    }));
}

function attemptLabel(
  node: LoopRosterNode,
  authored: LoopGraphNode | undefined,
  locale = getLocale()
): string | null {
  if (node.attempt <= 1) return null;
  const ceiling = authored?.retryMaxAttempts;
  // "of 3" may only be said when an author wrote the 3. The run payload carries
  // no ceiling, so inventing a denominator would be inventing a policy.
  return ceiling === undefined
    ? m.loops_attempt_attempt({ attempt: node.attempt }, { locale })
    : m.loops_attempt_attempt_of_ceiling({ attempt: node.attempt, ceiling }, { locale });
}

export interface BuildNodePanelInput {
  node: LoopRosterNode;
  graph: LoopGraph | null;
  /** Sessions the run recorded but retention has since removed. */
  prunedSessionIds?: ReadonlySet<string>;
}

export function buildNodePanel(
  { node, graph, prunedSessionIds }: BuildNodePanelInput,
  locale = getLocale()
): LoopNodePanelModel {
  const authored = graph?.nodes.find(entry => entry.id === node.node_id);
  const neverMaterialized = isNeverMaterializedRosterState(node.state);
  const links: LoopNodeLink[] = [];
  const degradedLinks: LoopNodeDegradedLink[] = [];

  const latestExecutionId = !neverMaterialized ? node.latest_execution_id?.trim() || null : null;

  if (!neverMaterialized) {
    const sessionId = node.session_id?.trim();
    if (sessionId) {
      // The link survives the run: "open session" works during and after
      // (US-015.AC-1). Only retention takes it away, and then it says so.
      if (prunedSessionIds?.has(sessionId)) {
        degradedLinks.push({
          kind: "session",
          note: m.loops_session_no_longer_available({}, { locale }),
        });
      } else {
        links.push({ kind: "session", label: m.loops_open_session({}, { locale }), id: sessionId });
      }
    }
    if (latestExecutionId) {
      links.push({ kind: "record", label: attemptLinkLabel(node, locale), id: latestExecutionId });
    }
    const childRunId = node.child_loop_run_id?.trim();
    if (childRunId)
      links.push({
        kind: "child-run",
        label: m.loops_view_child_run({}, { locale }),
        id: childRunId,
      });
  }

  return {
    nodeId: node.node_id,
    itemIndex: node.item_index,
    generation: node.generation,
    kindLabel: loopDagKindLabel(authored, locale),
    chip: loopRosterStateChip(node.state, locale),
    attemptLabel: attemptLabel(node, authored, locale),
    nextRetryAt: node.next_retry_at ?? null,
    startedAt: neverMaterialized ? null : (node.started_at ?? null),
    endedAt: neverMaterialized ? null : (node.ended_at ?? null),
    attempts: neverMaterialized ? [] : attemptRows(node, locale),
    cancellation: buildNodeCancellationView(node, locale),
    links,
    degradedLinks,
    latestExecutionId,
    neverMaterialized,
  };
}
