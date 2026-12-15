import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

import type { ComputerSessionsSource } from "../hooks/use-computer-sessions-sources";
import type { SessionListFilters } from "../types";
import { sessionCatalogScopedFilters } from "./session-catalog-scope";
import {
  formatSharedChoiceTitle,
  sourceCatalogKey,
  type SharedLabelFacet,
} from "./session-labels-model";
import type { SessionLabelBucket } from "./session-labels-types";
import { computerReadFilters } from "./session-list-filter";
import {
  sumTogetherLabelBuckets,
  type TogetherLabelBucketSummary,
} from "./session-list-together-labels";

export interface TogetherLabelHeadSourceInput {
  computerId: ComputerId;
  computerName: string;
  profileId: string;
  profileName: string;
  hasGroup: boolean;
  buckets?: readonly SessionLabelBucket[];
  missingAxisTotal?: number;
}

export interface TogetherLabelSectionBucket extends TogetherLabelBucketSummary {
  /** Stable DOM testid suffix (`"none"` for missing, else anchor/source-qualified ID). */
  sectionTestId: string;
  /** Fold key bucket identifier passed to `sessionLabelFoldKey`. */
  foldBucketId: string | null;
  /** True for the final `No {group}` missing-value bucket. */
  isMissing: boolean;
  /** Optional source qualifier shown for archived or ambiguous single-source buckets. */
  sourceQualification?: string;
  /** Count of cached offline rows matching this bucket (never added to live `total`). */
  offlineMatchCount: number;
}

/** Strips single-source label query params before compiling per-(computer, profile) Together reads. */
export function stripSingleSourceLabelParams(filters: SessionListFilters): SessionListFilters {
  const rest = { ...filters };
  delete rest.label;
  delete rest.exclude_label;
  delete rest.unlabeled;
  delete rest.without_label_group;
  delete rest.label_sort_group;
  delete rest.label_sort_order;
  delete rest.label_catalog_revision;
  delete rest.label_view;
  delete rest.label_group_by;
  delete rest.label_bucket;
  return rest;
}

/**
 * Computes workspace + profile scoped base filters for one `(computer, profile)` Together label read.
 * Never sets `all_profiles: true` because scoped label queries reject aggregate profile reads
 * (`internal/store/session_label_query.go:33`), and respects `matchedWorkspaceIds` on project scope
 * so unmatched remote projects contribute zero without broadening (`_spec.md:220`).
 */
export function togetherLabelScopedFilters(
  source: ComputerSessionsSource,
  scope: DataScope | null,
  baseFilters: SessionListFilters,
  profileId: string
): { filters: SessionListFilters; emptyRemoteMatch: boolean } {
  if (!source.isLocal) {
    const remoteFilters = computerReadFilters(baseFilters, false);
    if (scope?.kind === "project") {
      const matched = source.matchedWorkspaceIds ?? [];
      if (matched.length === 0) {
        return {
          filters: {
            ...remoteFilters,
            all_workspaces: true,
            all_profiles: undefined,
            profile: profileId,
          },
          emptyRemoteMatch: true,
        };
      }
      return {
        filters: {
          ...remoteFilters,
          all_workspaces: true,
          workspace_ids: [...matched],
          all_profiles: undefined,
          profile: profileId,
        },
        emptyRemoteMatch: false,
      };
    }
    return {
      filters: {
        ...sessionCatalogScopedFilters(
          scope?.kind === "user" ? scope : { kind: "all" },
          remoteFilters,
          { profile: profileId }
        ),
        all_profiles: undefined,
        profile: profileId,
      },
      emptyRemoteMatch: false,
    };
  }
  return {
    filters: {
      ...sessionCatalogScopedFilters(scope, baseFilters, { profile: profileId }),
      all_profiles: undefined,
      profile: profileId,
    },
    emptyRemoteMatch: false,
  };
}

