import { useCallback, useState } from "react";
import { useLocale } from "@compozy/i18n/react";
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  agentInstanceProjectedReportsOptions,
  automaticDecisionOptions,
  agentAskRulesOptions,
  setAgentAskRule,
} from "@/systems/agent";
import { sessionWorkspacePath } from "../adapters/session-workspace-path";
import type { CompanionScope } from "../components/always-on/companion/always-on-companion-types";
import {
  requestDeliveries,
  withRequestQuotes,
  reviewInProgress,
  type CompanionActivity,
} from "../lib/companion-activity";
import type { SessionTranscriptData } from "../lib/session-transcript-query";
import { sessionTranscriptOptions } from "../lib/query-options";

const empty = { id: "", profile_name: "" };

const noDeliveries: ReturnType<typeof requestDeliveries> = [];

function useReviewProgress({ session, computerId }: CompanionScope, deliveries = noDeliveries) {
  const locale = useLocale();
  const turn = session?.activity?.turn_id ?? "";
  const progress = useInfiniteQuery({
    ...sessionTranscriptOptions(
      sessionWorkspacePath(session?.workspace_id?.trim() ?? ""),
      session?.id ?? "",
      computerId,
      locale
    ),
    enabled: false,
    select: useCallback(
      (data: SessionTranscriptData) => ({
        reviewing: reviewInProgress(data, turn),
        deliveries: withRequestQuotes(data, deliveries, session?.id),
      }),
      [deliveries, session?.id, turn]
    ),
  });
  return {
    reviewing: progress.data?.reviewing ?? session?.activity?.last_activity_kind === "reviewing",
    deliveries: progress.data?.deliveries ?? deliveries,
  };
}

function useAskRules(
  { instance, computerId, readOnly, archived }: CompanionScope,
  fullAccess: boolean,
  visible: boolean
) {
  const client = useQueryClient();
  const options = agentAskRulesOptions(instance ?? empty, computerId);
  const mutable = !!instance && !readOnly && !archived;
  const rules = useQuery({ ...options, enabled: visible && mutable && !fullAccess });
  const change = useMutation({
    mutationKey: options.queryKey,
    mutationFn: ({ subject, enabled }: { subject: string; enabled: boolean }) =>
      setAgentAskRule(instance ?? empty, computerId, subject, enabled),
    onMutate: () => client.cancelQueries({ queryKey: options.queryKey, exact: true }),
    onSuccess: value => {
      client.setQueryData(options.queryKey, value);
    },
    onSettled: () => client.invalidateQueries({ queryKey: options.queryKey, exact: true }),
  });
  return {
    subjects: rules.data?.subjects ?? [],
    unavailable: mutable && !fullAccess && rules.isError,
    saving: change.isPending,
    saveFailed: change.isError,
    retry: rules.refetch,
    setRule:
      mutable && !fullAccess && rules.isSuccess && !change.isPending
        ? (subject: string, enabled: boolean) => change.mutate({ subject, enabled })
        : undefined,
  };
}

export function useCompanionActivity(scope: CompanionScope): CompanionActivity {
  const { instance, computerId, archived, session } = scope;
  const active = !!instance && !archived;
  const fullAccess = session?.effective_permissions === "approve-all";
  const [visible, onDecisionFilter] = useState(false);
  const rules = useAskRules(scope, fullAccess, visible);
  const reports = useQuery({
    ...agentInstanceProjectedReportsOptions(instance ?? empty, computerId),
    enabled: active,
    select: requestDeliveries,
  });
  const { reviewing, deliveries } = useReviewProgress(scope, reports.data);
  const list = useInfiniteQuery({
    ...automaticDecisionOptions(instance ?? empty, computerId),
    enabled: active && visible,
  });
  return {
    reviewing,
    onDecisionFilter,
    fullAccess,
    deliveries,
    decisions: list.data?.pages.flatMap(page => page.decisions) ?? [],
    loading: active && list.isPending,
    failed: list.isError,
    subjects: rules.subjects,
    rulesUnavailable: rules.unavailable,
    saving: rules.saving,
    saveFailed: rules.saveFailed,
    setRule: rules.setRule,
    loadingMore: list.isFetchingNextPage,
    loadMore: list.hasNextPage ? () => void list.fetchNextPage() : undefined,
    retry: () => {
      if (list.isError) void list.refetch();
      if (rules.unavailable) void rules.retry();
    },
  };
}
