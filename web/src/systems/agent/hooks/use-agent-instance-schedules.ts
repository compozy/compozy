import { toast } from "@compozy/ui";

import {
  useAutomationJobs,
  useCreateAutomationJob,
  useDeleteAutomationJob,
  useUpdateAutomationJob,
  type AutomationJob,
} from "@/systems/automation";

import {
  createJobRequestFromScheduleDraft,
  updateJobRequestFromScheduleDraft,
  type AgentScheduleDraft,
} from "../lib/agent-schedule-draft";
import type { AgentInstancePayload } from "../types";

/** Lists and mutates scheduled `agent_instance` jobs bound to one always-on instance. */
export function useAgentInstanceSchedules(
  agentName: string,
  instance: AgentInstancePayload | null
) {
  const scope = instance?.workspace_id ? ("workspace" as const) : ("global" as const);
  const query = useAutomationJobs(
    {
      target: "agent_instance",
      agent_name: agentName,
      scope,
      ...(instance?.workspace_id ? { workspace_id: instance.workspace_id } : {}),
    },
    { enabled: Boolean(instance) }
  );
  const createMutation = useCreateAutomationJob();
  const updateMutation = useUpdateAutomationJob();
  const deleteMutation = useDeleteAutomationJob();

  const jobs = (query.jobs ?? []).filter(
    job =>
      job.target_kind === "agent_instance" &&
      job.agent_name === agentName &&
      (instance?.workspace_id
        ? job.scope === "workspace" && job.workspace_id === instance.workspace_id
        : job.scope === "global")
  );

  const create = async (draft: AgentScheduleDraft) => {
    if (!instance) return null;
    const body = createJobRequestFromScheduleDraft(draft, agentName, instance);
    const created = await createMutation.mutateAsync(body);
    toast.success(`Added schedule ${created.name}`);
    return created;
  };

  const update = async (job: AutomationJob, draft: AgentScheduleDraft) => {
    if (!instance) return null;
    const updated = await updateMutation.mutateAsync({
      id: job.id,
      profile: job.profile_name || instance.profile_name,
      data: updateJobRequestFromScheduleDraft(draft),
    });
    toast.success(`Updated schedule ${updated.name}`);
    return updated;
  };

  const toggleEnabled = async (job: AutomationJob, enabled: boolean) => {
    if (!instance) return;
    await updateMutation.mutateAsync({
      id: job.id,
      profile: job.profile_name || instance.profile_name,
      data: { enabled },
    });
  };

  const remove = async (job: AutomationJob) => {
    if (!instance) return;
    await deleteMutation.mutateAsync({
      id: job.id,
      profile: job.profile_name || instance.profile_name,
    });
    toast.message(`Deleted schedule ${job.name}`);
  };

  return {
    jobs,
    isLoading: query.isLoading,
    isError: query.isError,
    refetch: () => void query.refetch(),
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
