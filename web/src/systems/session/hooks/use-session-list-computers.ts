import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { QueryClientContext } from "@tanstack/react-query";
import { useContext, useState } from "react";

import { toast } from "@compozy/ui";

import { isRemoteComputerId, LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import { computerRegistryKeys, patchComputer } from "@/systems/computers";
import { useProfileReadScope } from "@/systems/profiles";
import { useActiveWorkspace } from "@/systems/workspace";

import {
  useComputerSessionsSources,
  type ComputerSessionsSource,
} from "./use-computer-sessions-sources";
import { alwaysOnShelfOmittedSources } from "../lib/always-on-shelf";
import { sourceCatalogKey } from "../lib/session-labels-model";
import { hasActiveLabelFilters } from "../lib/session-labels-view-state";
import { sessionListShelfReadsPins } from "../lib/session-list-pinned";
import {
  useMultiComputerLabelFacets,
  type LabelFacetDeniedEntry,
} from "./use-multi-computer-label-facets";
import { useMultiComputerPinned } from "./use-multi-computer-pinned";
import { useSessionComputerScope } from "./use-session-computer-scope";
import { useSessionLabelSources, type SessionLabelSourcesModel } from "./use-session-label-sources";
import type { SessionListViewModel } from "./use-session-list-view";
import { computerFilterParams } from "../lib/session-list-filter";

export function useSessionListComputers(view: SessionListViewModel) {
  const locale = useLocale();

  const queryClient = useContext(QueryClientContext);
  const [reconnectingScoped, setReconnectingScoped] = useState(false);
  const { dataScope, registeredWorkspaces } = useActiveWorkspace();
  const profile = useProfileReadScope();
  const computerScopeState = useSessionComputerScope();

  const rawComputerSources = useComputerSessionsSources({
    scope: dataScope,
    lens: profile.params,
    shelf: view.shelf,
    showAutomation: view.listFilters.automation,
    // The local read keeps Project; the sources narrow each remote read (`computerReadFilters`).
    filterParams: computerFilterParams(view, true),
    search: view.groupFilters.q,
    worktreeId: view.worktreeId,
    // A project or profile whose only residents are agents keeps its group (US-003 EC-3).
    includeResidents:
      (view.groupBy === "project" || view.groupBy === "profile") &&
      view.shelf === "active" &&
      !view.groupFilters.q?.trim(),
    includeProfiles: true,
    workspaces: registeredWorkspaces,
    hasLabelFilter: view.labelView !== undefined && hasActiveLabelFilters(view.labelView),
  });
  const rawLabelSources = useSessionLabelSources({
    multiSources: rawComputerSources.sources,
    enabled: rawComputerSources.hasRemoteComputers,
    labelView: view.labelView
      ? {
          include: view.labelView.include,
          exclude: view.labelView.exclude,
          columnGroup: null,
        }
      : null,
  });
  const computerSources = useMultiComputerLabelFacets({
    computerSources: rawComputerSources,
    scope: dataScope,
    localLens: profile.params,
    shelf: view.shelf,
    showAutomation: view.listFilters.automation,
    filterParams: computerFilterParams(view, true),
    search: view.groupFilters.q,
    worktreeId: view.worktreeId,
    labelView: view.labelView,
    labelSources: rawLabelSources,
  });
  const multiLabelSources = applyDeniedLabelFacets(
    rawLabelSources,
    computerSources.deniedLabelFacets,
    locale
  );
  const hasRemote = computerSources.hasRemoteComputers;
  const effectiveComputerScope = hasRemote ? computerScopeState.scope : "all";
  const isScopedToLocal = hasRemote && effectiveComputerScope === LOCAL_COMPUTER_ID;
  const scopedRemoteSource = isRemoteComputerId(effectiveComputerScope)
    ? (computerSources.sources.find(source => source.key === effectiveComputerScope) ?? null)
    : null;
  const multiComputerVisible = hasRemote && effectiveComputerScope === "all";
  const computersLayout = view.computers ?? "separate";
  // US-002 EC-2: a computer that cannot serve the Always-on shelf is never read for it.
  const alwaysOnOmitted = alwaysOnShelfOmittedSources(
    view.shelf,
    scopedRemoteSource ? [scopedRemoteSource] : multiComputerVisible ? computerSources.sources : []
  );
  const omittedSources = new Set(alwaysOnOmitted);
  const shownSources =
    omittedSources.size > 0
      ? computerSources.sources.filter(source => !omittedSources.has(source))
      : computerSources.sources;

  const multiComputerPinned = useMultiComputerPinned({
    enabled:
      (multiComputerVisible || scopedRemoteSource !== null) &&
      sessionListShelfReadsPins(view.shelf),
    sources: scopedRemoteSource ? [scopedRemoteSource] : shownSources,
    scope: dataScope,
    localLens: profile.params,
    groupFilters: view.groupFilters,
    allProjects: view.allProjects === true,
    sort: view.sort,
    labelView: view.labelView,
    labelSources: multiLabelSources,
  });

  const reconnectScopedComputer = (computerId: string) => {
    setReconnectingScoped(true);
    void patchComputer(computerId, { enabled: true })
      .then(() => queryClient?.invalidateQueries({ queryKey: computerRegistryKeys.all }))
      .catch(err => {
        toast.error(
          err instanceof Error
            ? err.message
            : m.session_actions_failed_to_reconnect_computer({}, { locale })
        );
      })
      .finally(() => setReconnectingScoped(false));
  };

  return {
    alwaysOnOmitted: alwaysOnOmitted.map(source => ({ id: source.key, name: source.name })),
    computerScopeState,
    computerSources:
      shownSources === computerSources.sources
        ? computerSources
        : { ...computerSources, sources: shownSources },
    computersLayout,
    dataScope,
    isScopedToLocal,
    localLens: profile.params,
    multiComputerPinned,
    multiComputerVisible,
    multiLabelSources,
    reconnectingScoped,
    reconnectScopedComputer,
    scopedOfflineComputer: offlineComputer(scopedRemoteSource),
    scopedRemoteSource,
  };
}

export function applyDeniedLabelFacets<T extends SessionLabelSourcesModel>(
  labelSources: T,
  deniedLabelFacets: readonly LabelFacetDeniedEntry[],
  locale: Locale = getLocale()
): T {
  if (deniedLabelFacets.length === 0) return labelSources;
  const deniedKeys = new Set(deniedLabelFacets.map(entry => entry.sourceKey));
  let changed = false;
  const sources = labelSources.sources.map(catalog => {
    const sk = sourceCatalogKey(catalog.computerId, catalog.profileId);
    if (catalog.status !== "ok" || !deniedKeys.has(sk)) return catalog;
    changed = true;
    return {
      ...catalog,
      status: "forbidden" as const,
      canManage: false,
      error: m.session_actions_access_denied({}, { locale }),
    };
  });
  if (!changed) return labelSources;
  const bySourceKey = new Map(
    sources.map(catalog => [sourceCatalogKey(catalog.computerId, catalog.profileId), catalog])
  );
  return {
    ...labelSources,
    sources,
    bySourceKey,
    hasAnySupportedSource: sources.some(
      catalog => catalog.status === "ok" || catalog.status === "offline"
    ),
    allUnsupported:
      sources.length > 0 && sources.every(catalog => catalog.status === "unsupported"),
  };
}

function offlineComputer(source: ComputerSessionsSource | null) {
  if (source === null || (source.read !== "offline" && source.read !== "offline_empty")) {
    return null;
  }
  return "lastConnectedLabel" in source.computer ? source.computer : null;
}
