import { infiniteQueryOptions, queryOptions } from "@tanstack/react-query";
import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";

import {
  getAutomationJob,
  getAutomationTrigger,
  listAutomationJobRuns,
  listAutomationJobs,
  listAutomationRuns,
  listAutomationTriggerRuns,
  listAutomationTriggers,
} from "../adapters/automation-api";
import {
  getAutomationRun,
  listAutomationDiscardedEvents,
  listAutomationTriggerTemplates,
} from "../adapters/automation-checks-api";
import {
  listAutomationSuggestions,
  listAutomationSuggestionsAggregate,
} from "../adapters/automation-suggestions-api";
import { scriptDigest } from "./automation-script-digest";
import { automationKeys } from "./query-keys";
import {
  automationJobRequest,
  automationListPopulation,
  automationTriggerRequest,
  normalizeAutomationJobFilter,
  normalizeAutomationTriggerFilter,
} from "./automation-list-query";
import type {
  AutomationJobStableFilter,
  AutomationRunHistoryFilter,
  AutomationRunListFilter,
  AutomationSuggestionStatus,
  AutomationSuggestionsSource,
  AutomationTriggerStableFilter,
} from "../types";
// The leaf module: the public barrel of Files loads the desktop, which loads this system.
import {
  filesErrorCode,
  listFileEntries,
  readFileContent,
} from "@/systems/files/adapters/files-api";
import type { ProfileScopeParams } from "@/systems/profiles";

const DEFAULT_STALE_TIME = 15_000;
const DEFAULT_REFETCH_INTERVAL = 30_000;
const RUNS_REFETCH_INTERVAL = 15_000;
const LIST_REFETCH_INTERVAL = 60_000;

/**
 * No daemon event reports a change of an automation, so a visible list rereads itself. A list that
 * holds more pages would read all of them again: it waits for focus or an invalidation.
 */
function onePageInterval(query: {
  state: { data: { pages: readonly unknown[] } | undefined };
}): number | false {
  return (query.state.data?.pages.length ?? 0) > 1 ? false : LIST_REFETCH_INTERVAL;
}

export function automationSuggestionsListOptions(
  workspaceID: string,
  status: AutomationSuggestionStatus = "pending"
) {
  return queryOptions({
    queryKey: automationKeys.suggestionList(workspaceID, status),
    queryFn: ({ signal }) => listAutomationSuggestions(workspaceID, status, signal),
    staleTime: DEFAULT_STALE_TIME,
    enabled: Boolean(workspaceID),
  });
}

/** Suggestions for a source: a project's path route, or the All projects aggregate. */
export function automationSuggestionsSourceOptions(
  source: AutomationSuggestionsSource,
  status: AutomationSuggestionStatus = "pending"
) {
  const queryKey: readonly unknown[] =
    source.kind === "workspace"
      ? automationKeys.suggestionList(source.workspaceID, status)
      : automationKeys.suggestionAggregate(source.workspaceIDs, status);
  return queryOptions({
    queryKey,
    queryFn: ({ signal }) =>
      source.kind === "workspace"
        ? listAutomationSuggestions(source.workspaceID, status, signal)
        : listAutomationSuggestionsAggregate(source.workspaceIDs, status, signal),
    staleTime: DEFAULT_STALE_TIME,
    enabled: source.kind === "all" || Boolean(source.workspaceID),
  });
}

export function automationJobsListOptions(
  filters: AutomationJobStableFilter = {},
  computerId: ComputerId = LOCAL_COMPUTER_ID
) {
  const normalizedFilters = normalizeAutomationJobFilter(filters);
  const population = automationListPopulation(normalizedFilters);
  const keys = automationKeys.forComputer(computerId);
  return infiniteQueryOptions({
    queryKey: keys.jobList(normalizedFilters),
    queryFn: ({ pageParam, signal }) =>
      isRemoteComputerId(computerId)
        ? listAutomationJobs(automationJobRequest(normalizedFilters, pageParam), signal, computerId)
        : listAutomationJobs(automationJobRequest(normalizedFilters, pageParam), signal),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: lastPage => (lastPage.page.has_more ? lastPage.page.next_cursor : undefined),
    meta: { population },
    placeholderData: (previousData, previousQuery) =>
      previousQuery?.meta?.population === population ? previousData : undefined,
    staleTime: DEFAULT_STALE_TIME,
    refetchInterval: onePageInterval,
  });
}

