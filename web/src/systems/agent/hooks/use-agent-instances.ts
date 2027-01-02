import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { useAgentWindowScope } from "./use-agent-window-scope";
import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { settleInstanceSeen } from "@/systems/session";
import { caseKeys } from "@/systems/cases";
import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { notifyUser } from "@/lib/user-feedback";
import {
  isArchived,
  useProfilePerProfileScope,
  useProfileReadScope,
  useProfiles,
} from "@/systems/profiles";

import {
  archiveAgentInstance,
  createAgentInstance,
  ensureAgentInstanceMain,
  pauseAgentInstance,
  markAgentInstanceSeen,
  resumeAgentInstance,
  runAgentInstanceCheck,
  unarchiveAgentInstance,
  type AgentInstanceRef,
  type AgentInstancesRead,
} from "../adapters/agent-instance-api";
import { REMOTE_SCOPE_DENIED_CODE } from "../adapters/agent-api";
import { AgentInstanceApiError } from "../adapters/agent-instance-error";
import {
  agentInstancesOptions,
  alwaysOnAgentsOptions,
  agentTeamOptions,
} from "../lib/query-options";
import { resumeInOrder } from "../lib/agent-instance-resume";
import { agentKeys } from "../lib/query-keys";
import { agentInstanceCapacity, agentInstanceHoldsSlot } from "../lib/agent-instance";
import type {
  AgentPayload,
  AgentInstancePayload,
  AgentInstanceWirePayload,
  CreateAgentInstanceParams,
} from "../types";

const NO_INSTANCES: readonly AgentInstancePayload[] = [];
const NO_PROFILES: readonly string[] = [];

/**
 * Merges one instance into every view that holds it; an unknown id rereads, since order is the
 * server's. A row that took or gave back a slot rereads too, because the count is the server's.
 */
export function applyAgentInstanceUpdate(
  queryClient: QueryClient,
  next: AgentInstanceWirePayload,
  computerId?: ComputerId
) {
  let known = false;
  let slotMoved = false;
  queryClient.setQueriesData<AgentInstancesRead>(
    { queryKey: agentKeys.forComputer(computerId).instanceLists() },
    current => {
      const held = current?.instances.find(instance => instance.id === next.id);
      if (!current || !held) return current;
      known = true;
      slotMoved ||= agentInstanceHoldsSlot(held) !== agentInstanceHoldsSlot(next);
      const updated = { ...next, profile_name: held.profile_name };
      return {
        ...current,
        instances: current.instances.map(row => (row.id === next.id ? updated : row)),
      };
    }
  );
  if (!known || slotMoved) void invalidateAgentInstances(queryClient, computerId);
}

/**
 * An instance changed: a pick, an auto pick or a finished check-in. Its reports, check-ins and day
 * cards are reread where something shows them, so a transcript report shows its live pick state. The answer
 * waits for the reports alone, because their rows offer the actions.
 */
export function invalidateAgentInstanceReads(
  queryClient: QueryClient,
  id: string,
  computerId?: ComputerId
): Promise<void> {
  void queryClient.invalidateQueries({
    queryKey: agentKeys.forComputer(computerId).instanceCheckIns(id),
  });
  void queryClient.invalidateQueries({
    queryKey: agentKeys.forComputer(computerId).dayCardReads(id),
  });
  void queryClient.invalidateQueries({ queryKey: caseKeys.quiet() });
  return queryClient.invalidateQueries({
    queryKey: agentKeys.forComputer(computerId).instanceReports(id),
  });
}

export function invalidateAgentInstances(queryClient: QueryClient, computerId?: ComputerId) {
  return queryClient.invalidateQueries({
    queryKey: agentKeys.forComputer(computerId).instanceLists(),
  });
}

/** Where the profile list behind an instance read stands: answered, failed, or still loading. */
interface ProfileListState {
  settled: boolean;
  failed: boolean;
}

/**
 * Whether an instance read settled or failed. An empty profile list settles it only once that
 * list answered or failed; a failed list, like a failed read, leaves "no instances" unknown.
 */
function instancesReadState(
  query: { isPending: boolean; isError: boolean; data: unknown },
  {
    enabled,
    empty,
    profileList,
  }: { enabled: boolean; empty: boolean; profileList: ProfileListState }
) {
  const unread = query.data === undefined;
  return {
    settled: !enabled || !query.isPending || (empty && profileList.settled),
    failed: enabled && unread && (query.isError || (empty && profileList.failed)),
  };
}

function remoteProfileListState(profiles: { data: unknown; isError: boolean }): ProfileListState {
  const answered = profiles.data !== undefined;
  return { settled: answered || profiles.isError, failed: !answered && profiles.isError };
}

