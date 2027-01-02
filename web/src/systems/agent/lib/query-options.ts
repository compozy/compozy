import { fetchProposalKinds } from "../adapters/agent-check-in-controls";
import { infiniteQueryOptions, queryOptions } from "@tanstack/react-query";
import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";

import {
  fetchAgent,
  fetchAgentAggregate,
  fetchAgentCatalog,
  fetchAgents,
  fetchSessionAgentChoices,
} from "../adapters/agent-api";
import {
  fetchAgentActivity,
  fetchAgentActivityBatch,
  fetchAgentInstanceCheckIns,
  fetchAgentInstanceReports,
  fetchAgentInstanceOccurrence,
  fetchAgentInstanceOccurrenceCheckIn,
  fetchAgentInstanceProjectedReports,
  fetchAgentInstances,
  fetchAgentInstanceAway,
  type AgentInstanceRef,
} from "../adapters/agent-instance-api";
import {
  fetchAgentHeartbeat,
  fetchAgentHeartbeatHistory,
  fetchAgentHeartbeatSources,
  fetchAgentHeartbeatStatus,
  fetchAgentTools,
  type FetchAgentHeartbeatStatusParams,
} from "../adapters/agent-heartbeat-api";
import {
  fetchAgentSkillReview,
  type AgentSkillReviewRef,
} from "../adapters/agent-skill-review-api";
import {
  fetchAgentArchive,
  fetchAgentMemory,
  fetchAgentMemoryHistory,
} from "../adapters/agent-memory-api";
import { fetchAgentSoul, fetchAgentSoulHistory } from "../adapters/agent-soul-api";
import { agentKeys, agentKeysFor } from "./query-keys";
import {
  agentCatalogRequest,
  keepCatalogAcrossSearch,
  normalizeAgentCatalogFilter,
} from "./agent-catalog-query";
import type { AgentCatalogStableFilter, AgentTeamItem } from "../types";

const HEARTBEAT_STATUS_FRESHNESS_MS = 5_000;

const CHECK_INS_SHOWN = 12;
/** Every 5 minutes for a whole day fits. */
const CHECK_INS_PER_DAY = 288;
const OCCURRENCE_POLL_MS = 1_500;
const GROUPED_CATALOG_PAGE = 100;

/** Every instance a view sees, across scopes; `agent_instance.updated` keeps it live between reads. */
export function agentInstancesOptions(
  view: string,
  profiles: readonly string[],
  computerId?: ComputerId
) {
  const remote = isRemoteComputerId(computerId);
  return queryOptions({
    queryKey: remote
      ? agentKeysFor(computerId).instanceList(view, profiles)
      : agentKeys.instanceList(view, profiles),
    queryFn: ({ signal }) =>
      remote
        ? fetchAgentInstances(profiles, signal, computerId)
        : fetchAgentInstances(profiles, signal),
    staleTime: 30_000,
    retry: false,
    enabled: profiles.length > 0,
  });
}

/** The always-on mains of one profile, for a device that may not read the instances. */
export function sessionAgentMainsOptions(profile: string, computerId?: ComputerId) {
  return queryOptions({
    queryKey: agentKeys.forComputer(computerId).sessionMains(profile),
    queryFn: async ({ signal }) =>
      (await fetchSessionAgentChoices(null, signal, profile, computerId)).instances,
    staleTime: 30_000,
    retry: false,
  });
}

/** One read per visit: the digest holds still until the operator leaves and it's marked seen. */
export function agentInstanceAwayOptions(ref: AgentInstanceRef, computerId?: ComputerId) {
  return queryOptions({
    queryKey: agentKeys.forComputer(computerId).instanceAway(ref.id),
    queryFn: ({ signal }) => fetchAgentInstanceAway(ref, signal, computerId),
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
  });
}

export function agentInstanceCheckInsOptions(ref: AgentInstanceRef, computerId?: ComputerId) {
  return queryOptions({
    queryKey: agentKeysFor(computerId).instanceCheckIns(ref.id),
    queryFn: ({ signal }) =>
      isRemoteComputerId(computerId)
        ? fetchAgentInstanceCheckIns(ref, CHECK_INS_SHOWN, signal, computerId)
        : fetchAgentInstanceCheckIns(ref, CHECK_INS_SHOWN, signal),
    staleTime: 30_000,
    retry: false,
  });
}

export function proposalKindsOptions(ref: AgentInstanceRef, computerId?: ComputerId) {
  return queryOptions({
    queryKey: agentKeys.forComputer(computerId).proposalKinds(ref.id, ref.profile_name),
    queryFn: ({ signal }) => fetchProposalKinds(ref, signal, computerId),
    retry: false,
    staleTime: 0,
    refetchInterval: 60_000,
  });
}