/** Single-page automation job list query used by multi-computer fan-out (`useQueries`). */
export function automationJobsPageOptions(
  filters: AutomationJobStableFilter = {},
  computerId: ComputerId = LOCAL_COMPUTER_ID
) {
  const normalizedFilters = normalizeAutomationJobFilter(filters);
  const keys = automationKeys.forComputer(computerId);
  return queryOptions({
    queryKey: [...keys.jobList(normalizedFilters), "page"] as const,
    queryFn: ({ signal }) =>
      listAutomationJobs(automationJobRequest(normalizedFilters), signal, computerId),
    staleTime: DEFAULT_STALE_TIME,
    refetchInterval: LIST_REFETCH_INTERVAL,
  });
}

export function automationJobDetailOptions(id: string, scope: ProfileScopeParams, enabled = true) {
  return queryOptions({
    queryKey: automationKeys.jobDetail(id, scope),
    queryFn: ({ signal }) => getAutomationJob(id, scope, signal),
    staleTime: DEFAULT_STALE_TIME,
    refetchInterval: DEFAULT_REFETCH_INTERVAL,
    enabled: Boolean(id) && enabled,
  });
}

export function automationJobRunsOptions(
  id: string,
  filters: AutomationRunHistoryFilter = {},
  enabled = true
) {
  return queryOptions({
    queryKey: automationKeys.jobRuns(id, filters),
    queryFn: ({ signal }) => listAutomationJobRuns(id, filters, signal),
    staleTime: DEFAULT_STALE_TIME,
    refetchInterval: RUNS_REFETCH_INTERVAL,
    enabled: Boolean(id) && enabled,
  });
}

export function automationTriggersListOptions(filters: AutomationTriggerStableFilter = {}) {
  const normalizedFilters = normalizeAutomationTriggerFilter(filters);
  const population = automationListPopulation(normalizedFilters);
  return infiniteQueryOptions({
    queryKey: automationKeys.triggerList(normalizedFilters),
    queryFn: ({ pageParam, signal }) =>
      listAutomationTriggers(automationTriggerRequest(normalizedFilters, pageParam), signal),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: lastPage => (lastPage.page.has_more ? lastPage.page.next_cursor : undefined),
    meta: { population },
    placeholderData: (previousData, previousQuery) =>
      previousQuery?.meta?.population === population ? previousData : undefined,
    staleTime: DEFAULT_STALE_TIME,
    refetchInterval: onePageInterval,
  });
}

export function automationTriggerDetailOptions(
  id: string,
  scope: ProfileScopeParams,
  enabled = true
) {
  return queryOptions({
    queryKey: automationKeys.triggerDetail(id, scope),
    queryFn: ({ signal }) => getAutomationTrigger(id, scope, signal),
    staleTime: DEFAULT_STALE_TIME,
    refetchInterval: DEFAULT_REFETCH_INTERVAL,
    enabled: Boolean(id) && enabled,
  });
}

export function automationTriggerRunsOptions(
  id: string,
  filters: AutomationRunHistoryFilter = {},
  enabled = true
) {
  return queryOptions({
    queryKey: automationKeys.triggerRuns(id, filters),
    queryFn: ({ signal }) => listAutomationTriggerRuns(id, filters, signal),
    staleTime: DEFAULT_STALE_TIME,
    refetchInterval: RUNS_REFETCH_INTERVAL,
    enabled: Boolean(id) && enabled,
  });
}

