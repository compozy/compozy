/**
 * Generic host models and pure selectors for S1, S2, S3, S5, and S13.
 * Carries zero extension-specific nouns so any extension panel can plug in.
 */
import type { LucideIcon } from "@compozy/ui/icons";

import {
  childSessionSignalState,
  type ChildSessionSignalState,
} from "@/systems/session/lib/session-hierarchy";
import type { SessionPayload } from "@/systems/session/types";

export interface ExtensionPanelSpec {
  id: string;
  extensionName: string;
  title: string;
  icon: LucideIcon;
  count?: number;
  attention?: boolean;
  shortcut?: string;
  unhealthyReason?: string;
  defaultTooltipOpen?: boolean;
}

/** S1 canonical order: extension name ascending, then panel id ascending. */
export function sortExtensionPanels(
  panels: readonly ExtensionPanelSpec[]
): readonly ExtensionPanelSpec[] {
  return [...panels].sort((a, b) => {
    const extOrder = a.extensionName.localeCompare(b.extensionName);
    if (extOrder !== 0) return extOrder;
    return a.id.localeCompare(b.id);
  });
}

export interface AnnotatedChildItem {
  id: string;
  session: SessionPayload;
  displayName: string;
  /** Parent child id when nested one level deeper (e.g. a sub-member or helper). */
  parentItemId?: string;
  subtitle?: string;
  needsYou?: boolean;
  failed?: boolean;
  working?: boolean;
}

export interface AnnotatedParentSummary {
  liveCount: number;
  needsYouCount: number;
  failedCount: number;
  workingCount: number;
  standingByCount?: number;
  parentActive?: boolean;
  archivedCount: number;
  nounSingular: string;
  nounPlural: string;
}

/**
 * Parent trailing summary phrase modeled on AffectUI `agent-fleet-clean.tsx`:
 * needs you first, then failed, then working; strict plural agreement.
 */
export function formatAnnotatedSummary(summary: AnnotatedParentSummary): string {
  if (summary.liveCount === 0) return `No live ${summary.nounPlural}`;
  const base =
    summary.liveCount === 1
      ? `1 ${summary.nounSingular}`
      : `${summary.liveCount} ${summary.nounPlural}`;
  if (summary.needsYouCount > 0) {
    const verb = summary.needsYouCount === 1 ? "needs you" : "need you";
    return `${base} · ${summary.needsYouCount} ${verb}`;
  }
  if (summary.failedCount > 0) {
    return `${base} · ${summary.failedCount} failed`;
  }
  if (summary.workingCount > 0) {
    return `${base} · ${summary.workingCount} working`;
  }
  return base;
}

/** Most urgent signal across folded descendants (`attention` > `failed` > `running`). */
export function mostUrgentChildSignal(
  items: readonly AnnotatedChildItem[]
): ChildSessionSignalState | null {
  return childSessionSignalState(items.map(item => item.session));
}

export interface FilteredAnnotatedTree {
  visibleIds: ReadonlySet<string>;
  matchedIds: ReadonlySet<string>;
  matchCount: number;
}

/**
 * Filters annotated children by query while keeping every ancestor of a matching
 * descendant so search matches inside a folded branch always render with context.
 */
export function filterAnnotatedTree(
  items: readonly AnnotatedChildItem[],
  query: string
): FilteredAnnotatedTree {
  const normalized = query.trim().toLowerCase();
  if (normalized.length === 0) {
    return {
      visibleIds: new Set(items.map(item => item.id)),
      matchedIds: new Set(),
      matchCount: 0,
    };
  }
  const byId = new Map(items.map(item => [item.id, item]));
  const matchedIds = new Set<string>();
  const visibleIds = new Set<string>();

  for (const item of items) {
    const haystack =
      `${item.displayName} ${item.subtitle ?? ""} ${item.session.name ?? ""}`.toLowerCase();
    if (!haystack.includes(normalized)) continue;
    matchedIds.add(item.id);
    visibleIds.add(item.id);
    let cursor = item.parentItemId;
    while (cursor && !visibleIds.has(cursor)) {
      visibleIds.add(cursor);
      cursor = byId.get(cursor)?.parentItemId;
    }
  }

  return { visibleIds, matchedIds, matchCount: matchedIds.size };
}

export type HostPanelStateKind =
  | "loaded"
  | "opening"
  | "timeout"
  | "crashed"
  | "reconnecting"
  | "version-mismatch"
  | "missing-capability"
  | "unsupported-block"
  | "invalid-block"
  | "disabled";

export type RightRegionActivePanel = "none" | "review" | string;
