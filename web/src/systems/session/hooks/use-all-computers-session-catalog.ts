import { useQueries, useQueryClient } from "@tanstack/react-query";
import { useSelector } from "@xstate/store-react";

import type { ComputerId } from "@/lib/computer-scope";
import { agentInstancesOptions, type AgentInstancePayload } from "@/systems/agent";
import { useComputers } from "@/systems/computers";
import type { ComputerFixture, LocalComputerFixture } from "@/systems/computers/types";
import { useProfilePerProfileScope, useProfileReadScope } from "@/systems/profiles";
import { useActiveWorkspace, type WorkspacePayload } from "@/systems/workspace";

import {
  answersNow,
  computerCatalogReads,
  computerCatalogState,
  EVERY_SESSION,
  lastKnownSessions,
  limitFinishedSessions,
  type ComputerCatalogResult,
  type ComputerCatalogState,
} from "../lib/all-computers-catalog";
import { deriveBoardScopedLabelInputs } from "../lib/session-board-computers-helpers";
import { buildLocalFallbackBoardSource } from "../lib/session-board-label-status";
import { sessionCatalogAllPagesOptions } from "../lib/session-catalog-all-pages";
import { sourceCatalogKey } from "../lib/session-labels-model";
import { sessionDeparturesStore, sessionIsLeaving } from "../stores/session-departures-store";
import type { SessionPayload } from "../types";
import {
  useComputerSessionsSources,
  type ComputerSessionsSource,
} from "./use-computer-sessions-sources";
import { useSessionComputerScope } from "./use-session-computer-scope";
import { useSessionLabelSources, useSessionLabelViewState } from "./use-session-label-sources";
import type { SessionWindowFilters } from "./use-session-window-filters";
import { useSessionWindowOrder } from "./use-session-window-order";

/** What the web knows about the sessions of one computer. */
export interface ComputerSessionCatalog {
  /** Also a computer that the owner turned off. It has no sessions. */
  computer: ComputerFixture | LocalComputerFixture;
  catalog: ComputerCatalogState;
  /** Finished sessions above the limit of the read. */
  finishedBeyondLimit: number;
  /** The always-on agents. Empty when this device cannot read them. */
  instances: readonly AgentInstancePayload[];
  workspaces: readonly WorkspacePayload[];
  /** The workspaces of the focused project on this computer. Null shows every project. */
  matchedWorkspaceIds: readonly string[] | null;
}

/** Only plain data, so the shared result keeps its identity until a read changes. */
function catalogResults(results: readonly ComputerCatalogResult[]): ComputerCatalogResult[] {
  return results.map(({ data, isError }) => ({ data, isError }));
}

function instanceResults(
  results: readonly { data?: { instances: readonly AgentInstancePayload[] } }[]
): (readonly AgentInstancePayload[] | undefined)[] {
  return results.map(({ data }) => data?.instances);
}

/** The agents of each computer. Another computer gives them only to a device that can manage it. */
function instanceQuery(
  { key, isLocal, profiles, computer }: ComputerSessionsSource,
  local: { key: string; names: readonly string[] },
  enabled: boolean
) {
  if (isLocal) {
    const options = agentInstancesOptions(local.key, local.names);
    return { ...options, enabled: enabled && local.names.length > 0 };
  }
  const names = (profiles ?? []).flatMap(({ name, archived }) => (archived ? [] : [name]));
  const readable =
    "status" in computer &&
    computer.status === "connected" &&
    computer.scopes.includes("settings:write");
  return {
    ...agentInstancesOptions("remote-all", names, key),
    enabled: enabled && readable && names.length > 0,
  };
}

/**
 * Every session of every computer that the Sessions window shows, for a view that draws them all.
 * The project, the profile, the labels, the Filter, the search and the computer of the window filter
 * the sessions on their daemons. The order, the groups and the pages of the list do not apply.
 */
