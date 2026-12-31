import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { createStore } from "@xstate/store";
import { useSelector } from "@xstate/store-react";
import { useStoreBinding } from "@/hooks/use-store-binding";

import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import { notifyUser } from "@/lib/user-feedback";
import { caseKeys, quietReadOptions, startOfDay } from "@/systems/cases";

import {
  isAgentInstanceRouteMissing,
  runAgentInstanceCheck,
  setAgentInstanceChecks,
  setAgentInstanceDailyBudget,
  type AgentInstanceRef,
} from "../adapters/agent-instance-api";
import {
  runAgentInstanceReadPreview,
  type RunReadPreviewParams,
} from "../adapters/agent-instance-actions-api";
import { checkInReason } from "../lib/agent-check-in-activity";
import { agentKeys } from "../lib/query-keys";
import {
  agentInstanceDayCheckInsOptions,
  agentInstanceOccurrenceOptions,
} from "../lib/query-options";
import type {
  AgentInstanceCheckDigestItem,
  AgentInstanceOccurrence,
  AgentInstanceSourceOutcome,
} from "../types";
import { applyAgentInstanceUpdate, invalidateAgentInstances } from "./use-agent-instances";

const NO_INSTANCE: AgentInstanceRef = { id: "", profile_name: "" };

/** Today's heartbeats; `null` means no route answers yet, which isn't the same as none. */
export function useAgentInstanceDayCheckIns(ref: AgentInstanceRef | null) {
  const { data, error } = useQuery({
    ...agentInstanceDayCheckInsOptions(ref ?? NO_INSTANCE),
    enabled: ref !== null,
  });
  if (isAgentInstanceRouteMissing(error)) return null;
  return data?.check_ins ?? [];
}

/** Today's quiet heartbeats of one instance, grouped by the daemon. */
export function useAgentInstanceQuietDay(ref: AgentInstanceRef | null, now: number) {
  const since = startOfDay(now);
  const scope = { profile: ref?.profile_name };
  const read = useQuery({
    ...quietReadOptions({ ...scope, instance: ref?.id, since }),
    enabled: ref !== null,
  });
  return {
    read: read.data,
    failed: read.isError && !isAgentInstanceRouteMissing(read.error),
    retry: () => void read.refetch(),
    since,
    scope,
  };
}

export function useSetAgentInstanceChecks() {
  const locale = useLocale();

  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ instance, enabled }: { instance: AgentInstanceRef; enabled: boolean }) =>
      setAgentInstanceChecks(instance, enabled),
    onSuccess: instance => {
      applyAgentInstanceUpdate(queryClient, instance);
      // This also cancels a read that started before the change.
      void invalidateAgentInstances(queryClient);
    },
    onError: error =>
      notifyUser({
        message: isAgentInstanceRouteMissing(error)
          ? m.agent_heartbeat_cant_be_changed_here_yet({}, { locale })
          : error.message,
        tone: "error",
      }),
  });
}

export function useSetAgentInstanceDailyBudget() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({
      instance,
      dailyBudget,
    }: {
      instance: AgentInstanceRef;
      dailyBudget: { tokens?: number | null; usd?: number | null };
    }) => setAgentInstanceDailyBudget(instance, dailyBudget),
    onSuccess: instance => {
      applyAgentInstanceUpdate(queryClient, instance);
      // This also cancels a read that started before the change.
      void invalidateAgentInstances(queryClient);
    },
  });
}

export type ReadPreviewState =
  | { phase: "idle" }
  | { phase: "running"; label?: string }
  | { phase: "gated"; gate: string; sentence: string; label?: string }
  | { phase: "finished"; occurrence: AgentInstanceOccurrence; label?: string }
  | { phase: "error"; message: string; label?: string }
  | { phase: "unavailable" };

const PREVIEW_IDLE: ReadPreviewState = { phase: "idle" };

function createReadPreviewStore() {
  return createStore({
    context: {
      state: PREVIEW_IDLE as ReadPreviewState,
      request: 0,
      occurrence: undefined as string | undefined,
      label: undefined as string | undefined,
    },
    on: {
      started: (context, event: { label?: string }) => ({
        state: { phase: "running", label: event.label } as ReadPreviewState,
        request: context.request + 1,
        occurrence: undefined,
        label: event.label,
      }),
      settled: (
        context,
        event: { request: number; state: ReadPreviewState; occurrence?: string }
      ) =>
        event.request === context.request
          ? { ...context, state: event.state, occurrence: event.occurrence }
          : context,
      reset: context => ({
        state: PREVIEW_IDLE,
        request: context.request + 1,
        occurrence: undefined,
        label: undefined,
      }),
    },
  });
}

/**
 * Isolated gateway-bound zero-write read preview (`mode: "read_preview"`).
 * Never shares state with live `Run check` (`useTryCheck`).
 */