/** All of today's heartbeats for the Heartbeat page's strip; the hover card keeps its short read. */
export function agentInstanceDayCheckInsOptions(ref: AgentInstanceRef) {
  return queryOptions({
    queryKey: agentKeys.instanceDayCheckIns(ref.id),
    queryFn: ({ signal }) => fetchAgentInstanceCheckIns(ref, CHECK_INS_PER_DAY, signal),
    staleTime: 30_000,
    retry: false,
  });
}

/** Polls a check started by Run it for real or Preview read until the daemon says it finished. */
export function agentInstanceOccurrenceOptions(
  ref: AgentInstanceRef,
  occurrence: string,
  computerId?: ComputerId
) {
  return queryOptions({
    queryKey: agentKeys.forComputer(computerId).instanceOccurrence(ref.id, occurrence),
    queryFn: ({ signal }) =>
      isRemoteComputerId(computerId)
        ? fetchAgentInstanceOccurrence(ref, occurrence, signal, computerId)
        : fetchAgentInstanceOccurrence(ref, occurrence, signal),
    retry: false,
    refetchInterval: query =>
      query.state.data?.state === "finished" || query.state.error ? false : OCCURRENCE_POLL_MS,
  });
}

const REPORTS_SHOWN = 10;

export function agentInstanceReportsOptions(ref: AgentInstanceRef) {
  return queryOptions({
    queryKey: agentKeys.instanceReports(ref.id),
    queryFn: ({ signal }) => fetchAgentInstanceReports(ref, REPORTS_SHOWN, signal),
    staleTime: 30_000,
    retry: false,
  });
}

/** Every report that may not have reached the agent, however old: state is filtered server-side. */
export function agentInstanceIndeterminateReportsOptions(
  ref: AgentInstanceRef,
  computerId?: ComputerId
) {
  return queryOptions({
    queryKey: agentKeys.forComputer(computerId).instanceIndeterminateReports(ref.id),
    queryFn: ({ signal }) =>
      fetchAgentInstanceReports(ref, undefined, signal, "indeterminate", computerId),
    staleTime: 30_000,
    retry: false,
  });
}

/**
 * One shared read per instance of its kept reports, projected live. `agent_instance.updated`
 * marks it stale after a pick, an auto pick or a finished check-in.
 */
export function agentInstanceProjectedReportsOptions(
  ref: AgentInstanceRef,
  computerId?: ComputerId
) {
  return queryOptions({
    queryKey: agentKeys.forComputer(computerId).instanceProjectedReports(ref.id),
    queryFn: ({ signal }) => fetchAgentInstanceProjectedReports(ref, signal, computerId),
    staleTime: 30_000,
    retry: false,
  });
}

/** One check-in's audited tool calls, read when its list opens. */
export function agentInstanceOccurrenceCheckInOptions(
  ref: AgentInstanceRef,
  occurrence: string,
  computerId?: ComputerId
) {
  return queryOptions({
    queryKey: agentKeys.forComputer(computerId).instanceOccurrenceCheckIn(ref.id, occurrence),
    queryFn: ({ signal }) =>
      isRemoteComputerId(computerId)
        ? fetchAgentInstanceOccurrenceCheckIn(ref, occurrence, signal, computerId)
        : fetchAgentInstanceOccurrenceCheckIn(ref, occurrence, signal),
    staleTime: 30_000,
    retry: false,
  });
}

/** One proposed skill with its exact contents (S9); a decision rereads it. */
export function agentSkillReviewOptions(ref: AgentSkillReviewRef) {
  return queryOptions({
    queryKey: agentKeys.forComputer(ref.computerId).skillReview(ref.id, ref.profile),
    queryFn: ({ signal }) => fetchAgentSkillReview(ref, signal),
    staleTime: 30_000,
    // Revert eligibility changes with other reviews and the skill on disk: reread on focus.
    refetchOnWindowFocus: "always",
    retry: false,
  });
}

async function fetchAgentTeam(workspace: string, profile: string, signal: AbortSignal) {
  const agents: AgentTeamItem[] = [];
  let cursor: string | undefined;
  do {
    const page = await fetchAgentCatalog(
      {
        group: "agent",
        limit: GROUPED_CATALOG_PAGE,
        profile,
        ...(workspace ? { workspace } : {}),
        ...(cursor ? { cursor } : {}),
      },
      signal
    );
    const rows = new Map(
      (page.agents ?? []).map(row => [row.agent.definition_digest, row.sessions])
    );
    agents.push(
      ...(page.items ?? []).map(item => {
        const sessions = rows.get(item.definition_digest);
        return sessions ? { ...item, sessions } : item;
      })
    );
    cursor = page.page.has_more ? page.page.next_cursor : undefined;
  } while (cursor);
  return agents;
}

