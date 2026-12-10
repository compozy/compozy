/**
 * Pure tree helpers for `ComponentBlock`: stable child keys, sibling lookups for sources and
 * drafts, and stack layout classes.
 */
import type { BlockNode, DraftNode, SourceItem, StackNode, StatNode } from "./types";

export const STACK_GAP_CLASS: Record<StackNode["props"]["gap"], string> = {
  sm: "gap-2",
  md: "gap-3.5",
  lg: "gap-4",
};

/** Grid columns collapse to one column when the card is narrower than 420 px. */
export const GRID_COLUMNS_CLASS: Record<2 | 3 | 4, string> = {
  2: "grid-cols-1 @[420px]/card:grid-cols-2",
  3: "grid-cols-1 @[420px]/card:grid-cols-3",
  4: "grid-cols-1 @[420px]/card:grid-cols-2 @[540px]/card:grid-cols-4",
};

export interface KeyedNode {
  key: string;
  node: BlockNode;
}

function hasChildren(node: BlockNode): node is BlockNode & { children?: BlockNode[] } {
  return node.type === "card" || node.type === "stack";
}

export function childNodes(node: BlockNode): BlockNode[] {
  if (!hasChildren(node)) return [];
  const children = (node as { children?: unknown }).children;
  return Array.isArray(children) ? (children as BlockNode[]) : [];
}

/** Children with stable keys: the node `id` when present, else its type and position. */
export function keyedChildren(nodes: readonly BlockNode[], prefix: string): KeyedNode[] {
  const keyed: KeyedNode[] = [];
  for (const [index, node] of nodes.entries()) {
    keyed.push({
      key: node.id ? `id:${node.id}` : `${prefix}.${index}:${String(node.type)}`,
      node,
    });
  }
  return keyed;
}

export function isAllStats(nodes: readonly BlockNode[]): nodes is readonly StatNode[] {
  return nodes.length > 0 && nodes.every(node => node.type === "stat");
}

/** The first `sources` items in the tree, which `[n]` markers in sibling markdown link to. */
export function findSources(node: BlockNode): readonly SourceItem[] | null {
  if (node.type === "sources") return node.props.items.length > 0 ? node.props.items : null;
  for (const child of childNodes(node)) {
    const found = findSources(child);
    if (found) return found;
  }
  return null;
}

/** The first `draft` node in the tree, which `$active_draft` action content refers to. */
export function findDraft(node: BlockNode): DraftNode["props"] | null {
  if (node.type === "draft") return node.props;
  for (const child of childNodes(node)) {
    const found = findDraft(child);
    if (found) return found;
  }
  return null;
}