type RemoteProfilesRead = ReturnType<typeof useProfiles>;
type LocalProfilesRead = ReturnType<typeof useProfilePerProfileScope>;

/**
 * The profile names an instance read covers. An archived profile refuses the instance read, as the
 * local selection already skips it.
 */
function instanceProfileNames(
  remote: boolean,
  remoteProfiles: RemoteProfilesRead,
  localNames: LocalProfilesRead["names"]
) {
  if (!remote) return localNames;
  return (remoteProfiles.data ?? []).flatMap(row => (isArchived(row) ? [] : [row.name]));
}

/** Whether the profile list behind an instance read settled, failed, or is rereading. */
function instanceProfileListState(
  remote: boolean,
  remoteProfiles: RemoteProfilesRead,
  local: LocalProfilesRead
): ProfileListState & { fetching: boolean } {
  if (remote) {
    return { ...remoteProfileListState(remoteProfiles), fetching: remoteProfiles.isFetching };
  }
  return { settled: !local.listPending, failed: local.listFailed, fetching: local.listFetching };
}

/** Rereads what a failed instance read needs: a failed profile list first, else the instances. */
function retryInstancesRead(input: {
  remote: boolean;
  remoteProfiles: RemoteProfilesRead;
  local: LocalProfilesRead;
  refetchInstances: () => unknown;
  queryClient: QueryClient;
  computerId?: ComputerId;
}) {
  const { remote, remoteProfiles, local, queryClient, computerId } = input;
  if (remote && remoteProfiles.isError) {
    // The instances read needs the list's names first. When the list already had names, they
    // may come back the same, so the failed instances read rereads too.
    const hadNames = remoteProfiles.data !== undefined;
    void remoteProfiles.refetch().then(result => {
      if (hadNames && result.isSuccess) void invalidateAgentInstances(queryClient, computerId);
    });
  } else if (!remote && local.listFailed) local.retryList();
  else void input.refetchInstances();
}

/**
 * The read a retry hold belongs to: the local profile view, or a remote computer whatever its
 * profile names, so a hold never carries into another view's or computer's read.
 */
function instanceReadScopeKey(
  remote: boolean,
  computerId: ComputerId | undefined,
  localKey: string
) {
  return remote ? `remote:${computerId ?? ""}` : `local:${localKey}`;
}

function useAgentInstancesRead(computerId?: ComputerId, enabled = true) {
  const queryClient = useQueryClient();
  const remote = isRemoteComputerId(computerId);
  const local = useProfilePerProfileScope();
  // The scope a failed read's retry armed the hold for, or null.
  const [retrying, setRetrying] = useState<string | null>(null);
  const remoteProfiles = useProfiles(enabled && remote, remote ? computerId : undefined);
  const names = instanceProfileNames(remote, remoteProfiles, local.names);
  const query = useQuery({
    ...agentInstancesOptions(remote ? "remote-all" : local.key, names, computerId),
    enabled: enabled && names.length > 0,
  });
  const profileList = instanceProfileListState(remote, remoteProfiles, local);
  const state = instancesReadState(query, { enabled, empty: names.length === 0, profileList });
  // A retry keeps the failure until its rereads answer: the profile list's new names give the
  // instances a new, pending key, and a settled-then-pending read would drop the surface showing
  // the failure and its focused Retry.
  const inFlight = query.isFetching || profileList.fetching;
  // The hold ends once the retry's rereads stop, whether they recovered or failed again, and holds
  // only the scope it was armed for, so another profile's or computer's pending read never
  // inherits an old failure.
  const scope = instanceReadScopeKey(remote, computerId, local.key);
  if (retrying !== null && !(enabled && inFlight)) setRetrying(null);
  const holding = retrying === scope && enabled && inFlight && !state.failed;
  return {
    query,
    names,
    settled: state.settled || holding,
    failed: state.failed || holding,
    retry: () => {
      // Only a failed read arms the hold: a partial read's agents and unread profiles stay cached
      // through the reread, so its retry must not hide them behind a failure. A repeated click
      // keeps an armed hold until the rereads stop.
      setRetrying(held => (state.failed ? scope : held));
      retryInstancesRead({
        remote,
        remoteProfiles,
        local,
        refetchInstances: () => query.refetch(),
        queryClient,
        computerId,
      });
    },
  };
}

/**
 * The instances with whether their read has settled: answered, failed, or never enabled. Surfaces
 * that act on an instance's profile wait for this rather than treating "not loaded" as "none".
 * `failed` is true while a failed read (the profile list or the instances) left no instances: the
 * empty list then means "unknown", never "none".
 */
