import { type Locale, getLocale } from "@compozy/i18n";
import { hashKey } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import type { LabeledCatalogGateStore } from "./session-labeled-catalog-gate";
import { isLabeledCatalogDeniedError } from "./session-labeled-catalog-gate";
import { scopedCatalogFilters } from "./session-catalog-helpers";
import type { SessionLabelSourcesModel } from "../hooks/use-session-label-sources";
import type { MultiProfileLabelSourceIssue } from "../hooks/use-session-list-multi-profile-labels";
import type { SessionListViewModel } from "../hooks/use-session-list-view";
import { isValidSourceGroupedBuckets } from "./session-catalog-label-contract";
import { sessionCatalogOptions } from "./session-catalog-options";
import type { LabeledHeadAcceptanceTarget } from "./session-labeled-head-denial";
import {
  buildSharedLabelFacets,
  findFacetByGroupRef,
  sourceCatalogKey,
  type SharedLabelFacet,
} from "./session-labels-model";
import { compileLabelReadForSource } from "./session-labels-query-model";
import { stripLabelQueryParams } from "./session-labels-target-query";
import type { SessionLabelRef, SessionLabelSourceCatalog } from "./session-labels-types";
import { sessionLabelFoldKey } from "./session-labels-view-state";
import { sessionListSortParam } from "./session-list-preferences";
import type { SessionCatalogPageResponse, SessionListFilters } from "../types";

export function sessionListLabelFold(
  view: Pick<SessionListViewModel, "labelView" | "foldAll">,
  groupRef: SessionLabelRef,
  bucketId: string | null
) {
  const foldKey = sessionLabelFoldKey("list", groupRef, bucketId);
  const collapsed = view.labelView?.folds[foldKey] ?? view.foldAll === "collapsed";
  return { foldKey, collapsed };
}

export interface SingleProfileHeadEvaluationInput {
  view: SessionListViewModel;
  computerId: ComputerId;
  profileId: string;
  sourceCatalog: SessionLabelSourceCatalog | undefined;
  sourceGroupId: string | null;
  missingAxis: boolean;
  isOffline: boolean;
  sourceHealthy: boolean;
  needsBucketHead: boolean;
  bucketHeadDecision: string;
  headScoped: SessionListFilters;
  bucketHead: {
    data: SessionCatalogPageResponse | undefined;
    isLoading: boolean;
    isError: boolean;
    error: unknown;
  };
}

export function evaluateSingleProfileHeadState(
  input: SingleProfileHeadEvaluationInput,
  locale: Locale = getLocale()
) {
  const {
    view,
    computerId,
    profileId,
    sourceCatalog,
    sourceGroupId,
    missingAxis,
    isOffline,
    sourceHealthy,
    needsBucketHead,
    bucketHeadDecision,
    headScoped,
    bucketHead,
  } = input;

  // `#827`: strictly consume ONE head response (`view.catalog` OR `bucketHead`), never combining
  // fields across a disabled `bucketHead` cache entry and `view.catalog`.
  const serverBuckets = view.labelCompiled?.impossible
    ? []
    : view.catalog !== undefined
      ? view.catalog.labelBuckets
      : bucketHead.data?.label_buckets;
  const missingAxisTotal = view.labelCompiled?.impossible
    ? 0
    : view.catalog !== undefined
      ? view.catalog.total
      : (bucketHead.data?.page.total ?? undefined);
  const headActive = view.catalog !== undefined || needsBucketHead;
  const headInvalidBuckets =
    !view.labelCompiled?.impossible &&
    headActive &&
    !missingAxis &&
    Boolean(sourceCatalog) &&
    !isValidSourceGroupedBuckets(serverBuckets, sourceCatalog!, sourceGroupId, locale);
  const headInvalidMissingTotal =
    !view.labelCompiled?.impossible &&
    headActive &&
    missingAxis &&
    (typeof missingAxisTotal !== "number" ||
      !Number.isSafeInteger(missingAxisTotal) ||
      missingAxisTotal < 0);
  const headValidOnline =
    !isOffline &&
    sourceHealthy &&
    !headInvalidBuckets &&
    !headInvalidMissingTotal &&
    (view.catalog
      ? !view.catalog.loading && !view.catalog.denied && !view.catalog.failed
      : needsBucketHead &&
        !bucketHead.isLoading &&
        !bucketHead.isError &&
        Boolean(bucketHead.data));

  const acceptedHeads: LabeledHeadAcceptanceTarget[] = [];
  if (headValidOnline) {
    if (view.catalog?.headAcceptanceTarget) {
      acceptedHeads.push(view.catalog.headAcceptanceTarget);
    } else if (needsBucketHead && bucketHeadDecision === "validate_candidate") {
      acceptedHeads.push({ computerId, profileId, filters: headScoped });
    }
  }

  const headLoading = view.catalog
    ? view.catalog.loading &&
      (missingAxis ? view.catalog.total === undefined : view.catalog.labelBuckets === undefined)
    : needsBucketHead && bucketHead.isLoading;

  const headDenied = view.catalog
    ? Boolean(view.catalog.denied)
    : needsBucketHead &&
      (bucketHeadDecision === "denied" ||
        (bucketHead.isError &&
          (bucketHeadDecision === "validate_candidate" ||
            isLabeledCatalogDeniedError(bucketHead.error))));

  const headCandidateRejected =
    (headInvalidBuckets || headInvalidMissingTotal) &&
    (Boolean(view.catalog?.headAcceptanceTarget) ||
      (needsBucketHead && bucketHeadDecision !== "ok"));

  const headFailed =
    (view.catalog ? view.catalog.failed : needsBucketHead && bucketHead.isError) ||
    headInvalidBuckets ||
    headInvalidMissingTotal;

  return {
    serverBuckets,
    missingAxisTotal,
    acceptedHeads,
    headLoading,
    headDenied,
    headCandidateRejected,
    headFailed,
  };
}

