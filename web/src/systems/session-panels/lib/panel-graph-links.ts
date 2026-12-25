import type { PanelEdge, PanelNode } from "../types";

/** One edge of the block with its stable key (`from→to`); repeated pairs add their weights. */
export interface PanelGraphLink {
  key: string;
  from: string;
  to: string;
  weight: number;
}

export function panelGraphLinkKey(from: string, to: string): string {
  return `${from}→${to}`;
}

/**
 * The block's edges between known nodes, one per ordered pair, sorted by key. The canvas and the
 * table alternative both read this list, so they always show the same counts (UT-049).
 */
export function panelGraphLinks(
  nodes: readonly PanelNode[],
  edges: readonly PanelEdge[]
): PanelGraphLink[] {
  const known = new Set(nodes.map(node => node.id));
  const byKey = new Map<string, PanelGraphLink>();
  for (const edge of edges) {
    if (!known.has(edge.from) || !known.has(edge.to)) continue;
    const key = panelGraphLinkKey(edge.from, edge.to);
    const weight = Number.isFinite(edge.weight) ? edge.weight : 0;
    const current = byKey.get(key);
    if (current) current.weight += weight;
    else byKey.set(key, { key, from: edge.from, to: edge.to, weight });
  }
  return [...byKey.values()].sort((a, b) => a.key.localeCompare(b.key));
}

export function panelGraphNodeTitle(nodes: readonly PanelNode[], id: string): string {
  return nodes.find(node => node.id === id)?.title ?? id;
}