export function useAgentInstancesState(
  computerId?: ComputerId,
  enabled = true
): {
  instances: readonly AgentInstancePayload[];
  settled: boolean;
  failed: boolean;
  /** The read failed because this device may operate sessions but not read the agents. */
  refused: boolean;
  /** Profiles the read asks for; a profile outside them has unknown instances. */
  readProfiles: readonly string[];
  /** Profiles the last read could not reach; their instances are unknown. */
  unreadProfiles: readonly string[];
  /** Reads a failed list again. */
  retry: () => void;
} {
  const { query, names, settled, failed, retry } = useAgentInstancesRead(computerId, enabled);
  return {
    instances: query.data?.instances ?? NO_INSTANCES,
    settled,
    failed,
    refused:
      query.error instanceof AgentInstanceApiError && query.error.code === REMOTE_SCOPE_DENIED_CODE,
    retry,
    readProfiles: names,
    unreadProfiles: query.data?.unreadProfiles ?? NO_PROFILES,
  };
}

/** Every always-on instance of the active view (or owning remote computer); no route behind it yet reads as none. */
export function useAgentInstances(
  computerId?: ComputerId,
  enabled = true
): readonly AgentInstancePayload[] {
  return useAgentInstancesRead(computerId, enabled).query.data?.instances ?? NO_INSTANCES;
}

/**
 * The slots of the profile a new instance would land in, as the daemon reports them. `profile`
 * names another one, e.g. the profile a duplicate's copy lands in.
 */
export function useAgentInstanceCapacity(profile?: string, enabled = true) {
  const { destination } = useProfilePerProfileScope();
  return agentInstanceCapacity(
    useAgentInstancesRead(undefined, enabled).query.data?.capacity[profile ?? destination]
  );
}

/** The always-on agents a scope can start; `""` is Global. Reads only while a picker is open. */
export function useAlwaysOnAgents(workspaceId: string, enabled: boolean) {
  const { destination } = useProfileReadScope();
  return useQuery(alwaysOnAgentsOptions(workspaceId, destination, enabled));
}

/** `failure` null leaves the error to a caller that says so in place. */
function useInstanceMutation<TInput, TResult>(
  run: (input: TInput) => Promise<TResult>,
  failure: string | null,
  computerId?: ComputerId
) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: run,
    onError: error => {
      if (failure === null) return;
      notifyUser({ message: error instanceof Error ? error.message : failure, tone: "error" });
    },
    onSettled: () => invalidateAgentInstances(queryClient, computerId),
  });
}

export function useCreateAgentInstance() {
  const queryClient = useQueryClient();
  const { destination } = useProfilePerProfileScope();
  return useMutation({
    /** `profile` starts it in a profile other than the acting one, e.g. a duplicate's source's. */
    mutationFn: ({ profile, ...params }: CreateAgentInstanceParams & { profile?: string }) =>
      createAgentInstance(params, profile ?? destination),
    onSettled: () => invalidateAgentInstances(queryClient),
  });
}

