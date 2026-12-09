import { Puzzle, type LucideIcon } from "@compozy/ui/icons";

import type { SessionPayload } from "../types";
import { sessionListParentId } from "./session-hierarchy";
import { sessionComputerOf, sessionRowKey, sessionRowKeyFor } from "./session-row-ref";
import type { SessionThreadFoldSet } from "./session-sidebar-scope";

/** How a child-session branch folds (US-018). */
export interface SessionBranchFold {
  /** A row of the branch carries `annotation.fold`: the branch folds until the operator opens it. */
  foldsByDefault: boolean;
  /** An active search matched a row of the branch: it shows with its parent. */
  revealed: boolean;
}

/** A branch folds by default when one of its rows asks for it (`annotation.fold`). */
export function foldsByDefault(children: readonly SessionPayload[]): boolean {
  return children.some(child => child.annotation?.fold === true);
}

/**
 * The one fold predicate of a child-session branch. Rows, visible order, keyboard cycles and
 * selection ranges all read it. A branch without annotated rows behaves as before: the stored
 * folds alone decide. An annotated branch folds by default, a stored choice wins, and a search
 * match shows it.
 */
export function sessionBranchFolded(
  folds: SessionThreadFoldSet,
  rowKey: string,
  branch: SessionBranchFold
): boolean {
  if (!branch.foldsByDefault) return folds.has(rowKey);
  if (branch.revealed) return false;
  return folds.hasFoldedByDefault?.(rowKey) ?? true;
}

/** An annotated thread's rows: the root's direct children, each with its own descendants. */
export interface AnnotatedThreadBranches {
  top: SessionPayload[];
  /** Descendants of each top row, keyed by its row key, in thread order. */
  nested: Map<string, SessionPayload[]>;
}

/**
 * Nests the rows of an annotated thread one level deeper: a helper sits under the member that
 * started it. Deeper chains stay in their top row's branch. A row whose parent is not in the
 * thread is a top row, so nothing vanishes.
 */
export function annotatedThreadBranches(
  children: readonly SessionPayload[]
): AnnotatedThreadBranches {
  const byKey = new Map(children.map(child => [sessionRowKeyFor(child), child]));
  const parentOf = (session: SessionPayload) => {
    const parentId = sessionListParentId(session);
    if (parentId === "") return undefined;
    return byKey.get(
      sessionRowKey({ computerId: sessionComputerOf(session), sessionId: parentId })
    );
  };
  const topKeyOf = (session: SessionPayload) => {
    let current = session;
    // Bounded by the thread size, so malformed lineage cannot loop.
    for (let hops = 0; hops < children.length; hops += 1) {
      const parent = parentOf(current);
      if (parent === undefined) break;
      current = parent;
    }
    return sessionRowKeyFor(current);
  };
  const top: SessionPayload[] = [];
  const nested = new Map<string, SessionPayload[]>();
  for (const child of children) {
    const topKey = topKeyOf(child);
    if (topKey === sessionRowKeyFor(child)) {
      top.push(child);
      continue;
    }
    const rows = nested.get(topKey);
    if (rows) rows.push(child);
    else nested.set(topKey, [child]);
  }
  return { top, nested };
}

/** The parent row of an annotated group: its rollup and the summary line it shows. */
export interface AnnotatedGroupSummary {
  icon: LucideIcon;
  total: number;
  needsYou: number;
  text: string;
}

/**
 * The panel mark of a session. The panel projection (session panels) is not in the catalog yet,
 * so the mark derives from the annotation: the group head (an annotated session that does not
 * fold itself) carries it. The icon is the generic extension glyph until the panel icon token
 * reaches the catalog.
 */
export function sessionPanelMarkIcon(session: SessionPayload): LucideIcon | null {
  const annotation = session.annotation;
  if (!annotation || annotation.fold) return null;
  return Puzzle;
}

/**
 * The summary line of an annotated group head, from the catalog's `annotated` rollup: every
 * active descendant of the same group, helpers included. `null` for any other row.
 */
export function annotatedGroupSummary(session: SessionPayload): AnnotatedGroupSummary | null {
  const icon = sessionPanelMarkIcon(session);
  const rollup = session.annotated;
  if (icon === null || !rollup) return null;
  return {
    icon,
    total: rollup.total,
    needsYou: rollup.needs_you,
    text: annotatedSummaryText(rollup),
  };
}

function annotatedSummaryText(rollup: NonNullable<SessionPayload["annotated"]>): string {
  if (rollup.total === 0) return "No live members";
  const base = rollup.total === 1 ? "1 member" : `${rollup.total} members`;
  if (rollup.needs_you > 0) {
    return `${base} · ${rollup.needs_you} ${rollup.needs_you === 1 ? "needs you" : "need you"}`;
  }
  if (rollup.working > 0) return `${base} · ${rollup.working} working`;
  return base;
}
