import { reconcileAdmittedPrompt } from "@compozy/client-core";
import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/session_actions";
import { createSessionBrowserDrafts } from "../lib/session-browser-annotations";
import { sessionRowKeyFor } from "../lib/session-row-ref";
import { startTransition, useMemo, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { useChatRuntime } from "@assistant-ui/react-ai-sdk";
import type { UIMessage } from "ai";

import { computerApiPath } from "@/lib/api-client";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { modelCatalogKeys } from "@/systems/model-catalog";

import type { SessionPromptDispatchStore } from "@/components/assistant-ui/session-prompt-dispatch-store";
import { transcriptToolMode } from "../lib/session-tool-details";
import { sessionKeys } from "../lib/query-keys";
import {
  invalidateSessionLiveQueries,
  invalidateSessionMutationQueries,
} from "../lib/session-query-invalidation";
import { promptRebindsRuntime } from "../lib/session-prompt-rebind";
import { settleDetachedPrompt, type SessionPromptOutcome } from "../lib/session-detached-prompt";
import { createGoalAwareFetch, GoalCommandFailure } from "../lib/session-goal-chat-transport";
import {
  completeWhenResponseBodySettles,
  createSessionPromptChatTransport,
  type SessionPromptRequestBody,
} from "../lib/session-prompt-chat-transport";
import {
  isSendAcknowledgmentLost,
  type SessionSendEnvelope,
} from "../lib/session-unconfirmed-send";
import { discardSessionTerminalQuote } from "../lib/session-terminal-quote";
import { applyTerminalQuoteToPromptMessage } from "../lib/session-terminal-quote-prompt";
import {
  discardRefusedPromptMessage,
  type SessionPromptRecovery,
  type SessionPromptRecoveryScope,
} from "../lib/session-prompt-recovery";
import {
  dismissSessionPromptNotSent,
  notifySessionPromptNotSent,
  notifySessionPromptUnconfirmed,
  SESSION_REBIND_TIMEOUT_CODE,
} from "../lib/session-prompt-refusal";
import { sessionStore } from "../stores/session-store";
import type { SessionPromptRuntimeSnapshot } from "../contexts/session-prompt-runtime-context-value";
import type { SessionPayload } from "../types";
import { getSessionPromptRuntimeSnapshot } from "./use-session-prompt-runtime";
import { useSessionAttachmentAdapter } from "./use-session-attachment-adapter";
import { useOptionalSessionPromptRuntimeContext } from "./use-session-prompt-runtime-context";
import { loopsKeys } from "@/systems/loops";
import { fetchSessionTranscript } from "../adapters/session-api";
import { SessionApiError } from "../adapters/session-api-errors";
import { sessionTranscriptOptions } from "../lib/session-transcript-options";
import { type SessionTranscriptData } from "../lib/session-transcript-query";

type QueryClient = ReturnType<typeof useQueryClient>;

/** The durable identity a prompt POST carries; every outcome settles only that prompt's draft. */
function promptRequestMessageId(body: BodyInit | null | undefined): string | null {
  if (typeof body !== "string") return null;
  try {
    const parsed: unknown = JSON.parse(body);
    if (typeof parsed !== "object" || parsed === null || !("message_id" in parsed)) return null;
    return typeof parsed.message_id === "string" ? parsed.message_id : null;
  } catch {
    return null;
  }
}

function promptRuntimeClosedError(locale: Locale): DOMException {
  return new DOMException(
    m.session_actions_the_session_runtime_closed_before_the_daemon_answered({}, { locale }),
    "AbortError"
  );
}

/**
 * The identity and content of the prompt on the wire, retained so a POST that
 * loses its acknowledgment mid-turn stays retryable by the same identity.
 */
function envelopeFromPromptBody(
  body: SessionPromptRequestBody,
  runtime: SessionPromptRuntimeSnapshot | null
): SessionSendEnvelope {
  const text: string[] = [];
  for (const message of body.messages) {
    for (const part of message.parts) {
      if (part.type === "text" && part.text.length > 0) text.push(part.text);
    }
  }
  return {
    action: "prompt",
    ...(body.browser_annotations ? { browserAnnotations: body.browser_annotations } : {}),
    attachments: body.attachments ?? [],
    expectedTurnId: null,
    identity: { idempotencyKey: body.idempotency_key, messageId: body.message_id },
    runtime,
    text: text.join("\n"),
  };
}

function buildSessionRuntimeConfig(
  queryClient: QueryClient,
  recoveryScope: SessionPromptRecoveryScope,
  promptDispatch: SessionPromptDispatchStore,
  promptRecovery: SessionPromptRecovery,
  promptOutcome: SessionPromptOutcome,
  annotations: ReturnType<typeof createSessionBrowserDrafts>,
  getRuntimeSnapshot?: () => SessionPromptRuntimeSnapshot | null,
  idempotencyKeys?: Map<string, string>,
  preparedUserMessages?: Map<string, UIMessage>,
  readOnly = false,
  locale: Locale = getLocale()
) {
  const { computerId, workspaceId, sessionId } = recoveryScope;
  const keys = sessionKeys.forComputer(computerId);
  const sessionKey = sessionRowKeyFor({ id: sessionId, computerId });
  const goalAwareFetch = createGoalAwareFetch(
    {
      onRequest: () => {
        sessionStore.trigger.goalErrorAcknowledged({ sessionId: sessionKey });
      },
      onResult: (result, requestText) => {
        sessionStore.trigger.goalCommandReported({
          sessionId: sessionKey,
          result,
          ...(requestText === null || requestText === undefined ? {} : { command: requestText }),
        });
        if (result.snapshot !== null || result.outcome === "cleared") {
          queryClient.setQueryData(keys.goal(workspaceId, sessionId), {
            goal: result.snapshot,
          });
        }
        if (isRemoteComputerId(computerId)) return;
        const runId = result.snapshot?.run_id;
        if (runId) {
          void queryClient.invalidateQueries({
            queryKey: loopsKeys.runDetail(workspaceId, runId),
          });
        }
        void queryClient.invalidateQueries({
          queryKey: loopsKeys.runsByWorkspace(workspaceId),
        });
      },
    },
    locale
  );
  const trackedFetch: typeof globalThis.fetch = async (input, init) => {
    if (readOnly)
      throw new Error(m.session_actions_this_session_history_is_read_only({}, { locale }));
    const controller = new AbortController();
    const upstreamSignal = init?.signal;
    const messageId = promptRequestMessageId(init?.body);
    // The transport records the prompt before it calls fetch; a later send replaces the record.
    const envelope = promptDispatch.getSnapshot().context.prompt?.envelope ?? null;
    // Read before dispatch. The control poll can receive the new binding before the answer.
    const rebindsRuntime = promptRebindsRuntime(
      init?.body,
      queryClient.getQueryData<SessionPayload>(keys.detail(workspaceId, sessionId))?.runtime
        .effective
    );
    let answered = false;
    let detached = false;
    let request: Promise<Response> | null = null;
    let detach = () => {};
    const runtimeClosed = new Promise<never>((_resolve, reject) => {
      detach = () => {
        detached = true;
        reject(promptRuntimeClosedError(locale));
      };
    });
    // Observed only through the races below; teardown after the answer must not surface it.
    runtimeClosed.catch(() => undefined);
    const abortFromUpstream = () => {
      if (answered) {
        controller.abort(upstreamSignal?.reason);
        return;
      }
      detach();
    };
    if (upstreamSignal?.aborted) {
      promptOutcome.returned(messageId);
      throw promptRuntimeClosedError(locale);
    }
    upstreamSignal?.addEventListener("abort", abortFromUpstream, { once: true });
    promptDispatch.trigger.requestStarted({ at: Date.now(), controller });
    let responseOwnsCompletion = false;
    let requestCompleted = false;
    const completeRequest = () => {
      if (requestCompleted) return;
      requestCompleted = true;
      upstreamSignal?.removeEventListener("abort", abortFromUpstream);
      promptDispatch.trigger.requestCompleted({ controller });
    };
    try {
      // Local HTTP/1.1 browsers have a small per-origin connection pool. The
      // desktop already owns several long-lived SSE connections, so a slow
      // provider discovery can otherwise queue the prompt behind the model
      // catalog. Prompt dispatch is the user-driven operation, so release any
      // optional catalog reads first; the selector's explicit refresh remains
      // available when the operator next needs discovery.
      await Promise.race([
        queryClient.cancelQueries({ queryKey: modelCatalogKeys.all }),
        runtimeClosed,
      ]);
      request = goalAwareFetch(input, { ...init, signal: controller.signal });
      const response = await Promise.race([request, runtimeClosed]);
      answered = true;
      promptDispatch.trigger.promptAnswered({ status: response.status });
      if (response.ok) {
        promptOutcome.accepted(messageId);
        // The catalog rows show the bound runtime; reread them now rather than
        // waiting for the turn to end or the throttled catalog-stream wake.
        if (rebindsRuntime) {
          void invalidateSessionLiveQueries(queryClient, workspaceId, sessionId, computerId);
        }
        // The POST streams the assistant, not the daemon's verified user-input
        // metadata. Read that input once while the parallel transcript SSE is
        // suspended, retaining its cursor and every streaming assistant message.
        if (messageId !== null) {
          void fetchSessionTranscript(
            workspaceId,
            sessionId,
            transcriptToolMode(queryClient, computerId),
            controller.signal,
            computerId
          )
            .then(async transcript => {
              // A cold composer may send before its first history read finishes.
              // Join that canonical read before merging, so its older snapshot
              // cannot discard the admitted input and its verified directives.
              await queryClient.ensureInfiniteQueryData(
                sessionTranscriptOptions(workspaceId, sessionId, computerId, locale)
              );
              if (controller.signal.aborted) return;
              queryClient.setQueryData<SessionTranscriptData>(
                keys.transcript(workspaceId, sessionId),
                current => reconcileAdmittedPrompt(current, transcript, messageId)
              );
            })
            .catch(error => {
              if (!controller.signal.aborted) {
                console.warn(
                  "Could not reconcile the admitted prompt; the live tail will retry",
                  error
                );
              }
            });
        }
      }
      responseOwnsCompletion = true;
      return completeWhenResponseBodySettles(response, completeRequest);
    } catch (error) {
      if (detached) {
        if (request) settleDetachedPrompt(request, messageId, envelope, promptOutcome, locale);
        else promptOutcome.returned(messageId);
      } else if (!answered && controller.signal.aborted) {
        // An operator cancel aborts the request before any answer: nothing comes back to restore.
        promptOutcome.canceled(messageId);
      }
      throw error;
    } finally {
      if (!responseOwnsCompletion) {
        completeRequest();
      }
    }
  };
  return {
    transport: createSessionPromptChatTransport(
      {
        api: computerApiPath(
          computerId,
          `/api/workspaces/${encodeURIComponent(workspaceId)}/sessions/${encodeURIComponent(sessionId)}/prompt`
        ),
        fetch: trackedFetch,
        getBrowserAnnotations: annotations.prepare,
        ...(getRuntimeSnapshot ? { getRuntimeSnapshot } : {}),
        ...(idempotencyKeys ? { idempotencyKeys } : {}),
        ...(preparedUserMessages ? { preparedUserMessages } : {}),
        onPromptPrepared: request => {
          promptRecovery.stage(recoveryScope, request.body.message_id, request);
          promptDispatch.trigger.promptPrepared({
            envelope: envelopeFromPromptBody(request.body, getRuntimeSnapshot?.() ?? null),
          });
          discardSessionTerminalQuote(sessionKey);
        },
        prepareUserMessage: message => applyTerminalQuoteToPromptMessage(sessionKey, message),
      },
      locale
    ),
    onFinish: () => {
      startTransition(() => {
        void invalidateSessionMutationQueries(queryClient, workspaceId, sessionId, computerId);
      });
    },
  };
}

/** Connects session dispatch and recovery to chat streaming and session-scoped completion events. */
export function useSessionChatRuntime({
  profile,
  computerId,
  sessionId,
  workspaceId,
  promptDispatch,
  promptRecovery,
  readOnly = false,
}: SessionPromptRecoveryScope & {
  profile?: string;
  promptDispatch: SessionPromptDispatchStore;
  promptRecovery: SessionPromptRecovery;
  readOnly?: boolean;
}) {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const promptRuntime = useOptionalSessionPromptRuntimeContext();
  const [idempotencyKeys] = useState(() => new Map<string, string>());
  const annotations = useMemo(
    () => createSessionBrowserDrafts(sessionId, { workspaceId, computerId, profile }),
    [sessionId, workspaceId, computerId, profile]
  );
  const [preparedUserMessages] = useState(() => new Map<string, UIMessage>());
  const attachmentAdapter = useSessionAttachmentAdapter(workspaceId, sessionId, computerId);
  const recoveryScope = { computerId, workspaceId, sessionId };
  const sessionKey = sessionRowKeyFor({ id: sessionId, computerId });
  const consumeDraft = (messageId: string | null) => {
    if (messageId !== null) promptRecovery.acknowledge(recoveryScope, messageId);
    attachmentAdapter.acknowledgeSentFiles();
  };
  const restoreDraft = (messageId: string | null, refusalReason?: string) => {
    const files = attachmentAdapter.recoverSentFiles();
    if (messageId !== null) promptRecovery.recover(recoveryScope, messageId, files, refusalReason);
  };
  // The app-scoped owner keeps the identity for Retry even when this session's page is gone.
  const retainUnconfirmed = (envelope: SessionSendEnvelope) => {
    promptRecovery.retainUnconfirmed(recoveryScope, envelope);
    consumeDraft(envelope.identity.messageId);
  };
  const promptOutcome: SessionPromptOutcome = {
    accepted: messageId => {
      annotations.accept(messageId);
      dismissSessionPromptNotSent(sessionKey);
      consumeDraft(messageId);
    },
    canceled: consumeDraft,
    returned: restoreDraft,
    notSent: (messageId, reason) => {
      restoreDraft(messageId, reason ?? undefined);
      notifySessionPromptNotSent(reason, sessionKey, locale);
    },
    unconfirmed: envelope => {
      retainUnconfirmed(envelope);
      notifySessionPromptUnconfirmed(sessionKey, locale);
    },
  };
  const runtimeConfig = buildSessionRuntimeConfig(
    queryClient,
    recoveryScope,
    promptDispatch,
    promptRecovery,
    promptOutcome,
    annotations,
    promptRuntime ? () => getSessionPromptRuntimeSnapshot(promptRuntime) : undefined,
    idempotencyKeys,
    preparedUserMessages,
    readOnly,
    locale
  );

  const onError = (error: Error) => {
    // A POST with no authoritative answer — no response at all, or a 5xx that
    // may have followed durable acceptance — may still have been recorded: the
    // identity is retained as pending-ack and the tail reopens at once (Part II
    // topology). A 2xx accepted the turn (it continues detached if the body
    // breaks later; the draft was already consumed). A 4xx or a structured
    // rebind timeout refused it before admission, so the draft comes back.
    const prompt = promptDispatch.getSnapshot().context.prompt;
    const answered = prompt?.answeredStatus ?? null;
    const messageId = prompt?.envelope.identity.messageId ?? null;
    const refused =
      answered !== null &&
      ((answered >= 400 && answered < 500) ||
        (error instanceof SessionApiError && error.code === SESSION_REBIND_TIMEOUT_CODE));
    const unconfirmed =
      prompt !== null &&
      !refused &&
      (answered === null || answered >= 500) &&
      isSendAcknowledgmentLost(error);
    promptDispatch.trigger.promptFailed();
    if (unconfirmed) {
      retainUnconfirmed(prompt.envelope);
      return;
    }
    if (refused) {
      // Only an authoritative refusal can evict the optimistic user message.
      void discardRefusedPromptMessage(runtime, messageId);
      promptOutcome.notSent(
        messageId,
        error instanceof GoalCommandFailure ? error.guidance : error.message.trim() || null
      );
      return;
    }
    restoreDraft(messageId);
  };

  const runtime = useChatRuntime({
    transport: runtimeConfig.transport,
    onError,
    /**
     * Emits a draft handoff only for the matching successful operator prompt.
     * The draft itself settles with the POST's answer (see trackedFetch): an
     * abort here can be a runtime teardown whose prompt is still awaiting one.
     */
    onFinish: ({ isError, isAbort, isDisconnect, finishReason, message, messages }) => {
      const prompt = promptDispatch.getSnapshot().context.prompt;
      const submitted = messages.filter(item => item.role === "user").at(-1);
      if (
        !isError &&
        !isAbort &&
        !isDisconnect &&
        finishReason === "stop" &&
        prompt?.answeredStatus === 200 &&
        submitted?.id === prompt.envelope.identity.messageId &&
        /^\/goal\s+draft\s+\S/.test(prompt.envelope.text.trim())
      ) {
        // Earlier text parts may describe tool work; only the final answer is the proposal.
        const proposal = message.parts
          .filter(part => part.type === "text")
          .at(-1)
          ?.text.trim();
        if (proposal) {
          sessionStore.trigger.goalDraftCompleted({
            sessionId: sessionKey,
            text: `/goal ${proposal}`,
          });
        }
      }
      runtimeConfig.onFinish();
    },
    adapters: { attachments: attachmentAdapter },
  });
  return {
    runtime,
    // Capture the transport, not the UI thread proxy which disappears on navigation.
    sendDetachedPrompt: async (message: UIMessage) => {
      try {
        const stream = await runtimeConfig.transport.sendMessages({
          abortSignal: undefined,
          chatId: sessionId,
          messageId: undefined,
          messages: [message],
          trigger: "submit-message",
        });
        await stream.cancel();
        runtimeConfig.onFinish();
      } catch (error) {
        onError(error instanceof Error ? error : new Error(String(error)));
        throw error;
      }
    },
  };
}
