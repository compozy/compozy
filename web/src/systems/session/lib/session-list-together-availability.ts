import { type Locale, getLocale } from "@compozy/i18n";
import type { DataScope } from "@/systems/workspace";

import type { ComputerSessionsSource } from "../hooks/use-computer-sessions-sources";
import type { SessionCatalogPageResponse, SessionListFilters } from "../types";
import { isValidSessionCatalogPageLabelContract } from "./session-catalog-label-contract";

/** True when a catalog read error represents revoked/forbidden access (403) rather than a retryable failure. */
export function isDeniedLabelReadError(error: unknown): boolean {
  if (!error || typeof error !== "object") return false;
  if (Reflect.get(error, "status") === 403) return true;
  const code = Reflect.get(error, "code") ?? Reflect.get(error, "labelCode");
  return (
    code === "session_label_forbidden" || code === "remote_scope_denied" || code === "forbidden"
  );
}

export interface TogetherLabelSpecFailure {
  kind: "error" | "denied";
}

export interface TogetherLabelQuerySlotState {
  specKey: string;
  cursor: string | undefined;
  filters: SessionListFilters;
  active: boolean;
}

export interface TogetherLabelQueryResultState {
  data?: SessionCatalogPageResponse;
  isError: boolean;
  error?: unknown;
}

export interface TogetherRetryableFailure {
  id: string;
  specKey: string;
  name: string;
  retry: () => void;
}

export interface TogetherDeniedFailure {
  id: string;
  specKey: string;
  name: string;
}

export function isFailedTogetherLabelSlot(
  filters: SessionListFilters,
  query: Pick<TogetherLabelQueryResultState, "data" | "isError"> | undefined,
  locale: Locale = getLocale()
): boolean {
  if (!query) return false;
  if (query.isError) return true;
  return Boolean(
    query.data && !isValidSessionCatalogPageLabelContract(filters, query.data, undefined, locale)
  );
}

/**
 * Reconciles per-profile failure gating for label-constrained Together reads:
 * - Any failed or invalid head/continuation page removes the whole profile (`specKey`) from live
 *   merge/counts and drops its saved continuation cursors so stale rows never leak and failed
 *   cursors never replay.
 * - Healthy sibling profiles on the same computer keep both their rows and continuation cursors.
 * - A failed/denied profile stays gated across stale or manual cache writes (`setQueryData`) and
 *   recovers only when an explicit retry or non-manual network query fetch delivers a valid
 *   page-1 (`cursor: undefined`) response.
 */
export function reconcileTogetherLabelFailures(
  options: {
    slots: readonly TogetherLabelQuerySlotState[];
    queries: readonly (TogetherLabelQueryResultState | undefined)[];
    previousFailed: Readonly<Record<string, TogetherLabelSpecFailure>>;
    previousBySource: Readonly<Record<string, string[]>>;
  },
  locale: Locale = getLocale()
): {
  failed: Record<string, TogetherLabelSpecFailure>;
  bySource: Record<string, string[]>;
  changed: boolean;
} {
  const { slots, queries, previousFailed, previousBySource } = options;
  const activeHeadSpecs = new Set<string>();
  const detectedBySpec = new Map<string, "error" | "denied">();

  for (let index = 0; index < slots.length; index++) {
    const slot = slots[index]!;
    const query = queries[index];
    if (slot.cursor === undefined && slot.active) {
      activeHeadSpecs.add(slot.specKey);
    }
    if (!slot.active || !isFailedTogetherLabelSlot(slot.filters, query, locale)) continue;
    const kind = isDeniedLabelReadError(query?.error) ? "denied" : "error";
    if (detectedBySpec.get(slot.specKey) !== "denied") {
      detectedBySpec.set(slot.specKey, kind);
    }
  }

  const nextFailed: Record<string, TogetherLabelSpecFailure> = {};
  const nextBySource: Record<string, string[]> = { ...previousBySource };
  let changed = false;

  for (const [specKey, entry] of Object.entries(previousFailed)) {
    if (!activeHeadSpecs.has(specKey)) {
      changed = true;
      continue;
    }
    const detected = detectedBySpec.get(specKey);
    const nextKind = detected ?? entry.kind;
    nextFailed[specKey] = entry.kind === nextKind ? entry : { kind: nextKind };
    if (entry.kind !== nextKind) {
      changed = true;
    }
    if (specKey in nextBySource) {
      delete nextBySource[specKey];
      changed = true;
    }
  }

  for (const [specKey, kind] of detectedBySpec) {
    if (specKey in nextFailed) continue;
    nextFailed[specKey] = { kind };
    changed = true;
    if (specKey in nextBySource) {
      delete nextBySource[specKey];
      changed = true;
    }
  }

  return {
    failed: changed ? nextFailed : (previousFailed as Record<string, TogetherLabelSpecFailure>),
    bySource: changed ? nextBySource : (previousBySource as Record<string, string[]>),
    changed,
  };
}

/** Projects per-profile/per-computer availability into retryable failures, denials, and unavailable specKeys. */
export function buildTogetherFlatAvailability<
  TQuery extends {
    data?: SessionCatalogPageResponse;
    isError: boolean;
    refetch: () => Promise<{ data?: SessionCatalogPageResponse; isError: boolean }>;
  },
