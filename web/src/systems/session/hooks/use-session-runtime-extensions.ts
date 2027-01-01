import {
  deriveDecidedPermissionRequestIds,
  derivePendingClarifyRequestIds,
  derivePendingPermissions,
} from "@compozy/client-core";
import { useCallback, useId, useMemo } from "react";
import { useAui } from "@assistant-ui/react";
import { type Query, useQuery, useQueryClient } from "@tanstack/react-query";
import { useSelector } from "@xstate/store-react";

import type { SessionPromptDispatchStore } from "@/components/assistant-ui/session-prompt-dispatch-store";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { useProfileReadScopeParams } from "@/systems/profiles";
import { earlierQuestionTurn } from "../lib/earlier-questions";
import { sessionDetailOptions, sessionScopedDetailOptions } from "../lib/query-options";
import { sessionQueryEntry } from "../lib/session-query-policy";
import { permissionOccurrenceKey } from "../lib/session-pending-interactions";
import { isSessionRunning } from "../lib/session-running";
import { sessionRowKeyFor } from "../lib/session-row-ref";
import { sessionStore } from "../stores/session-store";
import type { SessionPayload } from "../types";
import { useMergedSessionRuntimeTranscript } from "./use-merged-session-runtime-transcript";
import { useSessionClarifications } from "./use-session-clarifications";
import { useSessionExpiredInteractions } from "./use-session-expired-interactions";
import { useSessionInputs } from "./use-session-inputs";
import { useSessionResolvedInteractions } from "./use-session-resolved-interactions";
import { useSubagentRosterControlPoll } from "./use-subagent-roster-control-poll";
import type { SessionStreamEventSourceFactory } from "./use-session-live-tail";

/**
 * The prompt POST owns the active turn. Refresh controls less often while it streams.
 * The transcript reopens at the durable cursor when the prompt settles.
 */
export const PROMPT_POST_CONTROL_POLL_MS = 3_000;
// The POST streams permission requests. Blocking questions need a separate read of the broker.
const PROMPT_POST_CLARIFICATION_POLL_MS = 1_000;

type RuntimeSessionDetailPlan = {
  useDetailQuery: boolean;
  useScopedControlPoll: boolean;
};

function resolveRuntimeSessionDetailPlan({
  controlPolling,
  hasProvidedSession,
  hasScopedObserver,
  liveTailEnabled,
  liveTailSuppressed,
}: {
  controlPolling: boolean;
  hasProvidedSession: boolean;
  hasScopedObserver: boolean;
  liveTailEnabled: boolean;
  liveTailSuppressed: boolean;
}): RuntimeSessionDetailPlan {
  const activeControlPoll = controlPolling && !liveTailSuppressed;
  const useScopedControlPoll = hasProvidedSession && activeControlPoll && hasScopedObserver;
  const useDetailQuery = hasProvidedSession
    ? activeControlPoll && !hasScopedObserver
    : liveTailEnabled && !liveTailSuppressed;
  return {
    useDetailQuery,
    useScopedControlPoll,
  };
}

function buildRuntimeDetailQueryOptions({
  computerId,
  controlPolling,
  enabled,
  sessionId,
  workspaceId,
}: {
  computerId: string | undefined;
  controlPolling: boolean;
  enabled: boolean;
  sessionId: string;
  workspaceId: string;
}) {
  const base = sessionDetailOptions(workspaceId, sessionId, computerId);
  if (!controlPolling) {
    return { ...base, enabled };
  }
  return { ...base, enabled, refetchInterval: PROMPT_POST_CONTROL_POLL_MS };
}

function selectRuntimeSessionDetail({
  detailData,
  plan,
  providedSession,
  scopedData,
}: {
  detailData: SessionPayload | undefined;
  plan: RuntimeSessionDetailPlan;
  providedSession: SessionPayload | undefined;
  scopedData: SessionPayload | undefined;
}): SessionPayload | undefined {
  if (plan.useScopedControlPoll && scopedData !== undefined) return scopedData;
  if (plan.useDetailQuery && detailData !== undefined) return detailData;
  return providedSession ?? detailData;
}

const RUNTIME_SCOPED_POLL_OBSERVER_META_KEY = "runtimeScopedControlPollObserverId";

function hasExternalScopedObserver(
  scopedEntry: Query | undefined,
  selfObserverId: string
): boolean {
  if (!scopedEntry) return false;
  return scopedEntry.observers.some(
    observer =>
      observer.options.enabled !== false &&
      observer.options.meta?.[RUNTIME_SCOPED_POLL_OBSERVER_META_KEY] !== selfObserverId
  );
}

