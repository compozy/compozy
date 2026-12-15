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
import { sessionListShelfReadsPins } from "../lib/session-list-pinned";
import { hasActiveLabelFilters } from "../lib/session-labels-view-state";
import { useMultiComputerPinned } from "./use-multi-computer-pinned";
import { useSessionComputerScope } from "./use-session-computer-scope";
import { useSessionLabelSources } from "./use-session-label-sources";
import type { SessionListViewModel } from "./use-session-list-view";
import { computerFilterParams } from "../lib/session-list-filter";

export function useSessionListComputers(view: SessionListViewModel) {
  const queryClient = useContext(QueryClientContext);
  const [reconnectingScoped, setReconnectingScoped] = useState(false);
  const { dataScope, registeredWorkspaces } = useActiveWorkspace();
  const profile = useProfileReadScope();
  const computerScopeState = useSessionComputerScope();

  const hasLabelViewActive =
    view.labelView !== undefined &&
    (hasActiveLabelFilters(view.labelView) ||
      view.labelView.sortGroup !== null ||
      view.labelView.groupBy !== null);
  const computerSources = useComputerSessionsSources({
    scope: dataScope,
    lens: profile.params,
    shelf: view.shelf,
    showAutomation: view.listFilters.automation,
    // The local read keeps Project; the sources narrow each remote read (`computerReadFilters`).
    filterParams: computerFilterParams(view, true),
    search: view.groupFilters.q,
    worktreeId: view.worktreeId,
    includeResidents:
      view.groupBy === "project" && view.shelf === "active" && !view.groupFilters.q?.trim(),
    includeProfiles:
      view.groupBy === "profile" ||
      isRemoteComputerId(computerScopeState.scope) ||
      hasLabelViewActive,
    workspaces: registeredWorkspaces,
  });
  const multiLabelSources = useSessionLabelSources({
    multiSources: computerSources.sources,
    enabled: computerSources.hasRemoteComputers,
  });
  const hasRemote = computerSources.hasRemoteComputers;
  const effectiveComputerScope = hasRemote ? computerScopeState.scope : "all";
  const isScopedToLocal = hasRemote && effectiveComputerScope === LOCAL_COMPUTER_ID;
  const scopedRemoteSource = isRemoteComputerId(effectiveComputerScope)
    ? (computerSources.sources.find(source => source.key === effectiveComputerScope) ?? null)
    : null;
  const multiComputerVisible = hasRemote && effectiveComputerScope === "all";
  const computersLayout = view.computers ?? "separate";

  const multiComputerPinned = useMultiComputerPinned({
    enabled:
      (multiComputerVisible || scopedRemoteSource !== null) &&
      sessionListShelfReadsPins(view.shelf),
    sources: scopedRemoteSource ? [scopedRemoteSource] : computerSources.sources,
    scope: dataScope,
    localLens: profile.params,
    groupFilters: view.groupFilters,
    allProjects: view.allProjects === true,
    sort: view.sort,
  });

  const reconnectScopedComputer = (computerId: string) => {
    setReconnectingScoped(true);
    void patchComputer(computerId, { enabled: true })
      .then(() => queryClient?.invalidateQueries({ queryKey: computerRegistryKeys.all }))
      .catch(err => {
        toast.error(err instanceof Error ? err.message : "Failed to reconnect computer.");
      })
      .finally(() => setReconnectingScoped(false));
  };

  return {
    computerScopeState,
    computerSources,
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

function offlineComputer(source: ComputerSessionsSource | null) {
  if (source === null || (source.read !== "offline" && source.read !== "offline_empty")) {
    return null;
  }
  return "lastConnectedLabel" in source.computer ? source.computer : null;
}