export function resolveSingleProfileHeadPlan({
  view,
  dataScope,
  effectiveLens,
  computerId,
  profileId,
  sourceCatalog,
  sourceGroupId,
  sectionSort,
  gateStore,
}: {
  view: SessionListViewModel;
  dataScope: DataScope | null;
  effectiveLens: ProfileScopeParams;
  computerId: ComputerId;
  profileId: string;
  sourceCatalog: SessionLabelSourceCatalog | undefined;
  sourceGroupId: string | null;
  sectionSort: SessionListFilters["sort"];
  gateStore: LabeledCatalogGateStore | null;
}) {
  const { label_bucket: _ignoredBucket, ...headBaseFilters } = view.groupFilters;
  const { scoped: headScoped, emptyRemoteMatch: headEmptyRemote } = scopedCatalogFilters(
    dataScope,
    {
      ...headBaseFilters,
      sort: sectionSort,
      ...(sourceGroupId ? { label_group_by: sourceGroupId } : { skip_total: false }),
      label_view: "threads",
      limit: 1,
    },
    effectiveLens,
    computerId,
    view.matchedWorkspaceIds
  );
  const isOffline = sourceCatalog?.status === "offline";
  const sourceHealthy = sourceCatalog?.status === "ok";
  const needsBucketHead =
    !isOffline &&
    view.catalog === undefined &&
    sourceHealthy &&
    !view.labelCompiled?.blockedByCatalog &&
    !view.labelCompiled?.impossible &&
    dataScope !== null &&
    !headEmptyRemote;
  const bucketHeadDecision = needsBucketHead
    ? (gateStore?.evaluateHeadRead(headScoped, computerId, profileId) ?? "ok")
    : "ok";
  return {
    headScoped,
    isOffline,
    sourceHealthy,
    needsBucketHead,
    bucketHeadDecision,
  };
}

export function resolveConsumedOfflineHeadHash(
  view: SessionListViewModel,
  headScoped: SessionListFilters,
  computerId: ComputerId
) {
  if (view.catalog === undefined) return undefined;
  return (
    view.catalog.headQueryHash ?? hashKey(sessionCatalogOptions(headScoped, computerId).queryKey)
  );
}

export function resolveLabelSectionsProfileMode({
  view,
  profileParams,
  catalogs,
  groupRef,
}: {
  view: SessionListViewModel;
  profileParams: ProfileScopeParams;
  catalogs: readonly SessionLabelSourceCatalog[];
  groupRef: SessionLabelRef;
}) {
  const explicitProfile =
    !view.aggregate && "profile" in profileParams && profileParams.profile
      ? profileParams.profile
      : undefined;
  const singleProfileId =
    explicitProfile ?? (catalogs.length === 1 ? catalogs[0]!.profileId : undefined);
  const isMultiProfile = explicitProfile === undefined && catalogs.length > 1;
  return {
    isMultiProfile,
    resolvedProfileId: singleProfileId ?? groupRef.profileId ?? "default",
  };
}

