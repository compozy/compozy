import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/agent_editors";
import { useInfiniteQuery } from "@tanstack/react-query";

import { toast } from "@compozy/ui";

import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import {
  automationJobsListOptions,
  automationTriggersListOptions,
  useAutomationTimeZone,
  useCreateAutomationJob,
  useDeleteAutomationJob,
  useUpdateAutomationJob,
  type AutomationJob,
  type AutomationTrigger,
} from "@/systems/automation";

import {
  createJobRequestFromScheduleDraft,
  updateJobRequestFromScheduleDraft,
  type AgentScheduleDraft,
} from "../lib/agent-schedule-draft";
import type { AgentInstancePayload } from "../types";

/** Lists and mutates scheduled `agent_instance` jobs strictly bound to one instance's profile and computer. */
export function useAgentInstanceSchedules(
  agentName: string,
  instance: AgentInstancePayload | null,
  computerId: ComputerId = LOCAL_COMPUTER_ID
) {
  const target = {
    instance,
    computerId,
    scope: instance?.workspace_id ? ("workspace" as const) : ("global" as const),
    expectedAgent: instance?.agent_name || agentName,
    instanceProfile: instance?.profile_name || "",
  };
  const jobs = useScheduledJobs(target);
  const events = useScheduledEvents(target);
  const actions = useScheduleActions(target);
  const timeZone = useAutomationTimeZone(computerId);
  return { ...jobs, ...events, ...actions, timeZone };
}

interface ScheduleTarget {
  instance: AgentInstancePayload | null;
  computerId: ComputerId;
  scope: "workspace" | "global";
  expectedAgent: string;
  instanceProfile: string;
}

function matchesSchedule(
  job: AutomationJob,
  { expectedAgent, instance, instanceProfile }: ScheduleTarget
) {
  return (
    job.target_kind === "agent_instance" &&
    job.agent_name === expectedAgent &&
    (instance?.workspace_id
      ? job.scope === "workspace" && job.workspace_id === instance.workspace_id
      : job.scope === "global") &&
    (!instanceProfile || !job.profile_name || job.profile_name === instanceProfile)
  );
}

function useScheduledJobs(target: ScheduleTarget) {
  const { instance, computerId, expectedAgent, instanceProfile, scope } = target;
  const query = useInfiniteQuery({
    ...automationJobsListOptions(
      instance
        ? {
            target: "agent_instance",
            agent_name: expectedAgent,
            scope,
            ...(instance.workspace_id ? { workspace_id: instance.workspace_id } : {}),
            ...(instanceProfile ? { profile: instanceProfile } : {}),
          }
        : {},
      computerId
    ),
    enabled: Boolean(instance),
  });
  const jobs = (query.data?.pages.flatMap(page => page.jobs) ?? []).filter(job =>
    matchesSchedule(job, target)
  );
  return {
    jobs,
    isLoading: query.isLoading,
    isError: query.isError,
    hasNextPage: Boolean(query.hasNextPage),
    isFetchingNextPage: query.isFetchingNextPage,
    loadMore: () => void query.fetchNextPage(),
    refetch: () => void query.refetch(),
  };
}

function matchesEvent(
  event: AutomationTrigger,
  { expectedAgent, instanceProfile, scope, instance }: ScheduleTarget
) {
  return (
    event.target_kind === "agent_instance" &&
    event.agent_name === expectedAgent &&
    event.profile_name === instanceProfile &&
    event.scope === scope &&
    (event.workspace_id ?? "") === (instance?.workspace_id ?? "")
  );
}

function useScheduledEvents(target: ScheduleTarget) {
  const { instance, computerId, expectedAgent, instanceProfile, scope } = target;
  const canReadEvents = Boolean(instance) && !isRemoteComputerId(computerId);
  const events = useInfiniteQuery({
    ...automationTriggersListOptions({
      agent_name: expectedAgent,
      target: "agent_instance",
      scope,
      profile: instanceProfile,
      ...(instance?.workspace_id ? { workspace_id: instance.workspace_id } : {}),
    }),
    enabled: canReadEvents,
  });
  return {
    events: canReadEvents
      ? (events.data?.pages.flatMap(page => page.triggers) ?? []).filter(event =>
          matchesEvent(event, target)
        )
      : [],
    eventError: canReadEvents && events.isError,
    retryEvents: () => void events.refetch(),
    hasMoreEvents: canReadEvents && events.hasNextPage,
    loadingEvents: events.isFetchingNextPage,
    loadMoreEvents: () => void events.fetchNextPage(),
  };
}

function useScheduleActions({
  instance,
  computerId,
  expectedAgent,
  instanceProfile,
}: ScheduleTarget) {
  const locale = useLocale();
  const remoteScope = isRemoteComputerId(computerId) ? { computerId } : {};
  const jobTarget = (job: AutomationJob) => ({
    id: job.id,
    profile: job.profile_name || instanceProfile || "default",
    ...remoteScope,
  });
  const createMutation = useCreateAutomationJob();
  const updateMutation = useUpdateAutomationJob();
  const deleteMutation = useDeleteAutomationJob();
  const create = async (draft: AgentScheduleDraft) => {
    if (!instance) return null;
    const body = createJobRequestFromScheduleDraft(draft, expectedAgent, instance);
    const created = await createMutation.mutateAsync({
      ...body,
      ...(instanceProfile ? { profile: instanceProfile } : {}),
      ...remoteScope,
    });
    toast.success(m.agent_editors_added_schedule_name({ name: created.name }, { locale }));
    return created;
  };

  const update = async (job: AutomationJob, draft: AgentScheduleDraft) => {
    if (!instance) return null;
    const updated = await updateMutation.mutateAsync({
      ...jobTarget(job),
      data: updateJobRequestFromScheduleDraft(draft),
    });
    toast.success(m.agent_editors_updated_schedule_name({ name: updated.name }, { locale }));
    return updated;
  };

  const toggleEnabled = async (job: AutomationJob, enabled: boolean) => {
    if (!instance) return;
    await updateMutation.mutateAsync({
      ...jobTarget(job),
      data: { enabled },
    });
  };

  const remove = async (job: AutomationJob) => {
    if (!instance) return;
    await deleteMutation.mutateAsync(jobTarget(job));
    toast.message(m.agent_editors_deleted_schedule_name({ name: job.name }, { locale }));
  };

  return {
    saving: createMutation.isPending || updateMutation.isPending,
    deleting: deleteMutation.isPending,
    togglingId: updateMutation.isPending ? (updateMutation.variables?.id ?? null) : null,
    create,
    update,
    toggleEnabled,
    remove,
  };
}

export type AgentInstanceSchedulesModel = ReturnType<typeof useAgentInstanceSchedules>;
