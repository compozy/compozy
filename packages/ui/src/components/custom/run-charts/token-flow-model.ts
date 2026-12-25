import type { ReactNode } from "react";

import { runChartColor, type RunChartColor } from "./shared/chart-color";

export interface TokenFlowNode {
  id: string;
  label: string;
  color: RunChartColor;
  /** Icon or logo. The default is a dot in the node color. */
  mark?: ReactNode;
}

export interface TokenFlowUse {
  /** `null` when the provider did not report a model. */
  model: string | null;
  tokens: number;
}

/** The tokens of one worker. */
export interface TokenFlowEntry {
  id: string;
  label: string;
  /** Identifier in `sources`. */
  source: string;
  /** Identifier in `outcomes`. */
  outcome: string;
  /** `null` when the worker sent no report. A report of zero is not a missing report. */
  uses: readonly TokenFlowUse[] | null;
}

export type FlowColumn = 0 | 1 | 2;

export interface FlowNode {
  key: string;
  column: FlowColumn;
  label: string;
  /** CSS color. */
  color: string;
  mark?: ReactNode;
  tokens: number;
}

export interface FlowLink {
  key: string;
  from: string;
  to: string;
  tokens: number;
}

export interface FlowGraph {
  /** Nodes with tokens: sources, then models, then outcomes. */
  nodes: readonly FlowNode[];
  links: readonly FlowLink[];
  total: number;
  /** Labels of the workers without a report. When there is one, the total is not complete. */
  missing: readonly string[];
}

export interface FlowInput {
  sources: readonly TokenFlowNode[];
  models: readonly TokenFlowNode[];
  outcomes: readonly TokenFlowNode[];
  entries: readonly TokenFlowEntry[];
  /** Name of the node for tokens without a model. */
  unknownModel: string;
}

const UNKNOWN_KEY = "1?";
const keyOf = (column: FlowColumn, id: string) => `${column}:${id}`;

function addTokens(totals: Map<string, number>, key: string, tokens: number): void {
  totals.set(key, (totals.get(key) ?? 0) + tokens);
}

function pickNodes(
  column: FlowColumn,
  known: readonly TokenFlowNode[],
  totals: ReadonlyMap<string, number>
): FlowNode[] {
  const nodes: FlowNode[] = [];
  const seen = new Set<string>();
  for (const { id, label, color, mark } of known) {
    const key = keyOf(column, id);
    const tokens = totals.get(key) ?? 0;
    if (tokens <= 0 || seen.has(key)) continue;
    seen.add(key);
    nodes.push({ key, column, label, color: runChartColor(color), mark, tokens });
  }
  // An identifier that the caller did not describe keeps its tokens, so the columns stay equal.
  const prefix = keyOf(column, "");
  for (const [key, tokens] of totals) {
    if (tokens <= 0 || seen.has(key) || !key.startsWith(prefix)) continue;
    const label = key.slice(prefix.length);
    nodes.push({ key, column, label, color: runChartColor("neutral"), tokens });
  }
  return nodes;
}

/**
 * Turns the reports into three columns. Each report adds the same tokens to its source, its model
 * and its outcome, so the three columns always have the same sum.
 */
export function buildTokenFlow({
  sources,
  models,
  outcomes,
  entries,
  unknownModel,
}: FlowInput): FlowGraph {
  const totals = new Map<string, number>();
  const links = new Map<string, FlowLink>();
  const missing: string[] = [];
  let total = 0;
  const connect = (from: string, to: string, tokens: number) => {
    const key = `${from}>${to}`;
    links.set(key, { key, from, to, tokens: (links.get(key)?.tokens ?? 0) + tokens });
  };
  for (const { label, source, outcome, uses } of entries) {
    if (uses === null) {
      missing.push(label);
      continue;
    }
    for (const use of uses) {
      const tokens = Number.isFinite(use.tokens) ? Math.max(0, use.tokens) : 0;
      if (tokens === 0) continue;
      const from = keyOf(0, source);
      const model = use.model === null ? UNKNOWN_KEY : keyOf(1, use.model);
      const to = keyOf(2, outcome);
      total += tokens;
      for (const key of [from, model, to]) addTokens(totals, key, tokens);
      connect(from, model, tokens);
      connect(model, to, tokens);
    }
  }
  const unknown = totals.get(UNKNOWN_KEY) ?? 0;
  return {
    nodes: [
      ...pickNodes(0, sources, totals),
      ...pickNodes(1, models, totals),
      ...(unknown > 0
        ? [
            {
              key: UNKNOWN_KEY,
              column: 1 as const,
              label: unknownModel,
              color: runChartColor("neutral"),
              tokens: unknown,
            },
          ]
        : []),
      ...pickNodes(2, outcomes, totals),
    ],
    links: [...links.values()],
    total,
    missing,
  };
}

/**
 * How much of each link belongs to the path of a node, from 0 to 1. The part that enters a model
 * leaves it in the same proportion.
 */
export function litLinks(graph: FlowGraph, active: string | null): ReadonlyMap<string, number> {
  const lit = new Map<string, number>();
  const node = graph.nodes.find(item => item.key === active);
  if (!node) return lit;
  const tokensOf = new Map(graph.nodes.map(item => [item.key, item.tokens]));
  for (const link of graph.links) {
    if (link.from !== node.key && link.to !== node.key) continue;
    lit.set(link.key, 1);
    if (node.column === 1) continue;
    const model = node.column === 0 ? link.to : link.from;
    const part = link.tokens / (tokensOf.get(model) || 1);
    for (const next of graph.links) {
      const follows = node.column === 0 ? next.from === model : next.to === model;
      if (follows) lit.set(next.key, Math.min(1, (lit.get(next.key) ?? 0) + part));
    }
  }
  return lit;
}

export interface FlowPart {
  node: FlowNode;
  tokens: number;
}

/** The nodes on one side of a node, the largest part first. */
export function flowParts(graph: FlowGraph, key: string, side: "from" | "to"): FlowPart[] {
  const byKey = new Map(graph.nodes.map(node => [node.key, node]));
  return graph.links
    .flatMap(link => {
      const own = side === "to" ? link.from : link.to;
      const other = byKey.get(side === "to" ? link.to : link.from);
      return own === key && other ? [{ node: other, tokens: link.tokens }] : [];
    })
    .sort((a, b) => b.tokens - a.tokens);
}