export function useReadPreview(
  ref: AgentInstanceRef | null,
  computerId: ComputerId = LOCAL_COMPUTER_ID
) {
  const locale = useLocale();

  const id = ref?.id ?? null;
  const key = `preview:${computerId}:${ref?.profile_name ?? ""}:${id ?? ""}`;
  const { store } = useStoreBinding(key, createReadPreviewStore);
  const current = useSelector(store, snapshot => snapshot.context);

  const occurrence = useQuery({
    ...agentInstanceOccurrenceOptions(ref ?? NO_INSTANCE, current.occurrence ?? "", computerId),
    enabled: Boolean(id && current.occurrence),
  });

  const run = async (params: RunReadPreviewParams & { label?: string } = {}) => {
    if (!ref) return;
    const { label, ...body } = params;
    store.trigger.started({ label });
    const request = store.getSnapshot().context.request;
    try {
      const response = await runAgentInstanceReadPreview(
        ref,
        body,
        isRemoteComputerId(computerId) ? computerId : undefined
      );
      if (response.occurrence_id) {
        store.trigger.settled({
          request,
          state: { phase: "running", label },
          occurrence: response.occurrence_id,
        });
      } else {
        const gate = response.gate ?? "skipped";
        store.trigger.settled({
          request,
          state: { phase: "gated", gate, sentence: checkInReason(gate, locale), label },
        });
      }
    } catch (error) {
      store.trigger.settled({
        request,
        state: isAgentInstanceRouteMissing(error)
          ? { phase: "unavailable" }
          : {
              phase: "error",
              label,
              message:
                error instanceof Error
                  ? error.message
                  : m.agent_couldnt_run_read_preview({}, { locale }),
            },
      });
    }
  };

  let state = current.state;
  if (current.occurrence && occurrence.data?.state === "finished") {
    state = { phase: "finished", occurrence: occurrence.data, label: current.label };
  } else if (current.occurrence && occurrence.error) {
    state = isAgentInstanceRouteMissing(occurrence.error)
      ? { phase: "unavailable" }
      : {
          phase: "error",
          label: current.label,
          message:
            occurrence.error instanceof Error
              ? occurrence.error.message
              : m.agent_couldnt_read_preview_result({}, { locale }),
        };
  }

  return { state, run, reset: () => store.trigger.reset() };
}

export type ReadPreviewModel = ReturnType<typeof useReadPreview>;

export type TryCheck =
  | { phase: "idle" }
  | { phase: "running" }
  | {
      phase: "result";
      digest: readonly AgentInstanceCheckDigestItem[];
      /** How each declared source's read went; empty when it declares none. */
      sources: readonly AgentInstanceSourceOutcome[];
    }
  | {
      phase: "stopped";
      sentence: string;
      /** A gated dry run still says how each source's read went, so a failed read isn't hidden. */
      sources?: readonly AgentInstanceSourceOutcome[];
    }
  | { phase: "sent"; sentence: string }
  | { phase: "unavailable" };

const IDLE: TryCheck = { phase: "idle" };

/** What the finished run actually did: only some outcomes reached the main chat. */
function finishedSentence(
  { result, reason }: AgentInstanceOccurrence,
  locale: Locale = getLocale()
) {
  if (result === "quiet") return m.agent_done_nothing_worth_telling_you({}, { locale });
  if (result === "reported" || result === "sent")
    return m.agent_done_it_told_you_in_its_main_chat({}, { locale });
  if (result === "failed") return m.agent_it_couldnt_finish_it_told_you_in_its({}, { locale });
  return checkInReason(reason, locale);
}

function failedCheck(error: unknown, locale: Locale = getLocale()): TryCheck {
  if (isAgentInstanceRouteMissing(error)) return { phase: "unavailable" };
  return {
    phase: "stopped",
    sentence:
      error instanceof Error ? error.message : m.agent_it_couldnt_run_this_check({}, { locale }),
  };
}

function createTryCheckStore() {
  return createStore({
    context: { state: IDLE as TryCheck, request: 0, occurrence: undefined as string | undefined },
    on: {
      started: context => ({
        state: { phase: "running" } as TryCheck,
        request: context.request + 1,
        occurrence: undefined,
      }),
      finished: (context, event: { request: number; state: TryCheck; occurrence?: string }) =>
        event.request === context.request
          ? { ...context, state: event.state, occurrence: event.occurrence }
          : context,
      reset: context => ({ state: IDLE, request: context.request + 1, occurrence: undefined }),
    },
  });
}

/** Try it now, then Run it for real: a dry run first, then a real one polled until it finishes. */
export function useTryCheck(ref: AgentInstanceRef | null) {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const id = ref?.id ?? null;
  const key = `${ref?.profile_name ?? ""}:${id ?? ""}`;
  const { store } = useStoreBinding(key, createTryCheckStore);
  const current = useSelector(store, snapshot => snapshot.context);
  const begin = () => {
    store.trigger.started();
    const request = store.getSnapshot().context.request;
    return (state: TryCheck, occurrence?: string) =>
      store.trigger.finished({ request, state, occurrence });
  };

  const occurrence = useQuery({
    ...agentInstanceOccurrenceOptions(ref ?? NO_INSTANCE, current.occurrence ?? ""),
    enabled: Boolean(id && current.occurrence),
  });
  const finished = current.occurrence && occurrence.data?.state === "finished";

  const tryIt = async () => {
    if (!ref) return;
    const put = begin();
    try {
      const { gate, digest, sources } = await runAgentInstanceCheck(ref, true);
      put(
        gate && gate !== "would_run"
          ? { phase: "stopped", sentence: checkInReason(gate, locale), sources: sources ?? [] }
          : { phase: "result", digest: digest ?? [], sources: sources ?? [] }
      );
    } catch (error) {
      put(failedCheck(error, locale));
    }
  };

  const runForReal = async () => {
    if (!ref) return;
    const put = begin();
    try {
      const { gate, occurrence_id: started } = await runAgentInstanceCheck(ref, false);
      if (started) put({ phase: "running" }, started);
      else put({ phase: "stopped", sentence: checkInReason(gate, locale) });
    } catch (error) {
      put(failedCheck(error, locale));
    }
    void queryClient.invalidateQueries({ queryKey: agentKeys.instanceCheckIns(ref.id) });
    void queryClient.invalidateQueries({ queryKey: caseKeys.quiet() });
  };

  let state = current.state;
  if (finished && occurrence.data) {
    state = { phase: "sent", sentence: finishedSentence(occurrence.data, locale) };
  } else if (current.occurrence && occurrence.error) {
    state = failedCheck(occurrence.error, locale);
  }
  return { state, tryIt, runForReal, reset: () => store.trigger.reset() };
}