export interface MultiProfileHeadSpec {
  sk: string;
  src: SessionLabelSourceCatalog;
  sourceGroupId: string | null;
  missingGroupingAxis: boolean;
  filters: SessionListFilters;
}

export function resolveMultiProfileComputerFacet(
  catalogs: readonly SessionLabelSourceCatalog[],
  groupRef: SessionLabelRef,
  facet: SharedLabelFacet | undefined
) {
  const computerFacets = buildSharedLabelFacets(catalogs);
  return (
    findFacetByGroupRef(computerFacets, groupRef) ??
    (facet?.group && !facet.ambiguousOnComputer
      ? computerFacets.find(
          f =>
            !f.ambiguousOnComputer &&
            f.group?.name_key === facet.group?.name_key &&
            f.group?.mode === facet.group?.mode
        )
      : undefined)
  );
}

export function buildMultiProfileHeadSpecForSource({
  src,
  view,
  labelSources,
  dataScope,
  computerId,
  stripped,
  fallbackSort,
}: {
  src: SessionLabelSourceCatalog;
  view: SessionListViewModel;
  labelSources: SessionLabelSourcesModel;
  dataScope: DataScope | null;
  computerId: ComputerId;
  stripped: SessionListFilters;
  fallbackSort: SessionListFilters["sort"];
}): MultiProfileHeadSpec | null {
  if (!view.labelView) return null;
  const compiled = compileLabelReadForSource({
    view: { ...view.labelView, columnGroup: null },
    facets: labelSources.facets,
    source: src,
    mode: "list",
    useCommonSortOrder: false,
    isPinnedQuery: false,
  });
  if (compiled.impossible || compiled.blockedByCatalog) return null;
  const { scoped, emptyRemoteMatch } = scopedCatalogFilters(
    dataScope,
    {
      ...stripped,
      ...compiled.params,
      sort: compiled.params.label_sort_group ? "label" : fallbackSort,
      label_view: "threads",
      limit: 1,
      skip_total: false,
    },
    { profile: src.profileId },
    computerId,
    view.matchedWorkspaceIds
  );
  if (emptyRemoteMatch || dataScope === null) return null;
  return {
    sk: sourceCatalogKey(computerId, src.profileId),
    src,
    sourceGroupId: compiled.sourceGroupId,
    missingGroupingAxis: compiled.missingGroupingAxis,
    filters: scoped,
  };
}

export function collectMultiProfileHeadInputs({
  catalogs,
  isOffline,
  view,
  labelSources,
  dataScope,
  computerId,
}: {
  catalogs: readonly SessionLabelSourceCatalog[];
  isOffline: boolean;
  view: SessionListViewModel;
  labelSources: SessionLabelSourcesModel;
  dataScope: DataScope | null;
  computerId: ComputerId;
}) {
  const stripped = stripLabelQueryParams(view.groupFilters);
  const fallbackSort = sessionListSortParam(view.sort, {
    singlePair: false,
    shelved: view.shelf !== "active",
  });
  const buildSpec = (src: SessionLabelSourceCatalog) =>
    buildMultiProfileHeadSpecForSource({
      src,
      view,
      labelSources,
      dataScope,
      computerId,
      stripped,
      fallbackSort,
    });
  const headSpecs = isOffline
    ? []
    : catalogs.flatMap(src => {
        if (src.status !== "ok") return [];
        const spec = buildSpec(src);
        return spec ? [spec] : [];
      });
  return { buildSpec, headSpecs };
}

export function collectOfflineDeniedMultiProfiles({
  catalogs,
  buildSpec,
  gateStore,
  computerId,
}: {
  catalogs: readonly SessionLabelSourceCatalog[];
  buildSpec: (src: SessionLabelSourceCatalog) => MultiProfileHeadSpec | null;
  gateStore: LabeledCatalogGateStore | null;
  computerId: ComputerId;
}) {
  const offlineDeniedProfiles: MultiProfileLabelSourceIssue[] = [];
  const offlineDeniedKeys = new Set<string>();
  for (const src of catalogs) {
    const spec = buildSpec(src);
    const denied = spec
      ? Boolean(gateStore?.isHeadQueryDenied(spec.filters, computerId, src.profileId))
      : Boolean(gateStore?.isHeadDenied(computerId, src.profileId));
    if (denied) {
      const sk = sourceCatalogKey(computerId, src.profileId);
      offlineDeniedKeys.add(sk);
      offlineDeniedProfiles.push({ id: src.profileId, specKey: sk, name: src.profileName });
    }
  }
  return { offlineDeniedProfiles, offlineDeniedKeys };
}
