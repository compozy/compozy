import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_status";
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
  /**
   * The branch hangs off a context row: a parent the list shows only for its matches. While a
   * Filter facet applies (`hasContext`), only a fold by hand closes it.
   */
  context?: boolean;
}

/** A branch folds by default when one of its rows asks for it (`annotation.fold`). */
export function foldsByDefault(children: readonly SessionPayload[]): boolean {
  return children.some(child => child.annotation?.fold === true);
}

/**
 * The one fold predicate of a child-session branch. Rows, visible order, keyboard cycles and
 * selection ranges all read it. A branch without annotated rows behaves as before: the stored
 * folds alone decide. An annotated branch folds by default, a stored choice wins, and a search
 * match shows it. A context row's branch opens while a Filter facet applies.
 */
export function sessionBranchFolded(
  folds: SessionThreadFoldSet,
  rowKey: string,
  branch: SessionBranchFold
): boolean {
  if (branch.context && folds.hasContext) return folds.hasContext(rowKey);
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
  // Resolve each occurrence separately. For duplicate keys, parent lookup still picks the last.
  interface BranchRow {
    child: SessionPayload;
    key: string;
    topKey?: string;
  }
  const byKey = new Map<string, BranchRow>();
  const branches = children.map(child => {
    const row: BranchRow = { child, key: sessionRowKeyFor(child) };
    byKey.set(row.key, row);
    return row;
  });
  const path: BranchRow[] = [];
  const topKeyOf = (row: BranchRow) => {
    path.length = 0;
    let current = row;
    while (current.topKey === undefined) {
      // Keep the original hop limit for cycles. Their endpoint depends on the starting row.
      if (path.length === children.length) return current.key;
      path.push(current);
      const parentId = sessionListParentId(current.child);
      const parent = parentId
        ? byKey.get(
            sessionRowKey({ computerId: sessionComputerOf(current.child), sessionId: parentId })
          )
        : undefined;
      if (!parent) break;
      current = parent;
    }
    const topKey = current.topKey ?? current.key;
    for (const ancestor of path) ancestor.topKey = topKey;
    return topKey;
  };
  const top: SessionPayload[] = [];
  const nested = new Map<string, SessionPayload[]>();
  for (const row of branches) {
    const { child, key } = row;
    const topKey = topKeyOf(row);
    if (topKey === key) {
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
  /** The group ended: `text` is its outcome, and the member counts say nothing more. */
  ended: boolean;
}

/**
 * The summary line of an annotated group head. A group that runs reads the catalog's `annotated`
 * rollup: every active descendant of the same group, helpers included. A group that ended reads its
 * outcome and the items it left. The list row and the board card share it. `null` for any other row.
 */
export function annotatedGroupSummary(
  session: SessionPayload,
  panel?: { icon: LucideIcon; count?: number },
  locale: Locale = getLocale()
): AnnotatedGroupSummary | null {
  const rollup = session.annotated;
  if (!session.annotation || session.annotation.fold || !rollup) return null;
  const needsYou = panel?.count ?? rollup.needs_you;
  return {
    icon: panel?.icon ?? Puzzle,
    total: rollup.total,
    needsYou,
    text:
      annotatedOutcomeText(session.annotation, locale) ??
      annotatedSummaryText({ ...rollup, needs_you: needsYou }, locale),
    ended: Boolean(session.annotation.outcome),
  };
}

/** "Delivered · 2 left for you". `null` while the group runs. */
function annotatedOutcomeText(
  annotation: NonNullable<SessionPayload["annotation"]>,
  locale: Locale
): string | null {
  if (!annotation.outcome) return null;
  const word = outcomeWord(annotation.outcome, locale);
  const left = annotation.left ?? 0;
  return left > 0
    ? `${word} · ${m.session_status_group_left_for_you({ count: left }, { locale })}`
    : word;
}

function outcomeWord(outcome: string, locale: Locale): string {
  switch (outcome) {
    case "delivered":
      return m.session_status_group_delivered({}, { locale });
    case "partly":
      return m.session_status_group_partly({}, { locale });
    case "cancelled":
      return m.session_status_group_cancelled({}, { locale });
    default:
      return m.session_status_group_finished({}, { locale });
  }
}

function annotatedSummaryText(
  rollup: NonNullable<SessionPayload["annotated"]>,
  locale: Locale
): string {
  const base =
    rollup.total === 0
      ? m.session_status_no_live_members({}, { locale })
      : rollup.total === 1
        ? m.session_status_1_member({}, { locale })
        : m.session_status_total_members({ total: rollup.total }, { locale });
  const parts = [base];
  if (rollup.needs_you > 0) {
    parts.push(
      `${rollup.needs_you} ${rollup.needs_you === 1 ? m.session_status_needs_you_2({}, { locale }) : m.session_status_need_you({}, { locale })}`
    );
  }
  if (rollup.working > 0)
    parts.push(m.session_status_working_working({ working: rollup.working }, { locale }));
  return parts.join(" · ");
}
