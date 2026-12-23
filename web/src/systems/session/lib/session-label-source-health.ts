import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import type { ComputerSessionsSource } from "../hooks/use-computer-sessions-sources";
import type { SessionLabelSourcesModel } from "../hooks/use-session-label-sources";
import { sourceCatalogKey } from "./session-labels-model";
import type { SessionLabelSourceCatalog, SessionLabelViewState } from "./session-labels-types";
import { hasActiveLabelFilters } from "./session-labels-view-state";

export interface LabelSourceHealthItem {
  /** Exact `(computerId, profileId)` source key from `sourceCatalogKey`. */
  sourceKey: string;
  computerId: ComputerId;
  computerName: string;
  profileId: string;
  profileName: string;
  /** Human-readable source label (`computerName` or `computerName · profileName` when multi-profile). */
  label: string;
  error?: string;
}

export interface LabelSourceFailedItem extends LabelSourceHealthItem {
  /** Present only when a real refetch/retry handler exists; never a no-op. */
  retry?: () => void;
}

export interface LabelSourceOfflineItem extends LabelSourceHealthItem {
  hasCachedCatalog: boolean;
}

export interface LabelSourceHealthSummary {
  /** True when the current view has an active label filter, sort, group or board column axis. */
  active: boolean;
  loading: LabelSourceHealthItem[];
  failed: LabelSourceFailedItem[];
  forbidden: LabelSourceHealthItem[];
  unsupported: LabelSourceHealthItem[];
  offline: LabelSourceOfflineItem[];
  /** Deduplicated source labels whose catalogs are not `ok` (excluded from live totals). */
  uncountedNames: string[];
  /** True when any non-offline catalog issue needs an explicit status or Retry notice. */
  hasIssues: boolean;
}

export type LabelSourcesWithRetry = SessionLabelSourcesModel & {
  retrySource?: (sourceKey: string) => void;
};

export function hasLabelConstraintForMode(
  labelView: SessionLabelViewState | undefined,
  mode: "list" | "board"
): boolean {
  if (!labelView) return false;
  return (
    hasActiveLabelFilters(labelView) ||
    labelView.sortGroup !== null ||
    (mode === "board" ? labelView.columnGroup !== null : labelView.groupBy !== null)
  );
}

function emptyHealthSummary(): LabelSourceHealthSummary {
  return {
    active: false,
    loading: [],
    failed: [],
    forbidden: [],
    unsupported: [],
    offline: [],
    uncountedNames: [],
    hasIssues: false,
  };
}

function sourceDisplayLabel(
  source: SessionLabelSourceCatalog,
  profilesPerComputer: ReadonlyMap<string, number>
): string {
  const cid = normalizeComputerId(source.computerId);
  const count = profilesPerComputer.get(cid) ?? 1;
  if (count > 1 && source.profileName) {
    return `${source.computerName} · ${source.profileName}`;
  }
  return source.computerName;
}

/**
 * Summarizes non-`ok` label catalog sources at exact `(computer, profile)` granularity for List
 * and Board surfaces (`#112`, `#122`, `_dx.md:104`, `_spec.md:225`, `_uiux.md:80`) so loading,
 * retryable failures, denials, unsupported daemons, and offline sources stay distinct and never
 * appear as silently complete views.
 */
export function summarizeLabelSourceHealth(options: {
  labelSources: LabelSourcesWithRetry | undefined;
  labelView: SessionLabelViewState | undefined;
  mode: "list" | "board";
  computerId?: ComputerId;
  onRetrySource?: (sourceKey: string, item: LabelSourceHealthItem) => void;
}): LabelSourceHealthSummary {
  const { labelSources, labelView, mode, computerId, onRetrySource } = options;
  if (!labelSources || !hasLabelConstraintForMode(labelView, mode)) {
    return emptyHealthSummary();
  }

  const normalizedFilter = computerId ? normalizeComputerId(computerId) : null;
  const scoped = normalizedFilter
    ? labelSources.sources.filter(item => normalizeComputerId(item.computerId) === normalizedFilter)
    : labelSources.sources;

  const profilesPerComputer = new Map<string, number>();
  for (const item of scoped) {
    const cid = normalizeComputerId(item.computerId);
    profilesPerComputer.set(cid, (profilesPerComputer.get(cid) ?? 0) + 1);
  }

  const loading: LabelSourceHealthItem[] = [];
  const failed: LabelSourceFailedItem[] = [];
  const forbidden: LabelSourceHealthItem[] = [];
  const unsupported: LabelSourceHealthItem[] = [];
  const offline: LabelSourceOfflineItem[] = [];
  const uncountedSet = new Set<string>();
  const seenKeys = new Set<string>();

  for (const source of scoped) {
    if (source.status === "ok") continue;
    const cid = normalizeComputerId(source.computerId);
    const sk = sourceCatalogKey(cid, source.profileId);
    if (seenKeys.has(sk)) continue;
    seenKeys.add(sk);

    const label = sourceDisplayLabel(source, profilesPerComputer);
    const baseItem: LabelSourceHealthItem = {
      sourceKey: sk,
      computerId: source.computerId,
      computerName: source.computerName,
      profileId: source.profileId,
      profileName: source.profileName,
      label,
      error: source.error,
    };
    uncountedSet.add(label);

    switch (source.status) {
      case "loading":
        loading.push(baseItem);
        break;
      case "error": {
        const retryFn = onRetrySource
          ? () => onRetrySource(sk, baseItem)
          : labelSources.retrySource
            ? () => labelSources.retrySource!(sk)
            : undefined;
        failed.push({ ...baseItem, retry: retryFn });
        break;
      }
      case "forbidden":
        forbidden.push(baseItem);
        break;
      case "unsupported":
        unsupported.push(baseItem);
        break;
      case "offline":
        offline.push({ ...baseItem, hasCachedCatalog: source.revision !== "" });
        break;
    }
  }

  const uncountedNames = [...uncountedSet];
  const hasIssues =
    loading.length > 0 || failed.length > 0 || forbidden.length > 0 || unsupported.length > 0;

  return {
    active: true,
    loading,
    failed,
    forbidden,
    unsupported,
    offline,
    uncountedNames,
    hasIssues,
  };
}

/** The computers that the merged list's own footer already reports, so no label notice repeats them. */
export function collectTogetherFooterExclusions(
  together: boolean,
  sources: readonly ComputerSessionsSource[]
) {
  const footerFailedIds = new Set<string>();
  const footerLoadingIds = new Set<string>();
  const footerUncountedNames = new Set<string>();
  if (together) {
    for (const source of sources) {
      if (source.read === "failed" || source.read === "denied") footerFailedIds.add(source.key);
      if (source.read === "connecting") footerLoadingIds.add(source.key);
      if (source.read !== "ok") footerUncountedNames.add(source.name);
    }
  }
  return { footerFailedIds, footerLoadingIds, footerUncountedNames };
}