export function useAgentInstanceActions(computerId?: ComputerId) {
  const locale = useLocale();

  const { destination } = useProfilePerProfileScope();
  const queryClient = useQueryClient();
  /** The open views show the answer at once, before the lists reread. */
  const shown = async (answer: Promise<AgentInstanceWirePayload>) => {
    const next = await answer;
    applyAgentInstanceUpdate(queryClient, next, computerId);
    return next;
  };
  const pause = useInstanceMutation(
    (instance: AgentInstanceRef) =>
      shown(computerId ? pauseAgentInstance(instance, computerId) : pauseAgentInstance(instance)),
    m.agent_failed_to_pause_this_agent_9({}, { locale }),
    computerId
  );
  const resume = useInstanceMutation(
    (instance: AgentInstanceRef) =>
      shown(computerId ? resumeAgentInstance(instance, computerId) : resumeAgentInstance(instance)),
    m.agent_failed_to_resume_this_agent_9({}, { locale }),
    computerId
  );
  const archive = useInstanceMutation(
    (instance: AgentInstanceRef) =>
      computerId ? archiveAgentInstance(instance, computerId) : archiveAgentInstance(instance),
    m.agent_failed_to_archive_this_agent_9({}, { locale }),
    computerId
  );
  const unarchive = useMutation({
    mutationFn: (instance: AgentInstanceRef) =>
      computerId ? unarchiveAgentInstance(instance, computerId) : unarchiveAgentInstance(instance),
    onError: error => {
      const message =
        error instanceof AgentInstanceApiError && error.code === "agent_instance_conflict"
          ? error.message ||
            m.agent_another_active_instance_of_this_agent_already_exists({}, { locale })
          : error instanceof Error
            ? error.message
            : m.agent_failed_to_restore_this_agent_9({}, { locale });
      notifyUser({ message, tone: "error" });
    },
    onSettled: () => invalidateAgentInstances(queryClient, computerId),
  });
  const checkNow = useInstanceMutation(
    (instance: AgentInstanceRef) =>
      computerId
        ? runAgentInstanceCheck(instance, false, computerId)
        : runAgentInstanceCheck(instance, false),
    m.agent_failed_to_run_a_check_for_this_agent({}, { locale }),
    computerId
  );
  const add = useInstanceMutation(
    (params: CreateAgentInstanceParams) => createAgentInstance(params, destination),
    m.agent_failed_to_start_this_agent_9({}, { locale })
  );
  const ensureMain = useInstanceMutation(
    (instance: AgentInstanceRef) =>
      computerId
        ? ensureAgentInstanceMain(instance, computerId)
        : ensureAgentInstanceMain(instance),
    m.agent_failed_to_open_this_agent_9({}, { locale }),
    computerId
  );
  return {
    pause: pause.mutate,
    pauseAsync: pause.mutateAsync,
    resume: resume.mutate,
    resumeAsync: resume.mutateAsync,
    archive: archive.mutate,
    archiveAsync: archive.mutateAsync,
    unarchive: unarchive.mutate,
    unarchiveAsync: unarchive.mutateAsync,
    checkNow: checkNow.mutate,
    checkNowAsync: checkNow.mutateAsync,
    add: add.mutate,
    ensureMain: ensureMain.mutateAsync,
  };
}

/**
 * Resume one or several instances, in order, with the pending and failed states a caller shows
 * in place. Every resume is attempted; a refusal fails with `AgentResumeError`, naming each
 * agent that stayed paused. `inline` drops the toast for a caller that shows the failure itself.
 */
export function useResumeAgentInstances({
  inline = false,
  computerId,
}: { inline?: boolean; computerId?: ComputerId } = {}) {
  const locale = useLocale();

  const queryClient = useQueryClient();
  return useInstanceMutation(
    (instances: readonly AgentInstancePayload[]) =>
      // Each resumed agent moves in every open view at once, before the lists reread.
      resumeInOrder(instances, async instance =>
        applyAgentInstanceUpdate(
          queryClient,
          await (computerId
            ? resumeAgentInstance(instance, computerId)
            : resumeAgentInstance(instance)),
          computerId
        )
      ),
    inline ? null : m.agent_failed_to_resume_this_agent_9({}, { locale }),
    computerId
  );
}

/** Instances must belong to the same profile and resolved definition as the open agent. */
export function useAgentDefinitionInstances(agent: AgentPayload) {
  const { destination } = useProfileReadScope();
  const { workspace } = useAgentWindowScope();
  const { data: team } = useQuery(agentTeamOptions("", destination));
  const scopes = team?.find(
    item => item.name === agent.name && item.definition_digest === agent.definition_digest
  )?.scopes ?? [workspace || "@user"];
  const ownedScopes = new Set(scopes);
  return useAgentInstances().filter(
    instance =>
      instance.profile_name === destination &&
      instance.agent_name === agent.name &&
      ownedScopes.has(instance.workspace_id || "@user")
  );
}

export function useAgentInstanceInScope(name: string, workspace: string | null) {
  const { destination } = useProfileReadScope();
  return useAgentInstances().find(
    instance =>
      instance.agent_name === name &&
      instance.profile_name === destination &&
      instance.workspace_id === (workspace === "@user" ? "" : (workspace ?? ""))
  );
}

export function useMarkAgentInstanceSeen(computerId?: ComputerId) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (instance: AgentInstancePayload) =>
      computerId ? markAgentInstanceSeen(instance, computerId) : markAgentInstanceSeen(instance),
    onError: error => notifyUser({ message: error.message, tone: "error" }),
    onSuccess: async (_, instance) => {
      void invalidateAgentInstanceReads(queryClient, instance.id, computerId);
      queryClient.setQueriesData<AgentInstancesRead>(
        { queryKey: agentKeys.forComputer(computerId).instanceLists() },
        current =>
          current && {
            ...current,
            instances: current.instances.map(row =>
              row.id === instance.id ? { ...row, attention_dismissible: false } : row
            ),
          }
      );
      await settleInstanceSeen(queryClient, {
        computerId,
        workspaceId: instance.workspace_id || "@user",
        sessionId: instance.main_session_id,
      });
    },
  });
}