async function fetchAlwaysOnAgents(workspace: string, profile: string, signal: AbortSignal) {
  const agents = await fetchAgentTeam(workspace, profile, signal);
  return agents.filter(agent => agent.kind === "always_on");
}

/** Every agent of a scope, one per definition, across pages; the page filters and counts them. */
export function agentTeamOptions(workspace: string, profile = "default", enabled = true) {
  return queryOptions({
    queryKey: agentKeys.team(workspace, profile),
    queryFn: ({ signal }) => fetchAgentTeam(workspace, profile, signal),
    staleTime: 5_000,
    enabled,
  });
}

/** Activity rolls up by day, so a read stays good for a while. */
export function agentActivityOptions(
  name: string,
  days: number,
  workspace?: string | null,
  profile = "default",
  enabled = true
) {
  return queryOptions({
    queryKey: agentKeys.activity(name, days, workspace, profile),
    queryFn: ({ signal }) => fetchAgentActivity(name, { days, workspace, profile }, signal),
    staleTime: 60_000,
    retry: false,
    enabled: enabled && !!name,
  });
}

/** The always-on agents a scope resolves; `""` reads the User scope. */
export function alwaysOnAgentsOptions(workspace: string, profile = "default", enabled = true) {
  return queryOptions({
    queryKey: agentKeys.alwaysOnCatalog(workspace, profile),
    queryFn: ({ signal }) => fetchAlwaysOnAgents(workspace, profile, signal),
    staleTime: 5_000,
    enabled,
  });
}

export function agentCatalogOptions(workspace: string, filters: AgentCatalogStableFilter = {}) {
  const normalizedFilters = normalizeAgentCatalogFilter(filters);
  const queryKey = agentKeys.catalog(workspace, normalizedFilters);
  return infiniteQueryOptions({
    queryKey,
    queryFn: ({ pageParam, signal }) =>
      fetchAgentCatalog(agentCatalogRequest(workspace, normalizedFilters, pageParam), signal),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: lastPage => (lastPage.page.has_more ? lastPage.page.next_cursor : undefined),
    placeholderData: (previousData, previousQuery) =>
      keepCatalogAcrossSearch(previousData, previousQuery?.queryKey, queryKey),
    staleTime: 5_000,
  });
}

/** Every project's agents plus User's for one profile, narrowed by the Project filter. */
export function agentAggregateOptions(
  workspaceIds: readonly string[],
  filters: AgentCatalogStableFilter = {}
) {
  const normalizedFilters = normalizeAgentCatalogFilter(filters);
  const ids = [...new Set(workspaceIds)].sort();
  const queryKey = agentKeys.aggregate(ids, normalizedFilters);
  return infiniteQueryOptions({
    queryKey,
    queryFn: ({ pageParam, signal }) =>
      fetchAgentAggregate(
        {
          ...normalizedFilters,
          ...(ids.length > 0 ? { workspace_ids: ids } : {}),
          ...(pageParam ? { cursor: pageParam } : {}),
        },
        signal
      ),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: lastPage => (lastPage.page.has_more ? lastPage.page.next_cursor : undefined),
    placeholderData: (previousData, previousQuery) =>
      keepCatalogAcrossSearch(previousData, previousQuery?.queryKey, queryKey),
    staleTime: 5_000,
  });
}

export function agentsListOptions(
  workspace?: string | null,
  profile = "default",
  computerId: ComputerId = LOCAL_COMPUTER_ID
) {
  const keys = agentKeys.forComputer(computerId);
  return queryOptions({
    queryKey: keys.list(workspace, profile),
    queryFn: ({ signal }) =>
      isRemoteComputerId(computerId)
        ? fetchAgents(workspace, signal, profile, computerId)
        : fetchAgents(workspace, signal, profile),
    staleTime: 60_000,
  });
}

export function agentDetailOptions(name: string, workspace?: string | null, profile = "default") {
  return queryOptions({
    queryKey: agentKeys.detail(name, workspace, profile),
    queryFn: ({ signal }) => fetchAgent(name, workspace, signal, profile),
    staleTime: 60_000,
    enabled: !!name,
  });
}

export function agentSoulOptions(name: string, workspace?: string | null, profile = "default") {
  return queryOptions({
    queryKey: agentKeys.soul(name, workspace, profile),
    queryFn: ({ signal }) => fetchAgentSoul(name, workspace, signal, profile),
    staleTime: 30_000,
    enabled: !!name,
  });
}

