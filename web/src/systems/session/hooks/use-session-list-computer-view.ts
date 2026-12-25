import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import { QueryClientContext, type QueryClient } from "@tanstack/react-query";
import { useContext } from "react";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import { useProfileReadScope } from "@/systems/profiles";
import { useActiveWorkspace, type DataScope } from "@/systems/workspace";

import { sourceCatalogKey } from "../lib/session-labels-model";
import { hasActiveLabelFilters } from "../lib/session-labels-view-state";
import { profileSessionGroups, projectSessionGroups } from "../lib/session-list-groups";
import {
  readCachedOfflineLabelMatchesForComputer,
  readCachedOfflineRowsForComputer,
} from "../lib/session-offline-catalog";
import type { ComputerSessionsSource } from "./use-computer-sessions-sources";
import { scopedCatalogFilters } from "./use-session-catalog";
import {
  useSessionLabelSources,
  useSessionLabelViewState,
  type SessionLabelSourcesModel,
} from "./use-session-label-sources";
import { useSessionListLocalState } from "./use-session-list-local-state";
import { useSessionListView, type SessionListViewModel } from "./use-session-list-view";
import { useSessionWindowOrder } from "./use-session-window-order";

function sliceLabelSourcesForComputer(
  parent: SessionLabelSourcesModel,
  computerId: ComputerId
): SessionLabelSourcesModel {
  const normalized = normalizeComputerId(computerId);
  const sources = parent.sources.filter(
    catalog => normalizeComputerId(catalog.computerId) === normalized
  );
  const bySourceKey = new Map(
    sources.map(catalog => [sourceCatalogKey(catalog.computerId, catalog.profileId), catalog])
  );
  return {
    ...parent,
    sources,
    bySourceKey,
    hasAnySupportedSource: sources.some(
      catalog => catalog.status === "ok" || catalog.status === "offline"
    ),
    allUnsupported:
      sources.length > 0 && sources.every(catalog => catalog.status === "unsupported"),
  };
}

export function useSessionListComputerView({
  source,
  search,
  scoped,
  worktreeId,
  labelSources,
}: {
  source: ComputerSessionsSource;
  search: string;
  scoped: boolean;
  worktreeId?: string;
  /** Authoritative parent label sources (including per-profile facet denials) from `useSessionListComputers`. */
  labelSources?: SessionLabelSourcesModel;
}) {
  const locale = useLocale();
  const queryClient = useContext(QueryClientContext);
  const { dataScope } = useActiveWorkspace();
  const profile = useProfileReadScope();
  const { computerScope } = useSessionWindowOrder();
  const { view: activeLabelView } = useSessionLabelViewState(computerScope, profile.key);
  const offline = source.read === "offline";
  const readOnly = !source.canOperate || offline;

  const ownLabelSources = useSessionLabelSources({
    multiSources: [source],
    enabled: !labelSources && (source.read === "ok" || source.read === "offline"),
    labelView: {
      include: activeLabelView.include,
      exclude: activeLabelView.exclude,
      columnGroup: null,
    },
  });
  const computerLabelSources = labelSources
    ? sliceLabelSourcesForComputer(labelSources, source.key)
    : ownLabelSources;

  const computerView = useSessionListView({
    scope: dataScope,
    worktreeId,
    computerId: source.key,
    workspaces: source.workspaces,
    matchedWorkspaceIds: source.matchedWorkspaceIds,
    readOnly,
    search,
    multiComputer: !scoped,
    includePinned: false,
    enabled: !offline,
    labelSourcesOverride: computerLabelSources,
  });

  const dialogState = useSessionListLocalState(computerView.selectionKey);

  // Offline computers filter rows already cached before disconnect (`Opus 6`, `Astra 15`).
  const listedSessions = computerListRows(queryClient, source, dataScope, computerView);

  const bodyView = offline
    ? offlineComputerListView(computerView, source, dataScope, locale)
    : computerView;
  return { offline, readOnly, computerView, bodyView, listedSessions, dialogState };
}

function computerListRows(
  queryClient: QueryClient | undefined,
  source: ComputerSessionsSource,
  scope: DataScope | null,
  view: SessionListViewModel
) {
  if (source.read !== "offline") return view.catalog?.sessions ?? [];
  if (scope === null) return [];
  const hasLabelConstraints =
    view.labelView !== undefined &&
    (hasActiveLabelFilters(view.labelView) ||
      view.labelView.sortGroup !== null ||
      view.labelView.groupBy !== null);
  if (hasLabelConstraints) {
    const matched = readCachedOfflineLabelMatchesForComputer({
      queryClient,
      computerId: source.key,
      scope,
      matchedWorkspaceIds: source.matchedWorkspaceIds,
      baseFilters: view.groupFilters,
      labelView: view.labelView,
      labelSources: view.labelSources,
      mode: "list",
    });
    return [...matched.sessions, ...matched.ancestors];
  }
  const filters = scopedCatalogFilters(
    scope,
    view.groupFilters,
    { all_profiles: true },
    source.key,
    source.matchedWorkspaceIds
  );
  return filters.emptyRemoteMatch
    ? []
    : readCachedOfflineRowsForComputer(queryClient, source.key, filters.scoped);
}

function offlineComputerListView(
  view: SessionListViewModel,
  source: ComputerSessionsSource,
  scope: DataScope | null,
  locale: Locale
): SessionListViewModel {
  if (scope === null || !source.facets) return { ...view, groupBy: "none" };
  const groupInput = { computerId: source.key, offline: true };
  const groups =
    view.groupBy === "project"
      ? projectSessionGroups(
          source.facets,
          {
            ...groupInput,
            workspaces: source.workspaces,
            lens: { all_profiles: true },
          },
          locale
        )
      : view.groupBy === "profile"
        ? profileSessionGroups(source.facets, {
            ...groupInput,
            scope,
            profiles: source.profiles ?? [],
            matchedWorkspaceIds: source.matchedWorkspaceIds,
          })
        : [];
  return groups.length > 0 ? { ...view, groups } : { ...view, groupBy: "none" };
}