/**
 * Resolves the visible Together List label sections from per-(computer, profile) head bucket reads:
 * - Uses `sumTogetherLabelBuckets` for shared active values & missing-axis summation.
 * - Preserves used archived buckets returned by server `label_buckets` in source order before
 *   the final `No {group}` section (`_spec.md:223`).
 * - Hides empty List sections (`total === 0` and no cached offline matches, `_uiux.md` §E).
 * - Never inflates live `total` with cached offline matches (`_spec.md:225`).
 */
export function resolveTogetherLabelBuckets(options: {
  facet: SharedLabelFacet | undefined;
  fallbackGroupName?: string;
  sources: readonly TogetherLabelHeadSourceInput[];
  eligibleSourceKeys?: ReadonlySet<string>;
  offlineBucketCounts?: ReadonlyMap<string, number>;
  multiSource: boolean;
}): TogetherLabelSectionBucket[] {
  const {
    facet,
    fallbackGroupName,
    sources,
    eligibleSourceKeys,
    offlineBucketCounts,
    multiSource,
  } = options;

  function filterEligibleSources(
    sourceMap: ReadonlyMap<string, string | null>
  ): Map<string, string | null> {
    if (!eligibleSourceKeys) return new Map(sourceMap);
    const filtered = new Map<string, string | null>();
    for (const [sk, labelId] of sourceMap) {
      if (eligibleSourceKeys.has(sk)) filtered.set(sk, labelId);
    }
    return filtered;
  }

  if (!facet || !facet.group) {
    const missingTotal = sources.reduce(
      (sum, src) => sum + (src.hasGroup ? 0 : (src.missingAxisTotal ?? 0)),
      0
    );
    const offlineCount = offlineBucketCounts?.get("none") ?? 0;
    if (missingTotal === 0 && offlineCount === 0) return [];
    const labelIdBySource = new Map<string, string | null>();
    for (const src of sources) {
      const sk = sourceCatalogKey(src.computerId, src.profileId);
      if (!eligibleSourceKeys || eligibleSourceKeys.has(sk)) {
        labelIdBySource.set(sk, null);
      }
    }
    if (eligibleSourceKeys) {
      for (const sk of eligibleSourceKeys) {
        if (!labelIdBySource.has(sk)) labelIdBySource.set(sk, null);
      }
    }
    return [
      {
        key: "none",
        labelIdBySource,
        name: `No ${fallbackGroupName ?? "label"}`,
        color: null,
        archived: false,
        total: missingTotal,
        sectionTestId: "none",
        foldBucketId: null,
        isMissing: true,
        offlineMatchCount: offlineCount,
      },
    ];
  }

  const summed = sumTogetherLabelBuckets({ facet, sources });
  const choiceByKey = new Map(
    facet.options.map(choice => [
      `${choice.anchor.computerId}:${choice.anchor.profileId}:${choice.anchor.id}`,
      choice,
    ])
  );
  const seenSourceLabelIds = new Set<string>();
  const usedTestIds = new Set<string>();

  function allocateTestId(preferred: string, fallback: string): string {
    if (!usedTestIds.has(preferred)) {
      usedTestIds.add(preferred);
      return preferred;
    }
    usedTestIds.add(fallback);
    return fallback;
  }

  const activeAndKnown: TogetherLabelSectionBucket[] = [];
  let missingEntry: TogetherLabelBucketSummary | null = null;

  for (const bucket of summed) {
    if (bucket.key === "none") {
      missingEntry = bucket;
      continue;
    }
    for (const [sk, labelId] of bucket.labelIdBySource) {
      if (labelId) seenSourceLabelIds.add(`${sk}\u0000${labelId}`);
    }
    const offlineCount = offlineBucketCounts?.get(bucket.key) ?? 0;
    if (bucket.total === 0 && offlineCount === 0) continue;

    const choice = choiceByKey.get(bucket.key);
    const preferredTestId = choice?.anchor.id ?? bucket.key;
    const sectionTestId = allocateTestId(preferredTestId, bucket.key);
    const firstSource = choice ? [...choice.bySource.values()][0] : undefined;
    const sourceQualification =
      choice?.ambiguous && firstSource
        ? `${firstSource.computerName} · ${firstSource.profileName}`
        : choice?.archived && firstSource && multiSource
          ? firstSource.computerName
          : undefined;

    activeAndKnown.push({
      ...bucket,
      labelIdBySource: filterEligibleSources(bucket.labelIdBySource),
      name: choice ? choice.label.name : bucket.name,
      sectionTestId,
      foldBucketId: bucket.key,
      isMissing: false,
      sourceQualification,
      offlineMatchCount: offlineCount,
    });
  }

  // Append server-reported used archived buckets not already covered by active catalog `facet.options`.
  const archivedExtras: TogetherLabelSectionBucket[] = [];
  for (const src of sources) {
    if (!src.hasGroup) continue;
    const sk = sourceCatalogKey(src.computerId, src.profileId);
    const cid = normalizeComputerId(src.computerId);
    const archivedFromSource = (src.buckets ?? [])
      .filter(
        bucket =>
          bucket.label_id !== null &&
          bucket.archived_label !== undefined &&
          bucket.total > 0 &&
          !seenSourceLabelIds.has(`${sk}\u0000${bucket.label_id}`)
      )
      .sort(
        (left, right) =>
          (left.archived_label?.position ?? Number.MAX_SAFE_INTEGER) -
            (right.archived_label?.position ?? Number.MAX_SAFE_INTEGER) ||
          (left.label_id ?? "").localeCompare(right.label_id ?? "")
      );

    for (const bucket of archivedFromSource) {
      const labelId = bucket.label_id!;
      const archivedLabel = bucket.archived_label!;
      seenSourceLabelIds.add(`${sk}\u0000${labelId}`);
      const key = `${cid}:${src.profileId}:${labelId}`;
      const offlineCount = offlineBucketCounts?.get(key) ?? 0;
      const sectionTestId = allocateTestId(labelId, `${cid}-${labelId}`);
      archivedExtras.push({
        key,
        labelIdBySource: filterEligibleSources(new Map([[sk, labelId]])),
        name: archivedLabel.name,
        color: archivedLabel.color,
        archived: true,
        total: bucket.total,
        sectionTestId,
        foldBucketId: key,
        isMissing: false,
        sourceQualification: multiSource ? src.computerName : undefined,
        offlineMatchCount: offlineCount,
      });
    }
  }

  const result = [...activeAndKnown, ...archivedExtras];

  if (missingEntry) {
    const offlineCount = offlineBucketCounts?.get("none") ?? 0;
    if (missingEntry.total > 0 || offlineCount > 0) {
      const missingSources = filterEligibleSources(missingEntry.labelIdBySource);
      if (eligibleSourceKeys) {
        for (const sk of eligibleSourceKeys) {
          if (!missingSources.has(sk)) missingSources.set(sk, null);
        }
      }
      result.push({
        ...missingEntry,
        labelIdBySource: missingSources,
        sectionTestId: "none",
        foldBucketId: null,
        isMissing: true,
        offlineMatchCount: offlineCount,
      });
    }
  }

  return result;
}

/** Accessible label for a Together label section header, naming source when unique or archived. */
export function formatTogetherBucketAriaLabel(
  bucket: TogetherLabelSectionBucket,
  facet: SharedLabelFacet | undefined,
  multiSource: boolean
): string {
  if (bucket.isMissing) return `${bucket.name}, ${bucket.total}`;
  const choice = facet?.options.find(
    option =>
      `${option.anchor.computerId}:${option.anchor.profileId}:${option.anchor.id}` === bucket.key
  );
  if (choice) {
    return `${formatSharedChoiceTitle(choice, multiSource)}, ${bucket.total}`;
  }
  const parts = [bucket.name];
  if (bucket.archived) parts.push("Archived");
  if (bucket.sourceQualification) parts.push(bucket.sourceQualification);
  return `${parts.join(" · ")}, ${bucket.total}`;
}