>(
  options: {
    sources: readonly ComputerSessionsSource[];
    querySpecs: readonly {
      specKey: string;
      profileId?: string;
      source: ComputerSessionsSource;
      emptyRemoteMatch: boolean;
    }[];
    slots: readonly {
      specKey: string;
      cursor: string | undefined;
      source: ComputerSessionsSource;
      filters: SessionListFilters;
      emptyRemoteMatch: boolean;
    }[];
    queries: readonly TQuery[];
    scope: DataScope | null;
    enabled: boolean;
    includeSourceFailures: boolean;
    hasLabelConstraints: boolean;
    failedSpecs: Readonly<Record<string, TogetherLabelSpecFailure>>;
    onRetrySpec: (
      specKey: string,
      headQuery: TQuery | undefined,
      headFilters: SessionListFilters | undefined
    ) => void;
  },
  locale: Locale = getLocale()
): {
  failed: TogetherRetryableFailure[];
  denied: TogetherDeniedFailure[];
  unavailableSpecKeys: ReadonlySet<string>;
} {
  const {
    sources,
    querySpecs,
    slots,
    queries,
    scope,
    enabled,
    includeSourceFailures,
    hasLabelConstraints,
    failedSpecs,
    onRetrySpec,
  } = options;
  if (!enabled) {
    if (!hasLabelConstraints || scope === null) {
      return { failed: [], denied: [], unavailableSpecKeys: new Set<string>() };
    }
    // Preserve recorded per-spec unavailability while a section is folded so collapsing
    // never counts a failed or denied profile again before an authoritative page-1 recovery.
    const unavailable = new Set<string>();
    for (const spec of querySpecs) {
      const entry = failedSpecs[spec.specKey];
      if (
        !spec.emptyRemoteMatch &&
        entry &&
        (spec.source.read === "ok" || (spec.source.read === "offline" && entry.kind === "denied"))
      ) {
        unavailable.add(spec.specKey);
      }
    }
    return { failed: [], denied: [], unavailableSpecKeys: unavailable };
  }

  if (!hasLabelConstraints) {
    const failed: TogetherRetryableFailure[] = [];
    const denied: TogetherDeniedFailure[] = [];
    const unavailable = new Set<string>();
    for (const source of sources) {
      if (source.read === "denied" || failedSpecs[source.key]?.kind === "denied") {
        unavailable.add(source.key);
        denied.push({ id: source.key, specKey: source.key, name: source.name });
        continue;
      }
      const failedPages: TQuery[] = [];
      if (source.read === "ok" && scope !== null) {
        for (let index = 0; index < slots.length; index++) {
          const slot = slots[index]!;
          const query = queries[index];
          if (slot.source.key !== source.key || slot.emptyRemoteMatch) continue;
          if (query && isFailedTogetherLabelSlot(slot.filters, query, locale))
            failedPages.push(query);
        }
      }
      if (failedPages.length === 0 && (!includeSourceFailures || source.read !== "failed")) {
        continue;
      }
      unavailable.add(source.key);
      failed.push({
        id: source.key,
        specKey: source.key,
        name: source.name,
        retry:
          failedPages.length > 0
            ? () => {
                for (const page of failedPages) void page.refetch();
              }
            : source.retry,
      });
    }
    return { failed, denied, unavailableSpecKeys: unavailable };
  }

  const specCountBySource = new Map<string, number>();
  for (const spec of querySpecs) {
    specCountBySource.set(spec.source.key, (specCountBySource.get(spec.source.key) ?? 0) + 1);
  }
  const headBySpec = new Map<string, { query: TQuery; filters: SessionListFilters }>();
  for (let index = 0; index < slots.length; index++) {
    const slot = slots[index]!;
    if (slot.cursor === undefined && queries[index]) {
      headBySpec.set(slot.specKey, { query: queries[index]!, filters: slot.filters });
    }
  }

  const failed: TogetherRetryableFailure[] = [];
  const denied: TogetherDeniedFailure[] = [];
  const unavailable = new Set<string>();

  for (const source of sources) {
    if (includeSourceFailures && source.read === "denied") {
      unavailable.add(source.key);
      denied.push({ id: source.key, specKey: source.key, name: source.name });
      continue;
    }
    if (includeSourceFailures && source.read === "failed") {
      unavailable.add(source.key);
      failed.push({
        id: source.key,
        specKey: source.key,
        name: source.name,
        retry: source.retry,
      });
      continue;
    }
    if ((source.read !== "ok" && source.read !== "offline") || scope === null) continue;
    const multiProfile = (specCountBySource.get(source.key) ?? 0) > 1;
    for (const spec of querySpecs) {
      if (spec.source.key !== source.key || spec.emptyRemoteMatch) continue;
      const entry = failedSpecs[spec.specKey];
      if (!entry) continue;
      if (source.read === "offline" && entry.kind !== "denied") continue;
      unavailable.add(spec.specKey);
      const name =
        multiProfile && spec.profileId ? `${source.name} · ${spec.profileId}` : source.name;
      if (entry.kind === "denied") {
        denied.push({ id: spec.specKey, specKey: spec.specKey, name });
        continue;
      }
      const head = headBySpec.get(spec.specKey);
      failed.push({
        id: spec.specKey,
        specKey: spec.specKey,
        name,
        retry: () => onRetrySpec(spec.specKey, head?.query, head?.filters),
      });
    }
  }

  return { failed, denied, unavailableSpecKeys: unavailable };
}
