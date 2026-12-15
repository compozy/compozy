import { useCallback, useMemo } from "react";
import { useAui } from "@assistant-ui/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useSelector } from "@xstate/store-react";

import type { SessionPromptDispatchStore } from "@/components/assistant-ui/session-prompt-dispatch-store";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { useProfileReadScopeParams } from "@/systems/profiles";
import { derivePendingClarifyRequestIds } from "../lib/clarify-event";
import {
  deriveDecidedPermissionRequestIds,
  derivePendingPermissions,
} from "../lib/pending-permissions";
import { sessionDetailOptions, sessionScopedDetailOptions } from "../lib/query-options";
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
 * While a prompt POST streams, the transcript SSE stays closed (HTTP/1.1 pool)
 * and the POST owns active-turn data; a bounded 1s control poll — session
 * detail, queue, pending decisions, subagent roster — owns control-plane freshness until the
 * live tail reopens at the durable cursor on settle (Part II topology).
 */
export const PROMPT_POST_CONTROL_POLL_MS = 1_000;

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
  const queryClient = useQueryClient();
  const profileParams = useProfileReadScopeParams();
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
  const scopedOptions = sessionScopedDetailOptions(
    sessionId,
    isRemoteComputerId(computerId) ? { all_profiles: true } : profileParams,
    { computerId, enabled: false }
  );
  const hasScopedObserver =
    providedSession !== undefined &&
    (queryClient
      .getQueryCache()
      .find({ queryKey: scopedOptions.queryKey, exact: true })
      ?.getObserversCount() ?? 0) > 0;
  const useScopedControlPoll =
    providedSession !== undefined && controlPolling && !liveTailSuppressed && hasScopedObserver;
  const useDetailQuery =
    (providedSession === undefined && liveTailEnabled && !liveTailSuppressed) ||
    (providedSession !== undefined && controlPolling && !liveTailSuppressed && !hasScopedObserver);
  const detailQuery = useQuery({
    ...sessionDetailOptions(workspaceId, sessionId, computerId),
    enabled: useDetailQuery,
    ...(controlPolling ? { refetchInterval: PROMPT_POST_CONTROL_POLL_MS } : {}),
  });
  const scopedControlQuery = useQuery({
    ...scopedOptions,
    enabled: useScopedControlPoll,
    refetchInterval: PROMPT_POST_CONTROL_POLL_MS,
  });
  const sessionData =
    (useScopedControlPoll ? scopedControlQuery.data : undefined) ??
    (useDetailQuery ? detailQuery.data : undefined) ??
    providedSession ??
    detailQuery.data;
  const transcript = useMergedSessionRuntimeTranscript({
    eventSourceFactory,
    hasLocalRuntimeTail,
    // The prompt response is already the live source for its turn. Suspending
    // the parallel transcript SSE leaves an HTTP/1.1 connection available for
    // approval, clarification, cancel, and other control requests.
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
    intervalMs: controlPolling ? PROMPT_POST_CONTROL_POLL_MS : false,
  });
  const clarifications = useSessionClarifications(workspaceId, sessionId, {
    enabled: liveTailEnabled,
    refetchInterval: controlPolling ? PROMPT_POST_CONTROL_POLL_MS : false,
  });
  const inputs = useSessionInputs(workspaceId, sessionId, {
    enabled: liveTailEnabled,
    sessionState: sessionData?.state,
    ...(controlPolling ? { refetchInterval: PROMPT_POST_CONTROL_POLL_MS } : {}),
  });
  const { expiredInteractions, resolvedInteractions, rewindBlocked } = useSessionDecisionState({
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
    resolvedInteractions,
    resetRuntime,
    rewindBlocked,
    sessionRunning: sessionData ? isSessionRunning(sessionData) : false,
    profileName: sessionData?.profile_name,
    sessionArchived: Boolean(sessionData?.archived_at),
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
  const rewindBlocked =
    hasOpenPermission ||
    clarifications.isPending ||
    clarifications.isError ||
    (clarifications.data?.length ?? 0) > 0 ||
    inputs.isPending ||
    inputs.isError ||
    (inputs.data?.inputs.length ?? 0) > 0;

  return { expiredInteractions, resolvedInteractions, rewindBlocked };
}
