import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import { useInfiniteQuery, useQueries, useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";

import { toast, useRelativeTick } from "@compozy/ui";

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
  useAutomationTimeZone,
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
  isOccurrenceError: boolean,
  locale: Locale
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
          : m.session_background_couldnt_read_preview_result({}, { locale }),
    };
  }
  return previewState;
}

/** The state after the daemon answers: a running occurrence, or the gate that held the preview. */
function answeredPreview(
  response: Awaited<ReturnType<typeof runAgentInstanceReadPreview>>,
  label: string | undefined,
  locale: Locale
): CompanionReadPreviewState {
  if (response.occurrence_id) {
    return { phase: "running", label, occurrenceId: response.occurrence_id };
  }
  return {
    phase: "gated",
    label,
    gate: response.gate ?? "skipped",
    message: checkInReason(response.gate, locale),
  };
}

function activeProposalError(
  pick: ReturnType<typeof useProposalPick>,
  dispositions: ReturnType<typeof useProposalDispositions>,
  locale: Locale
): string | null {
  if (pick.isError) return proposalPickFailure(pick.error, locale).words;
  if (dispositions.dismiss.isError) {
    return proposalDispositionFailure(dispositions.dismiss.error, locale).words;
  }
  if (dispositions.snooze.isError) {
    return proposalDispositionFailure(dispositions.snooze.error, locale).words;
  }
  if (dispositions.unsnooze.isError) {
    return proposalDispositionFailure(dispositions.unsnooze.error, locale).words;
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

function buildJobPreviewParams(job: AutomationJob): RunReadPreviewParams {
  return {
    ...(job.prompt ? { instruction: job.prompt } : {}),
    ...(job.required_reads && job.required_reads.length > 0
      ? { required_reads: job.required_reads }
      : {}),
  };
}

function buildProposalHandlers(
  instance: AgentInstancePayload | null,
  computerId: ComputerId,
  pick: ReturnType<typeof useProposalPick>,
  dispositions: ReturnType<typeof useProposalDispositions>,
  locale: Locale
) {
  if (!instance) return undefined;
  return {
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
    busyProposalId: pendingProposalId(pick, dispositions),
    errorMessage: activeProposalError(pick, dispositions, locale),
  };
}

function useCompanionReadPreview(instance: AgentInstancePayload | null, computerId: ComputerId) {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const remote = isRemoteComputerId(computerId);
  const ref = instance ?? NO_INSTANCE;
  const [previewState, setPreviewState] = useState<CompanionReadPreviewState>({ phase: "idle" });
  const pollingOccurrenceId =
    previewState.phase === "running" ? previewState.occurrenceId : undefined;
  const occurrenceQuery = useQuery({
    ...agentInstanceOccurrenceOptions(ref, pollingOccurrenceId ?? "", computerId),
    enabled: Boolean(instance && pollingOccurrenceId),
  });

  const startPreview = async (params: RunReadPreviewParams = {}, label?: string) => {
    if (!instance) return;
    setPreviewState({ phase: "running", label });
    const targetComputer = remote ? computerId : undefined;
    try {
      const response = await runAgentInstanceReadPreview(instance, params, targetComputer);
      setPreviewState(answeredPreview(response, label, locale));
      void queryClient.invalidateQueries({
        queryKey: agentKeys.forComputer(computerId).instanceCheckIns(instance.id),
      });
    } catch (error) {
      setPreviewState({
        phase: "error",
        label,
        message:
          error instanceof Error
            ? error.message
            : m.session_background_couldnt_start_this_read_preview({}, { locale }),
      });
    }
  };

  return {
    preview: resolveEffectivePreview(
      previewState,
      pollingOccurrenceId,
      occurrenceQuery.data,
      occurrenceQuery.error,
      occurrenceQuery.isError,
      locale
    ),
    startPreview,
    dismissPreview: () => setPreviewState({ phase: "idle" }),
  };
}

function reportState(sources: readonly { isError: boolean; isPending: boolean }[]) {
  if (sources.some(source => source.isError)) return "error" as const;
  if (sources.some(source => source.isPending)) return "loading" as const;
  return "ready" as const;
}

function useCompanionReports(instance: AgentInstancePayload | null, computerId: ComputerId) {
  const remote = isRemoteComputerId(computerId);
  const ref = instance ?? NO_INSTANCE;
  const active = Boolean(instance);
  const reportsQuery = useQuery({
    ...agentInstanceProjectedReportsOptions(ref, computerId),
    enabled: active,
  });
  const checkInsQuery = useQuery({
    ...agentInstanceCheckInsOptions(ref, computerId),
    enabled: active,
  });
  const reports = reportsQuery.data ?? [];
  const skillReviewItems = extractCompanionSkillReviews(reports);
  const skillReviewQueries = useQueries({
    queries: skillReviewItems.map(item => ({
      ...agentSkillReviewOptions({
        id: item.reviewId,
        profile: instance?.profile_name,
        ...(remote ? { computerId } : {}),
      }),
      enabled: active,
    })),
  });
  const pendingSkillReviewItems = skillReviewItems.filter(
    (_item, index) => skillReviewQueries[index]?.data?.state === "pending"
  );

  const sources = [reportsQuery, checkInsQuery, ...skillReviewQueries];
  return {
    reports,
    reportsState: reportState(sources),
    onRetryReports: () => {
      for (const source of sources) {
        if (source.isError) void source.refetch();
      }
    },
    checkIns: checkInsQuery.data?.check_ins ?? [],
    pendingSkillReviewItems,
  };
}

function useCompanionDataQueries(
  instance: AgentInstancePayload | null,
  archived: boolean,
  computerId: ComputerId
) {
  const remote = isRemoteComputerId(computerId);
  const active = Boolean(instance);
  const localActive = active && !archived && !remote;
  const agentName = instance?.agent_name ?? "";
  const workspaceId = instance?.workspace_id || null;
  const profileName = instance?.profile_name || "default";

  const reportData = useCompanionReports(instance, computerId);
  const timeZone = useAutomationTimeZone(computerId);
  const jobsQuery = useInfiniteQuery({
    ...automationJobsListOptions(companionJobsFilter(instance), computerId),
    enabled: active && !archived,
  });
  const memoryQuery = useQuery({
    ...agentMemoryOptions(agentName, workspaceId, profileName),
    enabled: localActive,
  });
  const toolsQuery = useQuery({
    ...agentToolsOptions(agentName, workspaceId, profileName),
    enabled: localActive,
  });
  return {
    ...reportData,
    timeZone,
    jobsQuery,
    memoryContent: memoryQuery.data?.content,
    tools: toolsQuery.data ?? [],
  };
}

function useCompanionActions(
  instance: AgentInstancePayload | null,
  computerId: ComputerId,
  locale: Locale
) {
  const navigate = useNavigate();
  const remote = isRemoteComputerId(computerId);
  const actions = useAgentInstanceActions(computerId);
  const pick = useProposalPick();
  const dispositions = useProposalDispositions();
  const updateJob = useUpdateAutomationJob();
  return {
    proposalHandlers: buildProposalHandlers(instance, computerId, pick, dispositions, locale),
    onCheckNow: () => {
      if (instance) actions.checkNow(instance);
    },
    onTogglePause: () => {
      if (!instance) return;
      if (instance.state === "paused") actions.resume(instance);
      else actions.pause(instance);
    },
    onToggleJob: (job: AutomationJob, enabled: boolean) => {
      if (!instance) return;
      updateJob.mutate(
        {
          id: job.id,
          data: { enabled },
          profile: instance.profile_name || "default",
          ...(remote ? { computerId } : {}),
        },
        {
          onError: error =>
            toast.error(
              m.session_background_couldnt_update_schedule_name({ name: job.name }, { locale }),
              { description: error.message }
            ),
        }
      );
    },
    onOpenSettings: () => {
      if (!instance) return;
      void navigate({
        to: "/agents/$name/$page",
        params: { name: instance.agent_name, page: "check-ins" },
        search: agentInstanceBinding(instance),
      });
    },
  };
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
  const locale = useLocale();

  const remote = isRemoteComputerId(computerId);
  const actions = useCompanionActions(instance, computerId, locale);
  const data = useCompanionDataQueries(instance, archived, computerId);
  const preview = useCompanionReadPreview(instance, computerId);
  const latestIncomplete =
    data.checkIns[0]?.read_status === "incomplete_read" ? data.checkIns[0] : undefined;
  const memory = countMemoryBreakdown(data.memoryContent);
  const jobs = data.jobsQuery.data?.pages.flatMap(page => page.jobs) ?? [];
  const canOpenSettings = Boolean(instance && !remote && !agentInstanceDefinitionGone(instance));
  const now = useRelativeTick(data.pendingSkillReviewItems.map(item => item.createdAt).join());
  const skillReviewSummaries: CompanionSkillReviewSummary[] = data.pendingSkillReviewItems.map(
    item => ({
      reviewId: item.reviewId,
      name: item.reviewId,
      when: formatRelativeClock(item.createdAt, now, locale) ?? "",
    })
  );

  return {
    ...actions,
    reportsState: data.reportsState,
    onRetryReports: data.onRetryReports,
    checkIns: data.checkIns,
    proposals: extractCompanionProposals(data.reports, now, locale),
    pendingSkillReviewItems: data.pendingSkillReviewItems,
    skillReviewSummaries,
    unsatisfiedReads: latestIncomplete?.unsatisfied_reads ?? EMPTY_UNSATISFIED_READS,
    memoryRulesCount: memory.rules,
    memoryNotesCount: memory.notes,
    mcpServers: groupConnectedMcpServers(data.tools),
    jobs,
    timeZone: data.timeZone,
    hasMoreJobs: Boolean(data.jobsQuery.hasNextPage),
    loadingMoreJobs: data.jobsQuery.isFetchingNextPage,
    onLoadMoreJobs: () => void data.jobsQuery.fetchNextPage(),
    preview: preview.preview,
    canOpenSettings,
    onPreviewRead: () => void preview.startPreview(),
    onPreviewJob: (job: AutomationJob) =>
      void preview.startPreview(buildJobPreviewParams(job), job.name),
    onDismissPreview: preview.dismissPreview,
  };
}
