import { useCallback, useState } from "react";
import { useLocale } from "@compozy/i18n/react";
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  agentInstanceProjectedReportsOptions,
  automaticDecisionOptions,
  agentAskRulesOptions,
  setAgentAskRule,
} from "@/systems/agent";
import type { CompanionScope } from "../components/always-on/companion/always-on-companion-types";
import {
  requestDeliveries,
  requestQuotes,
  reviewInProgress,
  type CompanionActivity,
} from "../lib/companion-activity";
import type { SessionTranscriptData } from "../lib/session-transcript-query";
import { sessionTranscriptOptions } from "../lib/query-options";

const empty = { id: "", profile_name: "" };

function useReviewProgress({ session, computerId }: CompanionScope) {
  const locale = useLocale();
  const turn = session?.activity?.turn_id ?? "";
  const progress = useInfiniteQuery({
    ...sessionTranscriptOptions(session?.workspace_id ?? "", session?.id ?? "", computerId, locale),
    enabled: false,
    select: useCallback(
      (data: SessionTranscriptData) => ({
        reviewing: reviewInProgress(data, turn),
        quotes: requestQuotes(data),
      }),
      [turn]
    ),
  });
  return {
    reviewing: progress.data?.reviewing ?? session?.activity?.last_activity_kind === "reviewing",
    quotes: progress.data?.quotes,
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
  const { reviewing, quotes } = useReviewProgress(scope);
  const rules = useAskRules(scope, fullAccess, visible);
  const reports = useQuery({
    ...agentInstanceProjectedReportsOptions(instance ?? empty, computerId),
    enabled: active,
    select: data => requestDeliveries(data, session?.id, quotes),
  });
  const list = useInfiniteQuery({
    ...automaticDecisionOptions(instance ?? empty, computerId),
    enabled: active && visible,
  });
  return {
    reviewing,
    onDecisionFilter,
    fullAccess,
    deliveries: reports.data ?? [],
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
