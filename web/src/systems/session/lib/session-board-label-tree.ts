import type { ComputerId } from "@/lib/computer-scope";

import { buildSessionTree } from "./session-hierarchy";
import { sessionRowKey, sessionRowKeyFor, withSessionComputer } from "./session-row-ref";
import type { SessionPayload } from "../types";

export interface BoardLabelDescendantNode {
  session: SessionPayload;
  children: readonly BoardLabelDescendantNode[];
}

export interface BoardLabelDescendantTree {
  /** Depth-1 children directly under the root (plus any unparented fallback descendants). */
  directChildren: readonly BoardLabelDescendantNode[];
  /** Total unique descendants attached across all levels. */
  totalDescendants: number;
}

const MAX_RENDER_DEPTH = 12;

function dedupeDescendants(
  rootId: string,
  descendants: readonly SessionPayload[],
  computerId: ComputerId
): SessionPayload[] {
  const byId = new Map<string, SessionPayload>();
  for (const raw of descendants) {
    if (raw.id === rootId) continue;
    const normalized = withSessionComputer(raw, computerId);
    const existing = byId.get(normalized.id);
    // Prefer a direct hit over a context-only ancestor copy when both appear in the input.
    if (!existing || (existing.listContext && !normalized.listContext)) {
      byId.set(normalized.id, normalized);
    }
  }
  return [...byId.values()];
}

function buildSubtree(
  parentKey: string,
  childrenByParent: ReadonlyMap<string, SessionPayload[]>,
  visited: Set<string>,
  depth: number
): BoardLabelDescendantNode[] {
  if (depth > MAX_RENDER_DEPTH) return [];
  const children = childrenByParent.get(parentKey);
  if (!children || children.length === 0) return [];
  const nodes: BoardLabelDescendantNode[] = [];
  for (const child of children) {
    const childKey = sessionRowKeyFor(child);
    if (visited.has(childKey)) continue;
    visited.add(childKey);
    nodes.push({
      session: child,
      children: buildSubtree(childKey, childrenByParent, visited, depth + 1),
    });
  }
  return nodes;
}

/**
 * Rebuilds the display hierarchy for one Kanban label card's descendants using the shared
 * `buildSessionTree` rules (`tree_parent_session_id` continuations, spawned children, subagents,
 * and cycle protection) so deeper branches never flatten or render a grandchild before its parent.
 */
export function buildBoardLabelDescendantTree(
  root: SessionPayload,
  descendants: readonly SessionPayload[],
  computerId: ComputerId
): BoardLabelDescendantTree {
  const unique = dedupeDescendants(root.id, descendants, computerId);
  if (unique.length === 0) {
    return { directChildren: [], totalDescendants: 0 };
  }
  const normalizedRoot = withSessionComputer(root, computerId);
  const rootKey = sessionRowKey({ computerId, sessionId: normalizedRoot.id });
  const tree = buildSessionTree([normalizedRoot, ...unique]);
  const visited = new Set<string>([rootKey]);

  const directChildren = buildSubtree(rootKey, tree.childrenByParent, visited, 1);

  // Preserve any descendant whose intermediate ancestor was omitted from the loaded page.
  for (const candidate of tree.roots) {
    const candidateKey = sessionRowKeyFor(candidate);
    if (candidateKey === rootKey || visited.has(candidateKey)) continue;
    visited.add(candidateKey);
    directChildren.push({
      session: candidate,
      children: buildSubtree(candidateKey, tree.childrenByParent, visited, 2),
    });
  }

  return {
    directChildren,
    totalDescendants: unique.length,
  };
}