function useRuntimeSessionDetail({
  computerId,
  controlPolling,
  liveTailEnabled,
  liveTailSuppressed,
  providedSession,
  sessionId,
  workspaceId,
}: {
  computerId: string | undefined;
  controlPolling: boolean;
  liveTailEnabled: boolean;
  liveTailSuppressed: boolean;
  providedSession: SessionPayload | undefined;
  sessionId: string;
  workspaceId: string;
}) {
  const selfObserverId = useId();
  const queryClient = useQueryClient();
  const profileParams = useProfileReadScopeParams();
  const scopedScope = isRemoteComputerId(computerId)
    ? ({ all_profiles: true } as const)
    : profileParams;
  const scopedOptions = sessionScopedDetailOptions(sessionId, scopedScope, {
    computerId,
    enabled: false,
  });
  const scopedEntry =
    controlPolling && !liveTailSuppressed && providedSession !== undefined
      ? sessionQueryEntry(queryClient, scopedOptions.queryKey)
      : undefined;
  const plan = resolveRuntimeSessionDetailPlan({
    controlPolling,
    hasProvidedSession: providedSession !== undefined,
    hasScopedObserver: hasExternalScopedObserver(scopedEntry, selfObserverId),
    liveTailEnabled,
    liveTailSuppressed,
  });
  const detailQuery = useQuery(
    buildRuntimeDetailQueryOptions({
      computerId,
      controlPolling,
      enabled: plan.useDetailQuery,
      sessionId,
      workspaceId,
    })
  );
  const scopedControlQuery = useQuery({
    ...scopedOptions,
    enabled: plan.useScopedControlPoll,
    refetchInterval: PROMPT_POST_CONTROL_POLL_MS,
    meta: {
      ...scopedOptions.meta,
      [RUNTIME_SCOPED_POLL_OBSERVER_META_KEY]: selfObserverId,
    },
  });
  return selectRuntimeSessionDetail({
    detailData: detailQuery.data,
    plan,
    providedSession,
    scopedData: scopedControlQuery.data,
  });
}

export function useSessionRuntimeExtensions({
  eventSourceFactory,
  liveTailEnabled,
  promptDispatch,
  session: providedSession,
  sessionId,
  workspaceId,
}: {
  eventSourceFactory?: SessionStreamEventSourceFactory;
  liveTailEnabled: boolean;
  promptDispatch: SessionPromptDispatchStore;
  /** Session detail already owned by the enclosing window/view, avoiding a duplicate detail fetch. */
  session?: SessionPayload;
  sessionId: string;
  workspaceId: string;
}) {
  const aui = useAui();
  const computerId = useCurrentComputerId();
  const hasLocalRuntimeTail = useSelector(
    promptDispatch,
    snapshot => snapshot.context.hasLocalRuntimeTail
  );
  const promptPending = useSelector(promptDispatch, snapshot => snapshot.context.pending);
  const key = sessionRowKeyFor({ id: sessionId, computerId });
  const liveTailSuppressed = useSelector(
    sessionStore,
    snapshot => (snapshot.context.liveTailSuppressions[key] ?? 0) > 0
  );
  const streamResetGeneration = useSelector(
    promptDispatch,
    snapshot => snapshot.context.streamResetGeneration
  );
  const controlPolling = liveTailEnabled && promptPending;
  const sessionData = useRuntimeSessionDetail({
    computerId,
    controlPolling,
    liveTailEnabled,
    liveTailSuppressed,
    providedSession,
    sessionId,
    workspaceId,
  });
  const controlInterval = controlPolling ? PROMPT_POST_CONTROL_POLL_MS : false;
  const transcript = useMergedSessionRuntimeTranscript({
    eventSourceFactory,
    hasLocalRuntimeTail,
    // The prompt response owns this turn. A parallel transcript could append the same text twice.
    liveTailEnabled: liveTailEnabled && !promptPending && !liveTailSuppressed,
    resetGeneration: streamResetGeneration,
    sessionId,
    sessionState: sessionData?.state,
    skipDetailQuery: true,
    workspaceId,
  });
  useSubagentRosterControlPoll({
    workspaceId,
    sessionId,
    enabled:
      controlPolling ||
      (liveTailEnabled && !liveTailSuppressed && sessionData?.state === "stopped"),
    intervalMs: controlInterval,
  });
  const clarifications = useSessionClarifications(workspaceId, sessionId, {
    enabled: liveTailEnabled,
    refetchInterval: controlPolling ? PROMPT_POST_CLARIFICATION_POLL_MS : false,
  });
  const inputs = useSessionInputs(workspaceId, sessionId, {
    enabled: liveTailEnabled,
    sessionState: sessionData?.state,
    ...(controlPolling ? { refetchInterval: PROMPT_POST_CONTROL_POLL_MS } : {}),
  });
  const {
    expiredInteractions,
    hasOpenDecision,
    hasPendingInputs,
    resolvedInteractions,
    rewindBlocked,
  } = useSessionDecisionState({
    transcript,
    workspaceId,
    sessionId,
    liveTailEnabled,
    clarifications,
    inputs,
    profileName: sessionData?.profile_name,
  });

  const resetRuntime = useCallback(() => {
    promptDispatch.trigger.conversationReset();
    aui.thread.reset();
  }, [aui, promptDispatch]);

  return {
    expiredInteractions,
    hasOpenDecision,
    hasPendingInputs,
    resolvedInteractions,
    resetRuntime,
    rewindBlocked,
    sessionRunning: sessionData ? isSessionRunning(sessionData) : false,
    profileName: sessionData?.profile_name,
    sessionInstanceId: sessionData?.instance_id,
    sessionArchived: Boolean(sessionData?.archived_at),
    sessionQuestionTurnId: sessionData && earlierQuestionTurn(sessionData),
    sessionRestart: sessionData?.restart,
    sessionResolved: sessionData !== undefined,
    transcript,
  };
}

