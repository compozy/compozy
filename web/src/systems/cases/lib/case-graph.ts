/** Names, counts and attempts of the graph. The read owns every node, edge and number (BR-13). */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/cases";

import type { Case, GraphEdge, GraphNode, Step } from "../types";
import { list, number, plural } from "./format";
import { agentText, evidenceText, linkText, outcomeCount, outcomeLabel, statedBy } from "./labels";
import {
  allRows,
  findRow,
  isDeniedStep,
  outcomesOf,
  stepOf,
  type GroupRow,
  type OutcomeCount,
} from "./selectors";

export function nodeName(data: Case, node: GraphNode, locale: Locale): string {
  switch (node.kind) {
    case "origin":
      return data.origin.accessible ? (node.label ?? "") : m.cases_origin_denied({}, { locale });
    case "outcome":
      return node.outcome
        ? outcomeLabel(node.outcome, locale)
        : m.cases_graph_result({}, { locale });
    case "no_access":
      return m.cases_graph_no_access({}, { locale });
    case "outside":
      return node.label || m.cases_graph_outside({}, { locale });
    default:
      return agentText({ label: node.label ?? "", role: node.role }, locale);
  }
}

/** Nodes that hold attempts. The origin, a result and a sender outside the case hold none. */
const holdsAttempts = (node: GraphNode) => node.kind === "agent" || node.kind === "no_access";

const isRowOf = (node: GraphNode, row: GroupRow) =>
  node.step_ids.includes(row.step.id) &&
  isDeniedStep(row.step) === (node.kind === "no_access") &&
  (!node.workspace_id ||
    !row.attempt.session?.workspace_id ||
    row.attempt.session.workspace_id === node.workspace_id);

/** Loaded attempts of one node. Its totals come from the read and count every attempt. */
export const nodeRows = (data: Case, node: GraphNode): GroupRow[] =>
  holdsAttempts(node) ? allRows(data).filter(row => isRowOf(node, row)) : [];

const nodeOfRow = (data: Case, row: GroupRow) =>
  data.graph.nodes.find(node => holdsAttempts(node) && isRowOf(node, row));

/** The node of the attempt that another view selected. */
export function nodeIdOf(data: Case, attemptId: string | null): string | null {
  const row = findRow(data, attemptId);
  return row ? (nodeOfRow(data, row)?.id ?? null) : null;
}

/** The links of work that the origin started. */
const FROM_ORIGIN: ReadonlySet<string> = new Set(["collected", "picked", "queued"]);

/** Whether a loaded attempt is one of the requests of a connection, by the link that started it. */
function isRequestOf(data: Case, edge: GraphEdge, row: GroupRow): boolean {
  const source = data.graph.nodes.find(node => node.id === edge.from);
  const entry = data.links.find(link => link.to === row.attempt.id && link.kind !== "returned");
  if (edge.kind === "signals") return !entry || FROM_ORIGIN.has(entry.kind);
  if (entry && entry.kind === "collected") return false;
  if (!entry) return source?.kind !== "outside";
  if (entry.sender) return source?.kind === "outside";
  if (source?.kind === "outside") return false;
  const caller = stepOf(data, entry.from);
  const from = caller?.attempts.find(item => item.id === entry.from);
  if (!source || !caller || !from) return true;
  return isRowOf(source, { step: caller, attempt: from });
}

/** Loaded attempts behind one connection: the requests that it counts, or the work behind a result. */
export function edgeRows(data: Case, edge: GraphEdge): GroupRow[] {
  if (edge.kind === "result") {
    const target = data.graph.nodes.find(node => node.id === edge.to);
    return allRows(data).filter(row => row.attempt.id === target?.outcome?.attempt_id);
  }
  const steps = new Set(edge.step_ids);
  return allRows(data).filter(row => steps.has(row.step.id) && isRequestOf(data, edge, row));
}

/** The steps that a picked node or connection stands for, so the other views can mark them. */
export function pickedStepIds(data: Case, pick: string | null): ReadonlySet<string> {
  const node = data.graph.nodes.find(item => item.id === pick);
  const edge = data.graph.edges.find(item => item.id === pick);
  return new Set((node ?? edge)?.step_ids);
}

export const stepsOf = (data: Case, ids: ReadonlySet<string>): Step[] =>
  data.steps.filter(step => ids.has(step.id));

/** "Needs you", if any, and the worst outcome of a node. */
export function headOutcomes(node: GraphNode): OutcomeCount[] {
  const all = outcomesOf([node], null);
  return all.slice(0, all[0]?.status === "needs_you" ? 2 : 1);
}

