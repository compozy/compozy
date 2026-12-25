import { type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/session_actions";
import { withSessionComputer } from "../lib/session-row-ref";
import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useRef } from "react";
import {
  isAuthoritativeRewindRefusal,
  type SessionRewindRequest,
} from "../adapters/session-rewind-api";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { rewindSession, SessionApiError, type SessionRewindResult } from "../adapters/session-api";
import { sessionKeys } from "../lib/query-keys";
import { invalidateSessionLiveQueries } from "../lib/session-query-invalidation";
import { withdrawSessionSearches } from "../lib/session-search-removal";
import { type SessionTranscriptData } from "../lib/session-transcript-query";
import { sessionDetailOptions, sessionTranscriptOptions } from "../lib/query-options";

export interface SessionRewindVariables {
  idempotencyKey: string;
  messageId: string;
  sessionId: string;
  signal: AbortSignal;
  /**
   * Explicit preview-locked request for `SessionRewindDialog`. When supplied, submit never
   * silently re-reads the transcript cache; the dialog owns attempt release via
   * `isAuthoritativeRewindRefusal`.
   */
  lockedRequest?: SessionRewindRequest;
}

function rewindFence(
  queryClient: ReturnType<typeof useQueryClient>,
  workspaceId: string,
  sessionId: string,
  computerId: ComputerId,
  locale: Locale
) {
  const transcript = queryClient.getQueryData<SessionTranscriptData>(
    sessionKeys.forComputer(computerId).transcript(workspaceId, sessionId)
  );
  const head = transcript?.pages[0];
  if (!head) {
    throw new SessionApiError(
      m.session_actions_cannot_rewind_session_session_id_before_its_transcript(
        {
          session_id: sessionId,
        },
        { locale }
      ),
      409,
      sessionId
    );
  }

  return {
    expected_epoch: head.epoch,
    expected_generation: head.generation,
    expected_max_sequence: head.max_sequence,
  };
}

function shouldReleaseEditAttempt(error: unknown): boolean {
  if (isAuthoritativeRewindRefusal(error)) return true;
  return (
    error instanceof SessionApiError &&
    error.code === null &&
    error.status >= 400 &&
    error.status < 500 &&
    error.status !== 408 &&
    error.status !== 429
  );
}

/**
 * Rewinds one workspace-scoped session from a durable transcript message. The
 * returned transcript fence is daemon-owned; the client never derives it from
 * display order or a local runtime tail. Refreshes the owner before mutation so
 * cached profile names cannot survive a profile rename.
 */
export function useSessionRewind(workspaceId: string) {
  const locale = useLocale();

  const computerId = useCurrentComputerId();
  const keys = sessionKeys.forComputer(computerId);
  const queryClient = useQueryClient();
  const attempt = useRef<{ identity: string; request: SessionRewindRequest } | null>(null);

  return useMutation<SessionRewindResult, Error, SessionRewindVariables>({
    mutationKey: keys.rewindConversation(workspaceId),
    mutationFn: async ({ idempotencyKey, lockedRequest, messageId, sessionId, signal }) => {
      let request: SessionRewindRequest;
      if (lockedRequest) {
        request = lockedRequest;
      } else {
        const identity = JSON.stringify([
          computerId,
          workspaceId,
          sessionId,
          messageId,
          idempotencyKey,
        ]);
        if (attempt.current?.identity !== identity) {
          attempt.current = {
            identity,
            request: {
              ...rewindFence(queryClient, workspaceId, sessionId, computerId, locale),
              idempotency_key: idempotencyKey,
              message_id: messageId,
            },
          };
        }
        // A receipt replays only the original key AND fence, even after cache removal.
        request = attempt.current.request;
      }
      const parent = await queryClient.fetchQuery({
        ...sessionDetailOptions(workspaceId, sessionId, computerId),
        staleTime: 0,
      });
      const rewind = isRemoteComputerId(computerId)
        ? rewindSession(workspaceId, sessionId, parent.profile_name, request, signal, computerId)
        : rewindSession(workspaceId, sessionId, parent.profile_name, request, signal);
      try {
        return await rewind;
      } catch (error) {
        if (!lockedRequest && shouldReleaseEditAttempt(error)) {
          attempt.current = null;
        }
        throw error;
      }
    },
    onSuccess: async (result, { sessionId }) => {
      withdrawSessionSearches(queryClient, computerId);
      queryClient.setQueryData(
        keys.detail(workspaceId, sessionId),
        withSessionComputer(result.session, computerId)
      );
      queryClient.removeQueries({
        exact: true,
        queryKey: keys.transcript(workspaceId, sessionId),
      });
      await Promise.all([
        invalidateSessionLiveQueries(queryClient, workspaceId, sessionId, computerId),
        queryClient.invalidateQueries({
          queryKey: keys.checkpointsRoot(workspaceId, sessionId),
        }),
        queryClient.invalidateQueries({
          queryKey: keys.rewindPreviewRoot(workspaceId, sessionId),
        }),
        // The rewind stops the turn and cancels its open clarification. The replaced transcript
        // arrives without a live clarify frame, so reread the pending projection here.
        queryClient.invalidateQueries({
          queryKey: keys.clarifications(workspaceId, sessionId),
          exact: true,
        }),
        queryClient.fetchInfiniteQuery(
          sessionTranscriptOptions(workspaceId, sessionId, computerId, locale)
        ),
      ]);
    },
  });
}