export function agentSoulHistoryOptions(
  name: string,
  workspace?: string | null,
  profile = "default"
) {
  return queryOptions({
    queryKey: agentKeys.soulHistory(name, workspace, profile),
    queryFn: ({ signal }) => fetchAgentSoulHistory(name, workspace, signal, profile),
    staleTime: 30_000,
    enabled: !!name,
  });
}

export function agentMemoryOptions(name: string, workspace?: string | null, profile = "default") {
  return queryOptions({
    queryKey: agentKeys.memory(name, workspace, profile),
    queryFn: ({ signal }) => fetchAgentMemory(name, workspace, signal, profile),
    staleTime: 30_000,
    enabled: !!name,
  });
}

export function agentMemoryArchiveOptions(name: string, workspace: string | null, profile: string) {
  return queryOptions({
    queryKey: [...agentKeys.memory(name, workspace, profile), "archive"],
    queryFn: ({ signal }) => fetchAgentArchive(name, workspace, profile, signal),
    staleTime: 30_000,
  });
}

export function agentMemoryHistoryOptions(
  name: string,
  workspace?: string | null,
  profile = "default"
) {
  return queryOptions({
    queryKey: agentKeys.memoryHistory(name, workspace, profile),
    queryFn: ({ signal }) => fetchAgentMemoryHistory(name, workspace, signal, profile),
    staleTime: 30_000,
    enabled: !!name,
  });
}

export function agentToolsOptions(name: string, workspace?: string | null, profile = "default") {
  return queryOptions({
    queryKey: agentKeys.tools(name, workspace, profile),
    queryFn: ({ signal }) => fetchAgentTools(name, workspace, signal, profile),
    staleTime: 60_000,
    retry: false,
  });
}

export function agentHeartbeatOptions(
  name: string,
  workspace?: string | null,
  profile = "default",
  computerId?: ComputerId
) {
  return queryOptions({
    queryKey: agentKeys.forComputer(computerId).heartbeat(name, workspace, profile),
    queryFn: ({ signal }) =>
      isRemoteComputerId(computerId)
        ? fetchAgentHeartbeat(name, workspace, signal, profile, computerId)
        : fetchAgentHeartbeat(name, workspace, signal, profile),
    staleTime: 30_000,
    enabled: !!name,
  });
}

export function agentHeartbeatHistoryOptions(
  name: string,
  workspace?: string | null,
  profile = "default"
) {
  return queryOptions({
    queryKey: agentKeys.heartbeatHistory(name, workspace, profile),
    queryFn: ({ signal }) => fetchAgentHeartbeatHistory(name, workspace, signal, profile),
    staleTime: 30_000,
    enabled: !!name,
  });
}

export function agentHeartbeatSourcesOptions(
  name: string,
  workspace?: string | null,
  profile = "default",
  computerId?: ComputerId
) {
  return queryOptions({
    queryKey: agentKeys.forComputer(computerId).heartbeatSources(name, workspace, profile),
    queryFn: ({ signal }) =>
      isRemoteComputerId(computerId)
        ? fetchAgentHeartbeatSources(name, workspace, signal, profile, computerId)
        : fetchAgentHeartbeatSources(name, workspace, signal, profile),
    staleTime: 30_000,
    enabled: !!name,
  });
}

export function agentHeartbeatStatusOptions(
  name: string,
  options: FetchAgentHeartbeatStatusParams = {}
) {
  const scopedOptions = { ...options, profile: options.profile ?? "default" };
  return queryOptions({
    queryKey: agentKeys.heartbeatStatus(name, scopedOptions),
    queryFn: ({ signal }) => fetchAgentHeartbeatStatus(name, scopedOptions, signal),
    staleTime: HEARTBEAT_STATUS_FRESHNESS_MS,
    refetchInterval: options.sessionId ? HEARTBEAT_STATUS_FRESHNESS_MS : false,
    enabled: !!name,
  });
}

export function agentActivityBatchOptions(
  items: { name: string; workspaces: string[] }[],
  days: number,
  profile = "default"
) {
  return queryOptions({
    queryKey: agentKeys.activityBatch(items, days, profile),
    queryFn: ({ signal }) => fetchAgentActivityBatch({ items, days }, profile, signal),
    staleTime: 60_000,
    retry: false,
    enabled: items.length > 0,
  });
}
export { automaticDecisionOptions, agentAskRulesOptions } from "./agent-decision-options";
export { agentDayCardsOptions } from "./agent-day-card-options";