export function automationRunsListOptions(filters: AutomationRunListFilter = {}, enabled = true) {
  return queryOptions({
    queryKey: automationKeys.runList(filters),
    queryFn: ({ signal }) => listAutomationRuns(filters, signal),
    staleTime: DEFAULT_STALE_TIME,
    refetchInterval: RUNS_REFETCH_INTERVAL,
    enabled,
  });
}

/** The events that the rules of one automation stopped. A daemon without them answers 404. */
export function automationDiscardedOptions(
  kind: "job" | "trigger",
  id: string,
  scope: ProfileScopeParams,
  enabled = true
) {
  return queryOptions({
    queryKey: automationKeys.discarded(kind, id, scope),
    queryFn: ({ signal }) => listAutomationDiscardedEvents(kind, id, scope, signal),
    staleTime: DEFAULT_STALE_TIME,
    refetchInterval: DEFAULT_REFETCH_INTERVAL,
    retry: false,
    enabled: Boolean(id) && enabled,
  });
}

function runHasOutput(run: { session_id?: string; loop_run_id?: string; status: string }) {
  return (
    Boolean(run.session_id || run.loop_run_id) || !["scheduled", "running"].includes(run.status)
  );
}

/** One run. It reads again until the run names what it produced. */
export function automationRunOptions(id: string, scope: ProfileScopeParams) {
  return queryOptions({
    queryKey: automationKeys.run(id, scope),
    queryFn: ({ signal }) => getAutomationRun(id, scope, signal),
    staleTime: DEFAULT_STALE_TIME,
    refetchInterval: query =>
      query.state.data && runHasOutput(query.state.data) ? false : RUNS_REFETCH_INTERVAL,
  });
}

/** The ready triggers of one computer. A daemon without checks and templates answers 404. */
export function automationTriggerTemplatesOptions(
  workspaceId: string,
  scope: ProfileScopeParams,
  computerId: ComputerId = LOCAL_COMPUTER_ID,
  enabled = true
) {
  return queryOptions({
    queryKey: automationKeys.forComputer(computerId).triggerTemplates(workspaceId, scope),
    queryFn: ({ signal }) => listAutomationTriggerTemplates(scope, signal, computerId),
    staleTime: 60_000,
    retry: false,
    enabled,
  });
}

/** Where a project keeps the scripts of its checks. */
export const PROJECT_CHECK_SCRIPTS = ".compozy/automation/prechecks";

/** The names of the check scripts of a project. A project without the folder has none. */
export function projectCheckScriptsOptions(
  workspaceId: string,
  computerId: ComputerId = LOCAL_COMPUTER_ID,
  enabled = true
) {
  return queryOptions({
    queryKey: automationKeys.forComputer(computerId).projectCheckScripts(workspaceId),
    queryFn: async ({ signal }) => {
      const root = { kind: "workspace", workspaceId, computerId } as const;
      try {
        const listing = await listFileEntries(
          root,
          PROJECT_CHECK_SCRIPTS,
          { showIgnored: true },
          signal
        );
        return listing.entries.flatMap(entry => (entry.kind === "file" ? [entry.name] : []));
      } catch (error) {
        if (filesErrorCode(error) === "file_not_found") return [];
        throw error;
      }
    },
    staleTime: DEFAULT_STALE_TIME,
    retry: false,
    enabled: enabled && workspaceId !== "",
  });
}

/** The current digest of a check script of a project, so a change after its approval shows. */
export function projectCheckScriptOptions(
  workspaceId: string,
  name: string,
  computerId: ComputerId = LOCAL_COMPUTER_ID,
  enabled = true
) {
  return queryOptions({
    queryKey: automationKeys.forComputer(computerId).projectCheckScript(workspaceId, name),
    queryFn: async ({ signal }) => {
      const root = { kind: "workspace", workspaceId, computerId } as const;
      const path = `${PROJECT_CHECK_SCRIPTS}/${name}`;
      return scriptDigest(await readFileContent(root, path, { reveal: false }, signal));
    },
    staleTime: DEFAULT_STALE_TIME,
    retry: false,
    enabled: enabled && workspaceId !== "" && name !== "",
  });
}