export function useAllComputersSessionCatalog({
  windowFilters: { filters, search, params: filterParams },
  enabled = true,
}: {
  windowFilters: Pick<SessionWindowFilters, "filters" | "search" | "params">;
  enabled?: boolean;
}) {
  const queryClient = useQueryClient();
  const { dataScope: scope, registeredWorkspaces } = useActiveWorkspace();
  const profile = useProfileReadScope();
  const localProfiles = useProfilePerProfileScope();
  const showAutomation = filters.automation;
  const order = useSessionWindowOrder();
  const { scope: requestedScope } = useSessionComputerScope();
  const labelState = useSessionLabelViewState(order.computerScope, profile.key);
  const { computerViews } = useComputers({ enabled, passive: true });
  const active = enabled && scope !== null;

  const found = useComputerSessionsSources({
    scope,
    lens: profile.params,
    shelf: "active",
    showAutomation,
    population: EVERY_SESSION,
    includeProfiles: true,
    enabled: active,
    hasLabelFilter: labelState.hasFilters,
  });
  const { effectiveScope, scopedLabelMultiSources, labelSourcesEnabled } =
    deriveBoardScopedLabelInputs({
      rawSourcesResult: found,
      requestedScope,
      enabled: active,
      labelView: labelState.view,
    });
  const labelSources = useSessionLabelSources({
    multiSources: scopedLabelMultiSources,
    enabled: labelSourcesEnabled,
    labelView: labelState.view,
  });
  const labels = labelState.hasFilters ? { view: labelState.view, sources: labelSources } : null;

  const sources = (
    found.hasRemoteComputers
      ? found.sources
      : [
          {
            ...buildLocalFallbackBoardSource(found.local, registeredWorkspaces),
            matchedWorkspaceIds: scope?.kind === "project" ? [scope.workspaceId] : null,
          },
        ]
  ).filter(({ key }) => effectiveScope === "all" || key === effectiveScope);
  const reads = scope
    ? computerCatalogReads({
        sources,
        scope,
        lens: profile.params,
        showAutomation,
        filterParams,
        labels,
      })
    : [];
  const results = useQueries({
    queries: reads.map(read => ({
      ...sessionCatalogAllPagesOptions(read.filters, read.computerId),
      enabled: active && read.enabled,
    })),
    combine: catalogResults,
  });
  const instances = useQueries({
    queries: sources.map(source => instanceQuery(source, localProfiles, active)),
    combine: instanceResults,
  });

  const departures = useSelector(sessionDeparturesStore, snapshot => snapshot.context.rows);
  const sessions: SessionPayload[] = [];
  const catalogs = sources.map((source, index): ComputerSessionCatalog => {
    const own = results.filter((_, at) => reads[at]?.computerId === source.key);
    const known = reads.filter(({ computerId }) => computerId === source.key);
    const shown =
      source.read === "denied"
        ? { sessions: [], finishedBeyondLimit: 0 }
        : limitFinishedSessions(
            answersNow(source)
              ? own.flatMap(({ data }) => data?.sessions ?? [])
              : lastKnownSessions(queryClient, known),
            own
          );
    sessions.push(...shown.sessions.filter(session => !sessionIsLeaving(departures, session)));
    return {
      computer: source.computer,
      catalog: scope ? computerCatalogState(source, own, labels?.sources ?? null) : "loading",
      finishedBeyondLimit: shown.finishedBeyondLimit,
      instances: instances[index] ?? [],
      workspaces: source.workspaces,
      // Agents of the owner have no workspace.
      matchedWorkspaceIds: scope?.kind === "user" ? [""] : source.matchedWorkspaceIds,
    };
  });
  const turnedOff =
    effectiveScope === "all"
      ? computerViews.flatMap((computer): ComputerSessionCatalog[] =>
          computer.enabled
            ? []
            : [
                {
                  computer,
                  catalog: "ready",
                  finishedBeyondLimit: 0,
                  instances: [],
                  workspaces: [],
                  matchedWorkspaceIds: null,
                },
              ]
        )
      : [];

  /** Reads one computer again, or all of them. */
  const retry = (computerId?: ComputerId) => {
    const wanted = (id: string) => computerId === undefined || id === computerId;
    for (const read of reads) {
      if (!wanted(read.computerId)) continue;
      const { queryKey } = sessionCatalogAllPagesOptions(read.filters, read.computerId);
      void queryClient.refetchQueries({ queryKey, exact: true });
    }
    for (const source of sources) {
      if (wanted(source.key)) source.retry();
    }
    for (const catalog of labels?.sources.sources ?? []) {
      if (wanted(catalog.computerId) && catalog.status === "error") {
        labelSources.retrySource?.(sourceCatalogKey(catalog.computerId, catalog.profileId));
      }
    }
  };

  return {
    /** This computer first, then the others in their order. */
    computers: [...catalogs, ...turnedOff],
    /** The sessions of all computers. A session of another computer names it in `computerId`. */
    sessions,
    filters,
    search,
    labelState,
    labelSources,
    retry,
  };
}

export type AllComputersSessionCatalog = ReturnType<typeof useAllComputersSessionCatalog>;
