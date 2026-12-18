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
  type AgentInstanceOccurrence,
  type AgentInstancePayload,
  type RunReadPreviewParams,
  type UnsatisfiedRead,
} from "@/systems/agent";
import {
  automationJobsListOptions,
  useUpdateAutomationJob,
  type AutomationJob,
  type AutomationJobStableFilter,
} from "@/systems/automation";

import {
  extractCompanionProposals,
  extractCompanionSkillReviews,
  groupConnectedMcpServers,
  type CompanionProposalItem,
  type CompanionReadPreviewState,
  type CompanionSkillReviewSummary,
} from "./always-on-companion-types";

const NO_INSTANCE = { id: "", profile_name: "" };
const EMPTY_UNSATISFIED_READS: readonly UnsatisfiedRead[] = [];

function companionJobsFilter(instance: AgentInstancePayload | null): AutomationJobStableFilter {
  if (!instance) return {};
  return {
    target: "agent_instance",
    agent_name: instance.agent_name,
    ...(instance.workspace_id
      ? { scope: "workspace", workspace_id: instance.workspace_id }
      : { scope: "global" }),
    ...(instance.profile_name ? { profile: instance.profile_name } : {}),
  };
}

function resolveEffectivePreview(
  previewState: CompanionReadPreviewState,
  pollingOccurrenceId: string | undefined,
  occurrenceData: AgentInstanceOccurrence | undefined,
  occurrenceError: unknown,
  isOccurrenceError: boolean
): CompanionReadPreviewState {
  if (previewState.phase !== "running" || !pollingOccurrenceId) return previewState;
  if (occurrenceData?.state === "finished") {
    return { phase: "finished", label: previewState.label, occurrence: occurrenceData };
  }
  if (isOccurrenceError) {
    return {
      phase: "error",
      label: previewState.label,
      message:
        occurrenceError instanceof Error
          ? occurrenceError.message
          : "Couldn't read preview result.",
    };
  }
  return previewState;
}

function activeProposalError(
  pick: ReturnType<typeof useProposalPick>,
  dispositions: ReturnType<typeof useProposalDispositions>
): string | null {
  if (pick.isError) return proposalPickFailure(pick.error).words;
  if (dispositions.dismiss.isError) {
    return proposalDispositionFailure(dispositions.dismiss.error).words;
  }
  if (dispositions.snooze.isError) {
    return proposalDispositionFailure(dispositions.snooze.error).words;
  }
  if (dispositions.unsnooze.isError) {
    return proposalDispositionFailure(dispositions.unsnooze.error).words;
  }
  return null;
}

function pendingProposalId(
  pick: ReturnType<typeof useProposalPick>,
  dispositions: ReturnType<typeof useProposalDispositions>
): string | null {
  const candidates = [
    pick.isPending ? pick.variables : null,
    dispositions.dismiss.isPending ? dispositions.dismiss.variables : null,
    dispositions.snooze.isPending ? dispositions.snooze.variables : null,
    dispositions.unsnooze.isPending ? dispositions.unsnooze.variables : null,
  ];
  const active = candidates.find(Boolean);
  return active ? `${active.reportId}:${active.proposal}` : null;
}

function countMemoryBreakdown(content: string | undefined): { rules: number; notes: number } {
  if (!content) return { rules: 0, notes: 0 };
  const parsed = parseMemoryFile(content);
  const rules = parsed.notes.filter(isMemoryRule).length;
  return { rules, notes: parsed.notes.length - rules };
}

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
    ...automationJobsListOptions(companionJobsFilter(instance), computerId),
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

  const effectivePreview = resolveEffectivePreview(
    previewState,
    pollingOccurrenceId,
    occurrenceQuery.data,
    occurrenceQuery.error,
    occurrenceQuery.isError
  );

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
  const memory = countMemoryBreakdown(memoryQuery.data?.content);
  const mcpServers = groupConnectedMcpServers(toolsQuery.data ?? []);
  const jobs = jobsQuery.data?.pages.flatMap(page => page.jobs) ?? [];
  const activeError = activeProposalError(pick, dispositions);
  const busyProposalId = pendingProposalId(pick, dispositions);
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

  const skillReviewSummaries: CompanionSkillReviewSummary[] = pendingSkillReviewItems.map(item => ({
    reviewId: item.reviewId,
    name: item.reviewId,
    when: formatRelativeClock(item.createdAt) ?? "",
  }));

  return {
    checkIns,
    proposals,
    pendingSkillReviewItems,
    skillReviewSummaries,
    unsatisfiedReads: latestIncomplete?.unsatisfied_reads ?? EMPTY_UNSATISFIED_READS,
    memoryRulesCount: memory.rules,
    memoryNotesCount: memory.notes,
    mcpServers,
    jobs,
    hasMoreJobs: Boolean(jobsQuery.hasNextPage),
    loadingMoreJobs: jobsQuery.isFetchingNextPage,
    onLoadMoreJobs: () => void jobsQuery.fetchNextPage(),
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
