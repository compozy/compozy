import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { useCallback, useMemo } from "react";
import { useQueries } from "@tanstack/react-query";
import { useSelector } from "@xstate/store-react";

import { useWorktreeScopeId } from "@/hooks/use-window-scope";
import { normalizeComputerId } from "@/lib/computer-scope";
import { useProfileReadScope, useProfiles, type ProfilePayload } from "@/systems/profiles";

import { isProfilesDeniedError } from "../lib/computer-sessions-source-helpers";
import {
  buildLabelCatalogSourcePlans,
  resolveLabelSourceCatalog,
  sourceNeedsArchivedVerification,
  type ArchivedLabelActivationView,
  type LabelCatalogSourcePlan,
  type LocalProfilesDiscoveryState,
} from "../lib/session-label-sources-plan";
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

export type { LabelCatalogSourcePlan };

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
   * Explicitly activate complete revision-verified archived catalog reads (e.g. Kanban label
   * columns). Defaults to `false` so ordinary browsing issues zero archived catalog requests.
   */
  includeArchived?: boolean;
  /**
   * Optional active label view: activates revision-verified archived reads only when label-column
   * mode is active (`columnGroup !== null`) or a filter references an archived/non-active label ID.
   */
  labelView?: ArchivedLabelActivationView | null;
}

export interface SessionLabelSourcesModel {
  sources: readonly SessionLabelSourceCatalog[];
  facets: readonly SharedLabelFacet[];
  bySourceKey: ReadonlyMap<string, SessionLabelSourceCatalog>;
  isLoading: boolean;
  hasAnySupportedSource: boolean;
  /** True when every eligible source confirmed it does not expose Session Labels routes. */
  allUnsupported: boolean;
  /** Retries the catalog read for one exact `sourceCatalogKey(computerId, profileId)` owner. Always populated by `useSessionLabelSources`. */
  retrySource?: (sourceKey: string) => void;
  /** Only a healthy source can invalidate a saved group. */
  confirmedGroupInvalidation: (ref: SessionLabelRef | null) => {
    invalid: boolean;
    reason?: string;
  };
}

/**
 * Loads active label catalogs for every eligible `(computer, profile)` source in the current scope
 * (`_spec.md` §Combined reads #1–2) and derives shared ADR-002 facets.
 * Archived catalog verification is scoped to consumers that activate it (`includeArchived` or
 * `labelView`) and keyed by catalog revision without periodic polling.
 */
const EMPTY_LOCAL_PROFILES: readonly ProfilePayload[] = [];

export function useSessionLabelSources({
  multiSources = null,
  enabled = true,
  includeArchived = false,
  labelView = null,
}: UseSessionLabelSourcesOptions = {}): SessionLabelSourcesModel {
  const locale = useLocale();

  const profileScope = useProfileReadScope();
  const localProfilesQuery = useProfiles(enabled);
  const localProfiles = localProfilesQuery.isError
    ? EMPTY_LOCAL_PROFILES
    : (localProfilesQuery.data ?? EMPTY_LOCAL_PROFILES);
  const localProfilesState = useMemo<LocalProfilesDiscoveryState>(() => {
    if (localProfilesQuery.isError) {
      if (isProfilesDeniedError(localProfilesQuery.error)) {
        return {
          status: "forbidden",
          error:
            localProfilesQuery.error instanceof Error
              ? localProfilesQuery.error.message
              : m.session_actions_access_to_profiles_is_denied({}, { locale }),
        };
      }
      return {
        status: "error",
        error:
          localProfilesQuery.error instanceof Error
            ? localProfilesQuery.error.message
            : m.session_actions_failed_to_load_profiles({}, { locale }),
        retry: () => void localProfilesQuery.refetch(),
      };
    }
    if (localProfilesQuery.isSuccess) {
      return { status: "ok", retry: () => void localProfilesQuery.refetch() };
    }
    return { status: "loading" };
  }, [localProfilesQuery, locale]);

  // Closed lists and views that share a parent catalog need no per-profile observers.
  const plans = useMemo<LabelCatalogSourcePlan[]>(() => {
    if (!enabled) return [];
    return buildLabelCatalogSourcePlans(
      multiSources,
      profileScope,
      localProfiles,
      localProfilesState,
      locale
    );
  }, [enabled, localProfiles, localProfilesState, multiSources, profileScope, locale]);

  const queries = useQueries({
    queries: plans.map(plan => ({
      ...sessionLabelCatalogOptions(plan.profileId || undefined, plan.computerId),
      enabled: plan.readState === "ok" && plan.profileId !== "",
    })),
  });

  const archiveFlags = plans.map((plan, index) => {
    const activeQuery = queries[index];
    const activeData = activeQuery?.data;
    const activeRevision = activeData?.revision ?? "";
    const activeReady =
      plan.readState === "ok" &&
      !activeQuery?.error &&
      !activeQuery?.isError &&
      Boolean(activeData && activeRevision);
    const needed =
      activeReady && sourceNeedsArchivedVerification(plan, activeData, includeArchived, labelView);
    return { needed, activeRevision, activeFetching: Boolean(activeQuery?.isFetching) };
  });

  const archivedQueries = useQueries({
    queries: plans.map((plan, index) => {
      const flag = archiveFlags[index]!;
      return {
        ...sessionVerifiedArchivedLabelsOptions(
          plan.profileId || undefined,
          plan.computerId,
          flag.activeRevision
        ),
        enabled: flag.needed && !flag.activeFetching,
      };
    }),
  });

  const sources = useMemo<SessionLabelSourceCatalog[]>(() => {
    return plans.map((plan, index) =>
      resolveLabelSourceCatalog(
        plan,
        queries[index],
        archivedQueries[index],
        archiveFlags[index]!.needed,
        locale
      )
    );
  }, [archiveFlags, archivedQueries, plans, queries, locale]);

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
    (ref: SessionLabelRef | null): { invalid: boolean; reason?: string } => {
      if (!ref) return { invalid: false };
      const anchorKey = sourceCatalogKey(normalizeComputerId(ref.computerId), ref.profileId);
      const anchorSource = bySourceKey.get(anchorKey);
      // Never prune while anchor source is loading, offline, errored or absent from current plan.
      if (!anchorSource || anchorSource.status !== "ok") return { invalid: false };
      const group = anchorSource.groups.find(candidate => candidate.id === ref.id);
      if (!group) {
        return {
          invalid: true,
          reason: m.session_actions_group_was_deleted_restored_the_default_view(
            {
              group: ref.fallbackGroupName ?? m.session_actions_label_group({}, { locale }),
            },
            { locale }
          ),
        };
      }
      const resolved = findFacetByGroupRef(facets, ref);
      if (!resolved) {
        return {
          invalid: true,
          reason: m.session_actions_name_is_no_longer_available_in_this_view(
            { name: group.name },
            { locale }
          ),
        };
      }
      return { invalid: false };
    },
    [bySourceKey, facets, locale]
  );

  const retrySource = useCallback(
    (sourceKey: string) => {
      const index = plans.findIndex(
        plan => sourceCatalogKey(plan.computerId, plan.profileId) === sourceKey
      );
      if (index < 0) return;
      const plan = plans[index];
      if (!plan) return;
      if (plan.readState === "error") {
        plan.onRetryComputer?.();
        return;
      }
      if (plan.readState !== "ok") return;
      const activeQuery = queries[index];
      const archivedQuery = archivedQueries[index];
      if (activeQuery?.error || activeQuery?.isError || !activeQuery?.data) {
        void activeQuery?.refetch();
        return;
      }
      if (archivedQuery?.error || archivedQuery?.isError) {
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
