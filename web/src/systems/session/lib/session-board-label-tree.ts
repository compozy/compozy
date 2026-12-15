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
}

interface MutableBoardLabelDescendantNode {
  session: SessionPayload;
  children: MutableBoardLabelDescendantNode[];
}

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

/**
 * Iteratively attaches every reachable descendant without a depth cap, keeping cycle protection
 * and pre-order sibling ordering so deep child-only matches are never dropped below context rows.
 */
function buildSubtree(
  rootParentKey: string,
  childrenByParent: ReadonlyMap<string, SessionPayload[]>,
  visited: Set<string>
): MutableBoardLabelDescendantNode[] {
  const topLevel: MutableBoardLabelDescendantNode[] = [];
  const stack: Array<{ parentKey: string; target: MutableBoardLabelDescendantNode[] }> = [
    { parentKey: rootParentKey, target: topLevel },
  ];
  while (stack.length > 0) {
    const current = stack.pop();
    if (!current) continue;
    const children = childrenByParent.get(current.parentKey);
    if (!children || children.length === 0) continue;
    const nextFrames: Array<{ parentKey: string; target: MutableBoardLabelDescendantNode[] }> = [];
    for (const child of children) {
      const childKey = sessionRowKeyFor(child);
      if (visited.has(childKey)) continue;
      visited.add(childKey);
      const node: MutableBoardLabelDescendantNode = {
        session: child,
        children: [],
      };
      current.target.push(node);
      nextFrames.push({ parentKey: childKey, target: node.children });
    }
    for (let i = nextFrames.length - 1; i >= 0; i -= 1) {
      const frame = nextFrames[i];
      if (frame) stack.push(frame);
    }
  }
  return topLevel;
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
    return { directChildren: [] };
  }
  const normalizedRoot = withSessionComputer(root, computerId);
  const rootKey = sessionRowKey({ computerId, sessionId: normalizedRoot.id });
  const tree = buildSessionTree([normalizedRoot, ...unique]);
  const visited = new Set<string>([rootKey]);

  const directChildren = buildSubtree(rootKey, tree.childrenByParent, visited);

  // Preserve any descendant whose intermediate ancestor was omitted from the loaded page.
  for (const candidate of tree.roots) {
    const candidateKey = sessionRowKeyFor(candidate);
    if (candidateKey === rootKey || visited.has(candidateKey)) continue;
    visited.add(candidateKey);
    directChildren.push({
      session: candidate,
      children: buildSubtree(candidateKey, tree.childrenByParent, visited),
    });
  }

  // Fallback for any cyclic component disconnected from the root and tree.roots.
  for (const candidate of unique) {
    const candidateKey = sessionRowKeyFor(candidate);
    if (visited.has(candidateKey)) continue;
    visited.add(candidateKey);
    directChildren.push({
      session: candidate,
      children: buildSubtree(candidateKey, tree.childrenByParent, visited),
    });
  }

  return {
    directChildren,
  };
}
