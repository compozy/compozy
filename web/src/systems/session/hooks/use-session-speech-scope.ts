import { use, useId, useLayoutEffect, useMemo } from "react";
import { useSelector } from "@xstate/store-react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isRemoteComputerId, onAccountScopeEvicted } from "@/lib/computer-scope";
import { PROFILE_AGGREGATE, useProfileReadScopeParams } from "@/systems/profiles";
import { useSessionSpeechDevice } from "./use-session-speech-device";
import { sessionSpeech } from "../lib/session-speech-coordinator";
import { SpeechContext } from "../lib/session-speech-context";
import { speechMessageHasFailedTurn } from "../lib/session-speech-failure";
import { sameSpeechScope } from "../lib/session-speech-types";
import {
  SessionTransportContext,
  SessionTranscriptHasOlderContext,
  SessionTranscriptMessagesContext,
  SessionTranscriptStatusContext,
} from "../lib/session-transcript-thread-context-value";

/** Owner lifetime is the pane, not the virtualized message row. */
export function useSessionSpeechScope(
  sessionId: string,
  workspaceId: string,
  readOnly: boolean,
  sessionProfileName?: string
) {
  const computerId = useCurrentComputerId();
  const profile = useProfileReadScopeParams();
  // A foreign read-only session is authorized by the aggregate fallback, not by
  // the expected scoped 404. Remote session windows always use that aggregate lens.
  const profileKey =
    isRemoteComputerId(computerId) ||
    "all_profiles" in profile ||
    (readOnly && !!sessionProfileName && sessionProfileName !== profile.profile)
      ? PROFILE_AGGREGATE
      : profile.profile.trim();
  const ownerId = useId();
  const scope = useMemo(
    () => ({ ownerId, computerId, workspaceId, sessionId, profileKey }),
    [ownerId, computerId, workspaceId, sessionId, profileKey]
  );
  const device = useSessionSpeechDevice();
  const value = useMemo(() => ({ scope, device }), [scope, device]);
  const resetAt = use(SessionTransportContext)?.historyReset?.at;
  useLayoutEffect(() => {
    if (resetAt !== undefined) sessionSpeech.stopScope(scope);
  }, [resetAt, scope]);
  useLayoutEffect(() => {
    const stop = () => sessionSpeech.stopScope(scope);
    const unregister = onAccountScopeEvicted(stop);
    window.addEventListener("pagehide", stop);
    return () => {
      unregister();
      window.removeEventListener("pagehide", stop);
      stop();
    };
  }, [scope]);
  return value;
}

export function useSpeechHistoryGuard() {
  const context = use(SpeechContext);
  const messages = use(SessionTranscriptMessagesContext);
  const hasOlder = use(SessionTranscriptHasOlderContext);
  const status = use(SessionTranscriptStatusContext);
  const key = useSelector(sessionSpeech.store, snapshot => snapshot.context.key);
  useLayoutEffect(() => {
    if (!context || !key || !sameSpeechScope(key, context.scope) || key.sourceSessionId) return;
    const message = messages?.find(item => item.id === key.messageId);
    // A bounded page window may evict the playing message while it still exists.
    // Only a complete history can establish absence; transport resets stop the scope separately.
    if (
      status === "error" ||
      (message && speechMessageHasFailedTurn(message)) ||
      (hasOlder === false && messages && !message)
    )
      sessionSpeech.stop(key);
  }, [context, hasOlder, key, messages, status]);
}
