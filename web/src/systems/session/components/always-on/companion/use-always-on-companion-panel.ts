import { useInfiniteQuery, useQueries, useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import {
  agentInstanceBinding,
  agentInstanceCheckInsOptions,
  agentInstanceDefinitionGone,
  agentInstanceOccurrenceOptions,
  agentInstanceProjectedReportsOptions,
  agentKeys,
  agentMemoryOptions,
  agentSkillReviewOptions,
  agentToolsOptions,
  checkInReason,
  formatRelativeClock,
  isMemoryRule,
  parseMemoryFile,
  proposalDispositionFailure,
  proposalPickFailure,
  runAgentInstanceReadPreview,
  useAgentInstanceActions,
  useProposalDispositions,
  useProposalPick,
  type AgentInstancePayload,
  type RunReadPreviewParams,
  type UnsatisfiedRead,
} from "@/systems/agent";
import {
  automationJobsListOptions,
  useUpdateAutomationJob,
  type AutomationJob,
} from "@/systems/automation";

import {
  extractCompanionProposals,
  extractCompanionSkillReviews,
  groupConnectedMcpServers,
  type CompanionProposalItem,
  type CompanionReadPreviewState,
} from "./always-on-companion-types";

const NO_INSTANCE = { id: "", profile_name: "" };
const EMPTY_UNSATISFIED_READS: readonly UnsatisfiedRead[] = [];

export function useAlwaysOnCompanionPanel({
  instance,
  archived = false,
  computerId,
}: {
  instance: AgentInstancePayload | null;
  archived?: boolean;
  computerId: ComputerId;
}) {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const remote = isRemoteComputerId(computerId);
  const ref = instance ?? NO_INSTANCE;
  const activeInstance = Boolean(instance);

  const reportsQuery = useQuery({
    ...agentInstanceProjectedReportsOptions(ref, computerId),
    enabled: activeInstance,
  });
  const checkInsQuery = useQuery({
    ...agentInstanceCheckInsOptions(ref, computerId),
    enabled: activeInstance,
  });
  const jobsQuery = useInfiniteQuery({
    ...automationJobsListOptions(
      instance
        ? {
            target: "agent_instance",
            agent_name: instance.agent_name,
            ...(instance.workspace_id
              ? { scope: "workspace", workspace_id: instance.workspace_id }
              : { scope: "global" }),
            ...(instance.profile_name ? { profile: instance.profile_name } : {}),
          }
        : {},
      computerId
    ),
    enabled: activeInstance && !archived,
  });
  const memoryQuery = useQuery({
    ...agentMemoryOptions(
      instance?.agent_name ?? "",
      instance?.workspace_id || null,
      instance?.profile_name || "default"
    ),
    enabled: activeInstance && !archived && !remote,
  });
  const toolsQuery = useQuery({
    ...agentToolsOptions(
      instance?.agent_name ?? "",
      instance?.workspace_id || null,
      instance?.profile_name || "default"
    ),
    enabled: activeInstance && !archived && !remote,
  });

  const actions = useAgentInstanceActions(computerId);
  const pick = useProposalPick();
  const dispositions = useProposalDispositions();
  const updateJob = useUpdateAutomationJob();

  const [previewState, setPreviewState] = useState<CompanionReadPreviewState>({ phase: "idle" });
  const pollingOccurrenceId =
    previewState.phase === "running" ? previewState.occurrenceId : undefined;
  const occurrenceQuery = useQuery({
    ...agentInstanceOccurrenceOptions(ref, pollingOccurrenceId ?? "", computerId),
    enabled: Boolean(instance && pollingOccurrenceId),
  });

  const effectivePreview: CompanionReadPreviewState =
    previewState.phase === "running" &&
    pollingOccurrenceId &&
    occurrenceQuery.data?.state === "finished"
      ? { phase: "finished", label: previewState.label, occurrence: occurrenceQuery.data }
      : previewState.phase === "running" && pollingOccurrenceId && occurrenceQuery.isError
        ? {
            phase: "error",
            label: previewState.label,
            message:
              occurrenceQuery.error instanceof Error
                ? occurrenceQuery.error.message
                : "Couldn't read preview result.",
          }
        : previewState;

  const reports = reportsQuery.data ?? [];
  const skillReviewItems = extractCompanionSkillReviews(reports);
  const skillReviewQueries = useQueries({
    queries: skillReviewItems.map(item => ({
      ...agentSkillReviewOptions({
        id: item.reviewId,
        profile: instance?.profile_name,
        ...(remote ? { computerId } : {}),
      }),
      enabled: activeInstance,
    })),
  });
  const pendingSkillReviewItems = skillReviewItems.filter(
    (_item, index) => skillReviewQueries[index]?.data?.state === "pending"
  );

  const startPreview = async (params: RunReadPreviewParams = {}, label?: string) => {
    if (!instance) return;
    setPreviewState({ phase: "running", label });
    try {
      const response = await runAgentInstanceReadPreview(
        instance,
        params,
        remote ? computerId : undefined
      );
      if (response.occurrence_id) {
        setPreviewState({ phase: "running", label, occurrenceId: response.occurrence_id });
      } else {
        setPreviewState({
          phase: "gated",
          label,
          gate: response.gate ?? "skipped",
          message: checkInReason(response.gate),
        });
      }
      void queryClient.invalidateQueries({
        queryKey: agentKeys.forComputer(computerId).instanceCheckIns(instance.id),
      });
    } catch (error) {
      setPreviewState({
        phase: "error",
        label,
        message: error instanceof Error ? error.message : "Couldn't start this read preview.",
      });
    }
  };

  const checkIns = checkInsQuery.data?.check_ins ?? [];
  const proposals = extractCompanionProposals(reports);
  const latestIncomplete = checkIns[0]?.read_status === "incomplete_read" ? checkIns[0] : undefined;
  const parsedMemory = memoryQuery.data ? parseMemoryFile(memoryQuery.data.content) : null;
  const memoryRulesCount = parsedMemory ? parsedMemory.notes.filter(isMemoryRule).length : 0;
  const memoryNotesCount = parsedMemory ? parsedMemory.notes.length - memoryRulesCount : 0;
  const mcpServers = groupConnectedMcpServers(toolsQuery.data ?? []);
  const jobs = jobsQuery.data?.pages.flatMap(page => page.jobs) ?? [];

  const activeError = pick.isError
    ? proposalPickFailure(pick.error).words
    : dispositions.dismiss.isError
      ? proposalDispositionFailure(dispositions.dismiss.error).words
      : dispositions.snooze.isError
        ? proposalDispositionFailure(dispositions.snooze.error).words
        : dispositions.unsnooze.isError
          ? proposalDispositionFailure(dispositions.unsnooze.error).words
          : null;

  const busyProposalId =
    pick.isPending && pick.variables
      ? `${pick.variables.reportId}:${pick.variables.proposal}`
      : dispositions.dismiss.isPending && dispositions.dismiss.variables
        ? `${dispositions.dismiss.variables.reportId}:${dispositions.dismiss.variables.proposal}`
        : dispositions.snooze.isPending && dispositions.snooze.variables
          ? `${dispositions.snooze.variables.reportId}:${dispositions.snooze.variables.proposal}`
          : dispositions.unsnooze.isPending && dispositions.unsnooze.variables
            ? `${dispositions.unsnooze.variables.reportId}:${dispositions.unsnooze.variables.proposal}`
            : null;

  const canOpenSettings = Boolean(instance && !remote && !agentInstanceDefinitionGone(instance));

  const onOpenSettings = () => {
    if (!instance) return;
    void navigate({
      to: "/agents/$name/$page",
      params: { name: instance.agent_name, page: "check-ins" },
      search: agentInstanceBinding(instance),
    });
  };

  const onPreviewJob = (job: AutomationJob) => {
    void startPreview(
      {
        ...(job.prompt ? { instruction: job.prompt } : {}),
        ...(job.required_reads && job.required_reads.length > 0
          ? { required_reads: job.required_reads }
          : {}),
      },
      job.name
    );
  };

  const onToggleJob = (job: AutomationJob, enabled: boolean) => {
    if (!instance) return;
    updateJob.mutate({
      id: job.id,
      data: { enabled },
      profile: instance.profile_name || "default",
      ...(remote ? { computerId } : {}),
    });
  };

  const proposalHandlers = instance
    ? {
        onPick: (item: CompanionProposalItem) =>
          pick.mutate({ computerId, instance, reportId: item.reportId, proposal: item.index }),
        onSnooze: (item: CompanionProposalItem, until: string) =>
          dispositions.snooze.mutate({
            computerId,
            instance,
            reportId: item.reportId,
            proposal: item.index,
            until,
          }),
        onUnsnooze: (item: CompanionProposalItem) =>
          dispositions.unsnooze.mutate({
            computerId,
            instance,
            reportId: item.reportId,
            proposal: item.index,
          }),
        onDismiss: (item: CompanionProposalItem) =>
          dispositions.dismiss.mutate({
            computerId,
            instance,
            reportId: item.reportId,
            proposal: item.index,
          }),
        busyProposalId,
        errorMessage: activeError,
      }
    : undefined;

  return {
    checkIns,
    proposals,
    pendingSkillReviewItems,
    skillReviewSummaries: pendingSkillReviewItems.map(item => ({
      reviewId: item.reviewId,
      name: item.reviewId,
      when: formatRelativeClock(item.createdAt),
    })),
    unsatisfiedReads: latestIncomplete?.unsatisfied_reads ?? EMPTY_UNSATISFIED_READS,
    memoryRulesCount,
    memoryNotesCount,
    mcpServers,
    jobs,
    preview: effectivePreview,
    canOpenSettings,
    proposalHandlers,
    onCheckNow: () => {
      if (instance) actions.checkNow(instance);
    },
    onTogglePause: () => {
      if (!instance) return;
      if (instance.state === "paused") actions.resume(instance);
      else actions.pause(instance);
    },
    onPreviewRead: () => void startPreview(),
    onPreviewJob,
    onDismissPreview: () => setPreviewState({ phase: "idle" }),
    onToggleJob,
    onOpenSettings,
  };
}
