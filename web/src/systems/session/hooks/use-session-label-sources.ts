import { useCallback, useMemo } from "react";
import { useQueries } from "@tanstack/react-query";
import { useSelector } from "@xstate/store-react";

import { useWorktreeScopeId } from "@/hooks/use-window-scope";
import { LOCAL_COMPUTER_ID, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import { useProfileReadScope, useProfiles } from "@/systems/profiles";

import {
  isSessionLabelUnsupportedError,
  SessionLabelApiError,
} from "../adapters/session-labels-api";
import {
  buildSharedLabelFacets,
  findFacetByGroupRef,
  sourceCatalogKey,
  type SharedLabelFacet,
} from "../lib/session-labels-model";
import {
  sessionLabelCatalogOptions,
  sessionVerifiedArchivedLabelsOptions,
} from "../lib/session-labels-query-options";
import type {
  SessionLabelRef,
  SessionLabelSourceCatalog,
  SessionLabelViewState,
} from "../lib/session-labels-types";
import {
  DEFAULT_SESSION_LABEL_VIEW_STATE,
  hasActiveLabelFilters,
  sessionLabelViewKey,
} from "../lib/session-labels-view-state";
import type { ComputerSessionsSource } from "./use-computer-sessions-sources";
import { resolveSessionSidebarScope, sessionSidebarStore } from "./use-session-sidebar-state";

export interface LabelCatalogSourcePlan {
  computerId: ComputerId;
  computerName: string;
  profileId: string;
  profileName: string;
  offline: boolean;
  forbidden?: boolean;
  canManage: boolean;
}

/**
 * Per-window `labelViews` state hook (`_spec.md` §Web state and live updates).
 * Keyed by `(computerScope, profileLens)` so single-computer and All computers keep distinct
 * views while switching Separate ↔ Together preserves the exact same filters.
 */
export function useSessionLabelViewState(computerScope: string, profileLens: string) {
  const scopeId = useWorktreeScopeId();
  const viewKey = sessionLabelViewKey(computerScope, profileLens);
  const view = useSelector(sessionSidebarStore, snapshot => {
    const scope = resolveSessionSidebarScope(snapshot.context.byScope, scopeId);
    return scope.labelViews[viewKey] ?? DEFAULT_SESSION_LABEL_VIEW_STATE;
  });

  const setView = useCallback(
    (next: SessionLabelViewState) => {
      sessionSidebarStore.trigger.labelViewChanged({ scopeId, viewKey, view: next });
    },
    [scopeId, viewKey]
  );

  const updateView = useCallback(
    (updater: (current: SessionLabelViewState) => SessionLabelViewState) => {
      const current =
        resolveSessionSidebarScope(sessionSidebarStore.getSnapshot().context.byScope, scopeId)
          .labelViews[viewKey] ?? DEFAULT_SESSION_LABEL_VIEW_STATE;
      sessionSidebarStore.trigger.labelViewChanged({
        scopeId,
        viewKey,
        view: updater(current),
      });
    },
    [scopeId, viewKey]
  );

  const toggleFold = useCallback(
    (foldKey: string, defaultCollapsed?: boolean) => {
      sessionSidebarStore.trigger.labelFoldToggled({
        scopeId,
        viewKey,
        foldKey,
        defaultCollapsed,
      });
    },
    [scopeId, viewKey]
  );

  const clearFilters = useCallback(() => {
    updateView(current => ({
      ...current,
      include: [],
      exclude: [],
      withoutGroups: [],
      unlabeled: false,
    }));
  }, [updateView]);

  return {
    viewKey,
    view,
    hasFilters: hasActiveLabelFilters(view),
    setView,
    updateView,
    toggleFold,
    clearFilters,
  };
}

export interface UseSessionLabelSourcesOptions {
  /** Multi-computer sources from `useComputerSessionsSources`, or null when single local computer. */
  multiSources?: readonly ComputerSessionsSource[] | null;
  enabled?: boolean;
  /**
   * Whether to load complete revision-verified archived catalogs for eligible sources.
   * Defaults to `true` so both Create and move (`#82`) and historical archived filters (`#102`)
   * resolve against verified owner catalogs; pass `false` to opt out in specialized callers.
   */
  includeArchived?: boolean;
}

export interface SessionLabelSourcesModel {
  sources: readonly SessionLabelSourceCatalog[];
  facets: readonly SharedLabelFacet[];
  bySourceKey: ReadonlyMap<string, SessionLabelSourceCatalog>;
  isLoading: boolean;
  hasAnySupportedSource: boolean;
  /** True when every eligible source confirmed it does not expose Session Labels routes. */
  allUnsupported: boolean;
  /** Retries the catalog read for one exact `sourceCatalogKey(computerId, profileId)` owner (`#112`). Always populated by `useSessionLabelSources`. */
  retrySource?: (sourceKey: string) => void;
  /** Checks whether a persisted group ref was confirmed deleted or turned into Multiple when Single is required. */
  confirmedGroupInvalidation: (
    ref: SessionLabelRef | null,
    requireSingle: boolean
  ) => { invalid: boolean; reason?: string };
}

/**
 * Loads active label catalogs for every eligible `(computer, profile)` source in the current scope
 * (`_spec.md` §Combined reads #1–2) and derives shared ADR-002 facets.
 */
export function useSessionLabelSources({
  multiSources = null,
  enabled = true,
  includeArchived,
}: UseSessionLabelSourcesOptions = {}): SessionLabelSourcesModel {
  const profileScope = useProfileReadScope();
  const { data: localProfiles = [] } = useProfiles();

  const plans = useMemo<LabelCatalogSourcePlan[]>(() => {
    if (multiSources && multiSources.length > 0) {
      const list: LabelCatalogSourcePlan[] = [];
      for (const source of multiSources) {
        if (source.isLocal) {
          if (profileScope.aggregate) {
            const activeLocal = localProfiles.filter(p => !p.archived_at);
            if (activeLocal.length > 0) {
              for (const profile of activeLocal) {
                list.push({
                  computerId: LOCAL_COMPUTER_ID,
                  computerName: source.name,
                  profileId: profile.name,
                  profileName: profile.name,
                  offline: false,
                  canManage: true,
                });
              }
            } else {
              list.push({
                computerId: LOCAL_COMPUTER_ID,
                computerName: source.name,
                profileId: profileScope.destination || "default",
                profileName: profileScope.destination || "default",
                offline: false,
                canManage: true,
              });
            }
          } else {
            const prof = profileScope.scopeLabel || profileScope.destination || "default";
            list.push({
              computerId: LOCAL_COMPUTER_ID,
              computerName: source.name,
              profileId: prof,
              profileName: prof,
              offline: false,
              canManage: true,
            });
          }
          continue;
        }
        const remoteForbidden = source.read === "ok" && !source.canOperate;
        const remoteProfiles = (source.profiles ?? []).filter(p => !p.archived);
        if (remoteProfiles.length > 0) {
          for (const profile of remoteProfiles) {
            list.push({
              computerId: source.key,
              computerName: source.name,
              profileId: profile.name,
              profileName: profile.name,
              offline: source.read === "offline",
              forbidden: remoteForbidden,
              canManage: source.canOperate && source.read === "ok",
            });
          }
        } else if (source.read === "ok" || source.read === "offline") {
          list.push({
            computerId: source.key,
            computerName: source.name,
            profileId: "",
            profileName: "default",
            offline: source.read === "offline",
            forbidden: remoteForbidden,
            canManage: source.canOperate && source.read === "ok",
          });
        }
      }
      return list;
    }

    // Single local computer path.
    if (profileScope.aggregate) {
      const activeLocal = localProfiles.filter(p => !p.archived_at);
      if (activeLocal.length > 0) {
        return activeLocal.map(profile => ({
          computerId: LOCAL_COMPUTER_ID,
          computerName: "This computer",
          profileId: profile.name,
          profileName: profile.name,
          offline: false,
          canManage: true,
        }));
      }
    }
    const active = profileScope.scopeLabel || profileScope.destination || "default";
    return [
      {
        computerId: LOCAL_COMPUTER_ID,
        computerName: "This computer",
        profileId: active,
        profileName: active,
        offline: false,
        canManage: true,
      },
    ];
  }, [localProfiles, multiSources, profileScope]);

  const queries = useQueries({
    queries: plans.map(plan => ({
      ...sessionLabelCatalogOptions(plan.profileId || undefined, plan.computerId),
      enabled: enabled && !plan.offline && !plan.forbidden,
    })),
  });

  const shouldVerifyArchived = includeArchived ?? true;
  const archivedQueries = useQueries({
    queries: plans.map((plan, index) => {
      const activeQuery = queries[index];
      const activeData = activeQuery?.data;
      const activeRevision = activeData?.revision ?? "";
      return {
        ...sessionVerifiedArchivedLabelsOptions(
          plan.profileId || undefined,
          plan.computerId,
          activeRevision
        ),
        enabled:
          enabled &&
          shouldVerifyArchived &&
          !plan.offline &&
          !plan.forbidden &&
          !activeQuery?.error &&
          Boolean(activeData && activeRevision),
      };
    }),
  });

  const sources = useMemo<SessionLabelSourceCatalog[]>(() => {
    return plans.map((plan, index) => {
      const query = queries[index];
      const archivedQuery = archivedQueries[index];
      const data = query?.data;
      if (plan.forbidden) {
        return {
          computerId: plan.computerId,
          computerName: plan.computerName,
          profileId: plan.profileId,
          profileName: plan.profileName,
          revision: "",
          groups: [],
          labels: [],
          archivedLabels: undefined,
          archivedLabelsRevision: undefined,
          archivedLabelsStatus: "idle",
          status: "forbidden",
          canManage: false,
        };
      }
      if (plan.offline) {
        return {
          computerId: plan.computerId,
          computerName: plan.computerName,
          profileId: plan.profileId,
          profileName: plan.profileName,
          revision: data?.revision ?? "",
          groups: data?.groups ?? [],
          labels: data?.labels ?? [],
          archivedLabels: undefined,
          archivedLabelsRevision: undefined,
          archivedLabelsStatus: "idle",
          status: "offline",
          canManage: false,
        };
      }
      if (query?.error) {
        const unsupported = isSessionLabelUnsupportedError(query.error);
        const forbidden =
          query.error instanceof SessionLabelApiError &&
          (query.error.status === 403 || query.error.labelCode === "session_label_forbidden");
        return {
          computerId: plan.computerId,
          computerName: plan.computerName,
          profileId: plan.profileId,
          profileName: plan.profileName,
          revision: forbidden ? "" : (data?.revision ?? ""),
          groups: forbidden ? [] : (data?.groups ?? []),
          labels: forbidden ? [] : (data?.labels ?? []),
          archivedLabels: undefined,
          archivedLabelsRevision: undefined,
          archivedLabelsStatus: "idle",
          status: unsupported ? "unsupported" : forbidden ? "forbidden" : "error",
          error: query.error instanceof Error ? query.error.message : "Failed to load labels",
          canManage: false,
        };
      }
      if (!data) {
        return {
          computerId: plan.computerId,
          computerName: plan.computerName,
          profileId: plan.profileId,
          profileName: plan.profileName,
          revision: "",
          groups: [],
          labels: [],
          archivedLabels: undefined,
          archivedLabelsRevision: undefined,
          archivedLabelsStatus: "idle",
          status: "loading",
          canManage: plan.canManage,
        };
      }

      const expectsArchiveCheck = enabled && shouldVerifyArchived;
      let archivedLabels: readonly SessionLabelSourceCatalog["labels"][number][] | undefined;
      let archivedLabelsRevision: string | undefined;
      let archivedLabelsStatus: SessionLabelSourceCatalog["archivedLabelsStatus"] = "idle";

      if (expectsArchiveCheck) {
        if (archivedQuery?.data && archivedQuery.data.revision === data.revision) {
          archivedLabels = archivedQuery.data.labels;
          archivedLabelsRevision = archivedQuery.data.revision;
          archivedLabelsStatus = "verified";
        } else if (archivedQuery?.error) {
          archivedLabelsStatus = "error";
        } else {
          archivedLabelsStatus = "loading";
        }
      }

      return {
        computerId: plan.computerId,
        computerName: plan.computerName,
        profileId: plan.profileId,
        profileName: plan.profileName,
        revision: data.revision,
        groups: data.groups,
        labels: data.labels,
        archivedLabels,
        archivedLabelsRevision,
        archivedLabelsStatus,
        status: "ok",
        canManage: plan.canManage,
      };
    });
  }, [archivedQueries, enabled, plans, queries, shouldVerifyArchived]);

  const facets = useMemo(() => buildSharedLabelFacets(sources), [sources]);

  const bySourceKey = useMemo(() => {
    const map = new Map<string, SessionLabelSourceCatalog>();
    for (const source of sources) {
      map.set(sourceCatalogKey(source.computerId, source.profileId), source);
    }
    return map;
  }, [sources]);

  const isLoading = sources.some(source => source.status === "loading");
  const hasAnySupportedSource = sources.some(
    source => source.status === "ok" || source.status === "offline"
  );
  const allUnsupported =
    sources.length > 0 && sources.every(source => source.status === "unsupported");

  const confirmedGroupInvalidation = useCallback(
    (
      ref: SessionLabelRef | null,
      requireSingle: boolean
    ): { invalid: boolean; reason?: string } => {
      if (!ref) return { invalid: false };
      const anchorKey = sourceCatalogKey(normalizeComputerId(ref.computerId), ref.profileId);
      const anchorSource = bySourceKey.get(anchorKey);
      // Never prune while anchor source is loading, offline, errored or absent from current plan.
      if (!anchorSource || anchorSource.status !== "ok") return { invalid: false };
      const group = anchorSource.groups.find(candidate => candidate.id === ref.id);
      if (!group) {
        return {
          invalid: true,
          reason: `“${ref.fallbackGroupName ?? "Label group"}” was deleted. Restored the default view.`,
        };
      }
      if (requireSingle && group.mode !== "single") {
        return {
          invalid: true,
          reason: `“${group.name}” now allows multiple labels and can’t be used for grouping.`,
        };
      }
      // Also confirm facet is reachable if any other source shares it.
      const resolved = findFacetByGroupRef(facets, ref);
      if (!resolved) {
        return {
          invalid: true,
          reason: `“${group.name}” is no longer available in this view.`,
        };
      }
      return { invalid: false };
    },
    [bySourceKey, facets]
  );

  const retrySource = useCallback(
    (sourceKey: string) => {
      const index = plans.findIndex(
        plan => sourceCatalogKey(plan.computerId, plan.profileId) === sourceKey
      );
      if (index < 0) return;
      const plan = plans[index];
      if (!plan || plan.offline || plan.forbidden) return;
      const activeQuery = queries[index];
      const archivedQuery = archivedQueries[index];
      if (activeQuery?.error || !activeQuery?.data) {
        void activeQuery?.refetch();
        return;
      }
      if (archivedQuery?.error) {
        void archivedQuery.refetch();
        return;
      }
      void activeQuery.refetch();
    },
    [archivedQueries, plans, queries]
  );

  return {
    sources,
    facets,
    bySourceKey,
    isLoading,
    hasAnySupportedSource,
    allUnsupported,
    retrySource,
    confirmedGroupInvalidation,
  };
}