const EMPTY_REQUEST_IDS: ReadonlySet<string> = new Set();

function useSessionDecisionState({
  transcript,
  workspaceId,
  sessionId,
  liveTailEnabled,
  clarifications,
  inputs,
  profileName,
}: {
  transcript: ReturnType<typeof useMergedSessionRuntimeTranscript>;
  workspaceId: string;
  sessionId: string;
  liveTailEnabled: boolean;
  clarifications: ReturnType<typeof useSessionClarifications>;
  inputs: ReturnType<typeof useSessionInputs>;
  /** The session's owner profile; it decides whether the catalog stream covers its reads. */
  profileName: string | undefined;
}) {
  const pendingPermissions = derivePendingPermissions(transcript.messages);
  const pendingClarifyIds = derivePendingClarifyRequestIds(transcript.messages);
  // Only an undecided ask on screen can be a decision the daemon settled behind the
  // transcript's back; with none, the settled-interaction read never runs. The same
  // map decides which asks are genuinely open: those keep the read on its cadence
  // and keep blocking rewind; settled ones do neither.
  const undecidedRequestIds = useMemo(() => {
    if (pendingPermissions.length === 0 && pendingClarifyIds.size === 0) return EMPTY_REQUEST_IDS;
    if (pendingPermissions.length === 0) return pendingClarifyIds;
    return new Set<string>([
      ...pendingPermissions.map(permissionOccurrenceKey),
      ...pendingClarifyIds,
    ]);
  }, [pendingClarifyIds, pendingPermissions]);
  const expiredInteractions = useSessionExpiredInteractions(workspaceId, sessionId, {
    enabled: liveTailEnabled && undecidedRequestIds.size > 0,
    undecidedRequestIds,
    profileName,
  });
  // A decided ask's receipt names who decided only from the daemon's resolved row; the
  // read runs while a receipt is on screen and re-reads once per new decision.
  const decidedRequestIds = deriveDecidedPermissionRequestIds(transcript.messages);
  const resolvedInteractions = useSessionResolvedInteractions(workspaceId, sessionId, {
    enabled: liveTailEnabled && decidedRequestIds.size > 0,
    decidedRequestIds,
  });
  const hasOpenPermission = pendingPermissions.some(
    permission => !expiredInteractions.has(permissionOccurrenceKey(permission))
  );
  const hasOpenDecision =
    hasOpenPermission ||
    clarifications.isPending ||
    clarifications.isError ||
    (clarifications.data?.length ?? 0) > 0;
  const hasPendingInputs =
    inputs.isPending || inputs.isError || (inputs.data?.inputs.length ?? 0) > 0;
  const rewindBlocked = hasOpenDecision || hasPendingInputs;

  return {
    expiredInteractions,
    hasOpenDecision,
    hasPendingInputs,
    resolvedInteractions,
    rewindBlocked,
  };
}