export const nodeOutcomes = (node: GraphNode): OutcomeCount[] => outcomesOf([node], null);

/** Requests that have no line on the canvas, and the ones with no recorded caller. */
export function callerFacts(node: GraphNode, locale: Locale): string[] {
  const { operator_requests: operator, self_requests: self, unknown_callers: unknown } = node;
  return [
    ...(operator > 0
      ? [plural(operator, m.cases_graph_operator_one, m.cases_graph_operator_other, locale)]
      : []),
    ...(self > 0 ? [plural(self, m.cases_graph_self_one, m.cases_graph_self_other, locale)] : []),
    ...(unknown > 0 ? [missingText(unknown, locale)] : []),
  ];
}

export const missingText = (count: number, locale: Locale) =>
  plural(count, m.cases_graph_missing_one, m.cases_graph_missing_other, locale);

export function nodeFacts(data: Case, node: GraphNode, locale: Locale): string[] {
  if (node.kind === "origin") {
    if (!data.origin.accessible) return [];
    const { length } = data.origin.signals;
    return [plural(length, m.cases_signals_one, m.cases_signals_other, locale)];
  }
  if (node.kind === "outside") return [m.cases_graph_outside({}, { locale })];
  if (node.kind === "outcome") {
    return node.outcome && node.outcome.stated_by !== "forge"
      ? [statedBy(data, node.outcome, locale)]
      : [];
  }
  return [
    plural(node.attempts_total, m.cases_attempts_one, m.cases_attempts_other, locale),
    ...callerFacts(node, locale),
  ];
}

export const positionText = (node: GraphNode, locale: Locale) =>
  node.path_positions.map(position => number(position, locale)).join(", ");

/** Everything that the node shows, in one sentence for a screen reader. */
export function nodeLabel(data: Case, node: GraphNode, locale: Locale): string {
  const position = positionText(node, locale);
  return list(
    [
      nodeName(data, node, locale),
      ...(position ? [m.cases_graph_position({ position }, { locale })] : []),
      ...nodeFacts(data, node, locale),
      ...nodeOutcomes(node).map(item => outcomeCount(item.status, item.count, locale)),
    ],
    locale
  );
}

/** Null when the connection has no known number of signals. */
export function edgeCount(edge: GraphEdge, locale: Locale): string | null {
  if (edge.kind === "result") return m.cases_graph_result({}, { locale });
  if (edge.kind === "signals" && edge.count === 0) return null;
  return edge.kind === "signals"
    ? plural(edge.count, m.cases_signals_one, m.cases_signals_other, locale)
    : plural(edge.count, m.cases_graph_requests_one, m.cases_graph_requests_other, locale);
}

/** A mixed connection is drawn as derived, so the text says how many of its requests are. */
export function edgeEvidence(edge: GraphEdge, locale: Locale): string {
  const { derived = 0, recorded = 0 } = edge.evidence_counts;
  if (derived === 0 || recorded === 0) {
    return evidenceText(edge.evidence === "derived" ? "derived" : "recorded", locale).label;
  }
  const total = number(derived + recorded, locale);
  return plural(
    derived,
    input => m.cases_graph_derived_of_one({ ...input, total }, { locale }),
    input => m.cases_graph_derived_of_other({ ...input, total }, { locale }),
    locale
  );
}

export function edgeEnds(data: Case, edge: GraphEdge) {
  const find = (id: string) => data.graph.nodes.find(node => node.id === id);
  return { from: find(edge.from), to: find(edge.to) };
}

export function edgeName(data: Case, edge: GraphEdge, locale: Locale): string {
  const { from, to } = edgeEnds(data, edge);
  if (edge.kind === "requests" && from && to?.kind === "no_access") {
    return linkText("delegated", nodeName(data, from, locale), null, locale);
  }
  const names = {
    from: from ? nodeName(data, from, locale) : "",
    to: to ? nodeName(data, to, locale) : "",
  };
  return edge.kind === "requests"
    ? m.cases_graph_asked(names, { locale })
    : m.cases_graph_led(names, { locale });
}

export const edgeLabel = (data: Case, edge: GraphEdge, locale: Locale) => {
  const count = edgeCount(edge, locale);
  return list(
    [
      edgeName(data, edge, locale),
      ...(count ? [count] : []),
      edgeEvidence(edge, locale),
      ...(edge.on_main_path ? [m.cases_graph_on_path({}, { locale })] : []),
    ],
    locale
  );
};
