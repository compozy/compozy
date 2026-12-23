/** Names and counts of the graph, shared by the canvas, the list of connections and the selection. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/cases";

import { list, number, plural } from "../case-tracking-shared/format";
import {
  agentText,
  evidenceText,
  linkText,
  outcomeCount,
  outcomeLabel,
  statedBy,
} from "../case-tracking-shared/labels";
import type { Case, GraphEdge, GraphNode } from "../case-tracking-shared/model";
import {
  allRows,
  badOutcomes,
  outcomesOf,
  stepOf,
  type GroupRow,
  type OutcomeCount,
} from "../case-tracking-shared/selectors";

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
    default:
      return agentText({ label: node.label ?? "", role: node.role }, locale);
  }
}

const isDenied = (row: GroupRow) => row.attempt.session?.accessible === false;

/** Loaded attempts of one node. Its totals come from the read and count every attempt. */
export function nodeRows(data: Case, node: GraphNode): GroupRow[] {
  const steps = new Set(node.step_ids);
  return allRows(data).filter(
    row => steps.has(row.step.id) && isDenied(row) === (node.kind === "no_access")
  );
}

export const nodeOutcomes = (node: GraphNode): OutcomeCount[] => outcomesOf([node], null);

/** What a node shows without a selection: "needs you", if any, and the worst of the other outcomes. */
export function headOutcomes(node: GraphNode): OutcomeCount[] {
  const bad = badOutcomes(nodeOutcomes(node));
  return bad.slice(0, bad[0]?.status === "needs_you" ? 2 : 1);
}

const nodeOf = (data: Case, attemptId: string): GraphNode | undefined => {
  const row = allRows(data).find(item => item.attempt.id === attemptId);
  if (!row) return undefined;
  return data.graph.nodes.find(node =>
    isDenied(row) ? node.kind === "no_access" : node.step_ids.includes(row.step.id)
  );
};

/** The node of the attempt that another view selected. */
export const nodeIdOf = (data: Case, attemptId: string | null) =>
  attemptId ? (nodeOf(data, attemptId)?.id ?? null) : null;

/** Loaded attempts behind one connection: the requests that it counts, or the work that led to a result. */
export function edgeRows(data: Case, edge: GraphEdge): GroupRow[] {
  const source = data.graph.nodes.find(node => node.id === edge.from);
  if (edge.kind === "result") {
    const target = data.graph.nodes.find(node => node.id === edge.to);
    return allRows(data).filter(row => row.attempt.id === target?.outcome?.attempt_id);
  }
  const requests = new Set(
    data.links.flatMap(link => {
      if (link.kind === "returned" || nodeOf(data, link.to)?.id !== edge.to) return [];
      if (edge.kind === "signals") return link.kind === "collected" ? [link.to] : [];
      const from = link.sender
        ? link.sender.title === source?.label
        : nodeOf(data, stepOf(data, link.from) ? link.from : "")?.id === edge.from;
      return from ? [link.to] : [];
    })
  );
  return allRows(data).filter(row => requests.has(row.attempt.id));
}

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

/** Requests that have no line on the canvas. */
export function callerFacts(node: GraphNode, locale: Locale): string[] {
  const { operator_requests: operator, self_requests: self, unknown_callers: unknown } = node;
  return [
    ...(operator > 0
      ? [plural(operator, m.cases_graph_operator_one, m.cases_graph_operator_other, locale)]
      : []),
    ...(self > 0 ? [plural(self, m.cases_graph_self_one, m.cases_graph_self_other, locale)] : []),
    ...(unknown > 0
      ? [plural(unknown, m.cases_graph_missing_one, m.cases_graph_missing_other, locale)]
      : []),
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

export function edgeCount(edge: GraphEdge, locale: Locale): string {
  if (edge.kind === "result") return m.cases_graph_result({}, { locale });
  return edge.kind === "signals"
    ? plural(edge.count, m.cases_signals_one, m.cases_signals_other, locale)
    : plural(edge.count, m.cases_graph_requests_one, m.cases_graph_requests_other, locale);
}

/** A mixed connection is drawn as derived, so the text says how many of its requests are. */
export function edgeEvidence(edge: GraphEdge, locale: Locale): string {
  const { derived = 0, recorded = 0 } = edge.evidence_counts;
  if (derived === 0 || recorded === 0) return evidenceText(edge.evidence, locale).label;
  const total = number(derived + recorded, locale);
  return plural(
    derived,
    (input, options) => m.cases_graph_derived_of_one({ ...input, total }, options),
    (input, options) => m.cases_graph_derived_of_other({ ...input, total }, options),
    locale
  );
}

export function edgeEnds(data: Case, edge: GraphEdge) {
  const find = (id: string) => data.graph.nodes.find(node => node.id === id);
  return { from: find(edge.from), to: find(edge.to) };
}

export function edgeName(data: Case, edge: GraphEdge, locale: Locale): string {
  const ends = edgeEnds(data, edge);
  if (edge.kind === "requests" && ends.from && ends.to?.kind === "no_access") {
    return linkText("delegated", nodeName(data, ends.from, locale), null, locale);
  }
  const names = {
    from: ends.from ? nodeName(data, ends.from, locale) : "",
    to: ends.to ? nodeName(data, ends.to, locale) : "",
  };
  return edge.kind === "requests"
    ? m.cases_graph_asked(names, { locale })
    : m.cases_graph_led(names, { locale });
}

export const edgeLabel = (data: Case, edge: GraphEdge, locale: Locale) =>
  list([edgeName(data, edge, locale), edgeCount(edge, locale), edgeEvidence(edge, locale)], locale);
