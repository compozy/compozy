import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/web_core";
import { useEffect } from "react";
import { useSelector } from "@xstate/store-react";
import { toast } from "@compozy/ui";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { createClientId } from "@/lib/client-id";
import { awaitStoreRequest } from "@/lib/store-request";
import {
  canEditQueuedPrompt,
  canSteerQueuedPrompt,
  describeQueuedPromptRefusal,
  findUnconfirmedSend,
  queueCapFromInputs,
  queuedPromptsFromInputs,
  SessionBusyInputRefusalError,
  sessionPromptRecovery,
  sessionSendOutcomeFromResult,
  useCancelSessionInput,
  useClearSessionInputs,
  usePromoteSessionInput,
  useReplaceSessionInput,
  useSendSessionPrompt,
  useSessionInputs,
  type QueuedPrompt,
  type SessionState,
  type SessionBusyInputAction,
  type SessionBusyInputDraft,
  type SessionBusyInputHandler,
  type SessionPromptRuntimeSnapshot,
  type SessionSendEnvelope,
  type SessionSendOutcome,
  type UnconfirmedSend,
} from "@/systems/session";

import {
  isBusyInputPending,
  type SessionBusyInputSettlement,
  type SessionPageControlsStore,
} from "./session-page-controls-store";

interface UseSessionBusyInputControlsOptions {
  activeTurnId: string;
  getRuntimeSnapshot?: () => SessionPromptRuntimeSnapshot | null;
  liveDataEnabled: boolean;
  promptControlsAvailable: boolean;
  sessionId: string;
  sessionState: SessionState;
  store: SessionPageControlsStore;
  workspaceId: string;
}

export function useSessionBusyInputControls({
  activeTurnId,
  getRuntimeSnapshot,
  liveDataEnabled,
  promptControlsAvailable,
  sessionId,
  sessionState,
  store,
  workspaceId,
}: UseSessionBusyInputControlsOptions) {
  const locale = useLocale();

  const computerId = useCurrentComputerId();
  const sendMutation = useSendSessionPrompt({ workspaceId });
  const inputs = useSessionInputs(workspaceId, sessionId, {
    enabled: liveDataEnabled,
    sessionState,
  });
  const cancelInput = useCancelSessionInput(workspaceId, sessionId);
  const replaceInput = useReplaceSessionInput(workspaceId, sessionId);
  const promoteInput = usePromoteSessionInput(workspaceId, sessionId);
  const clearInputs = useClearSessionInputs(workspaceId, sessionId);
  // A streaming prompt POST that lost its acknowledgment mid-turn is retained
  // here too: one unconfirmed model for every send this window made. The
  // app-scoped recovery owner also hands over sends lost while no page of this
  // session was mounted (a detached send), and takes back what this page still
  // holds: the store of a page ends with it.
  useEffect(() => {
    const scope = { computerId, workspaceId, sessionId };
    const unsubscribe = sessionPromptRecovery.subscribeUnconfirmed(scope, envelope => {
      store.trigger.sendUnconfirmedObserved({ send: envelope });
    });
    return () => {
      unsubscribe();
      for (const send of store.getSnapshot().context.unconfirmedSends) {
        sessionPromptRecovery.retainUnconfirmed(scope, send);
      }
    };
  }, [computerId, sessionId, store, workspaceId]);
  const unconfirmedSends = useSelector(store, snapshot => snapshot.context.unconfirmedSends);
  const refusalQueueCap = useSelector(store, snapshot => snapshot.context.queueCap);
  // The queue list owns the cap, so "full" reads before any refusal; the cap a
  // `queue_full` refusal named is only the fallback for a daemon without the summary.
  const queueCap = queueCapFromInputs(inputs.data) ?? refusalQueueCap;
  const queuedPrompts: QueuedPrompt[] = queuedPromptsFromInputs(
    inputs.data?.inputs,
    workspaceId,
    sessionId,
    computerId,
    locale
  );
  const pending =
    isBusyInputPending(store.getSnapshot().context) ||
    cancelInput.isPending ||
    replaceInput.isPending ||
    promoteInput.isPending ||
    clearInputs.isPending;

  /**
   * One send on the wire, identity minted here so the client can retain it: a
   * lost acknowledgment keeps the whole envelope, and Retry replays it byte for
   * byte (invariant 8). `retryOf` names the unconfirmed row being replayed.
   */
  const dispatchEnvelope = (
    envelope: SessionSendEnvelope,
    retryOf?: string
  ): Promise<SessionSendOutcome | void> =>
    requestBusyInput(
      store,
      () =>
        store.trigger.busyInputRequested({
          execute: () =>
            sendMutation.mutateAsync({
              id: sessionId,
              idempotencyKey: envelope.identity.idempotencyKey,
              message: envelope.text,
              messageId: envelope.identity.messageId,
              // The idle prompt carries no verb: the daemon resolves it (or replays it) as sent.
              ...(envelope.action === "prompt" ? {} : { mode: envelope.action }),
              ...(envelope.expectedTurnId ? { expectedTurnId: envelope.expectedTurnId } : {}),
              ...(envelope.browserAnnotations
                ? { browserAnnotations: envelope.browserAnnotations }
                : {}),
              ...(envelope.attachments.length > 0 ? { attachments: envelope.attachments } : {}),
              ...(envelope.runtime ? { runtime: envelope.runtime } : {}),
            }),
          kind: envelope.action,
          message: envelope.text,
          send: envelope,
          ...(retryOf !== undefined ? { retryOf } : {}),
        }),
      locale
    );

  /**
   * Every busy verb goes through one gate. A gate that cannot honor the send
   * rejects with its reason (US-004.AC-3) — never a silent no-op — and the
   * daemon's answer resolves as the disposition envelope. The known active turn
   * rides along as a strict fence; when the poll has not reported one yet the
   * daemon resolves the live turn itself (invariant 6).
   */
  const submitBusyInput = (
    action: SessionBusyInputAction,
    draft: SessionBusyInputDraft
  ): Promise<SessionSendOutcome | void> => {
    const text = draft.message.trim();
    const attachmentCount = draft.attachments.length;
    if (!promptControlsAvailable) {
      return Promise.reject(
        new SessionBusyInputRefusalError({ attachmentCount, code: "session_not_promptable" })
      );
    }
    if (isBusyInputPending(store.getSnapshot().context)) {
      return Promise.reject(
        new SessionBusyInputRefusalError({ attachmentCount, code: "send_in_flight" })
      );
    }
    if (text.length === 0 && attachmentCount === 0) {
      return Promise.resolve();
    }
    return dispatchEnvelope({
      action,
      attachments: draft.attachments,
      ...(draft.browserAnnotations ? { browserAnnotations: draft.browserAnnotations } : {}),
      expectedTurnId: activeTurnId.length > 0 ? activeTurnId : null,
      identity: { idempotencyKey: createClientId(), messageId: createClientId() },
      runtime: getRuntimeSnapshot?.() ?? null,
      text,
    });
  };

  /**
   * Retry replays the retained identity exactly as it left: same content,
   * same fence, same runtime. The daemon answers with the recorded outcome
   * (`replayed`) or dispatches it once; either way the row resolves.
   */
  const handleRetryUnconfirmedSend = (id: string): Promise<SessionSendOutcome | void> => {
    const send: UnconfirmedSend | null = findUnconfirmedSend(unconfirmedSends, id);
    if (send === null) {
      return Promise.reject(
        new Error(m.web_core_there_is_no_unconfirmed_send_to_retry({}, { locale }))
      );
    }
    if (isBusyInputPending(store.getSnapshot().context)) {
      return Promise.reject(
        new SessionBusyInputRefusalError({
          attachmentCount: send.attachments.length,
          code: "send_in_flight",
        })
      );
    }
    return dispatchEnvelope(send, id);
  };

  const handleQueuePrompt: SessionBusyInputHandler = draft => submitBusyInput("queue", draft);
  const handleSteerPrompt: SessionBusyInputHandler = draft => submitBusyInput("steer", draft);

  return {
    /** Explicit clear-all; the strip confirms first and reports failure itself. */
    handleClearQueue: (expectedQueuedIds: string[]) => clearInputs.mutateAsync(expectedQueuedIds),
    handleDiscardUnconfirmedSend: (id: string) => {
      store.trigger.unconfirmedSendDiscarded({ id });
    },
    handleQueuePrompt,
    handleRemoveQueuedPrompt: (queueEntryId: string) => {
      cancelInput.mutate(queueEntryId, {
        onError: error => {
          const refusal = describeQueuedPromptRefusal(error, "remove", locale);
          if (!refusal) console.error("Failed to remove a queued prompt");
          toast.error(refusal ?? m.web_core_couldnt_remove_queued_prompt({}, { locale }));
        },
      });
    },
    handleReplaceQueuedPrompt: (prompt: QueuedPrompt, message: string) => {
      const text = message.trim();
      if (pending || text.length === 0 || !canEditQueuedPrompt(prompt)) {
        return Promise.reject(
          new Error(m.web_core_pending_input_replacement_is_not_available({}, { locale }))
        );
      }
      return replaceInput.mutateAsync({
        queueEntryId: prompt.id,
        request: { idempotency_key: createClientId(), message_id: createClientId(), text },
      });
    },
    handleRetryUnconfirmedSend,
    handleSteerPrompt,
    handleSteerQueuedPrompt: (prompt: QueuedPrompt) => {
      if (!promptControlsAvailable || pending || !canSteerQueuedPrompt(prompt)) {
        return;
      }
      promoteInput.mutate(
        {
          queueEntryId: prompt.id,
          request: {
            ...(activeTurnId.length > 0 ? { expected_turn_id: activeTurnId } : {}),
            idempotency_key: createClientId(),
            message_id: createClientId(),
            text: prompt.text,
          },
        },
        {
          onError: error => {
            const refusal = describeQueuedPromptRefusal(error, "steer", locale);
            if (!refusal) console.error("Failed to steer a queued prompt", error);
            toast.error(refusal ?? m.web_core_couldnt_steer_queued_prompt({}, { locale }));
          },
        }
      );
    },
    pending,
    queueCap,
    queuedPrompts,
    unconfirmedSends,
  };
}

function requestBusyInput(
  store: SessionPageControlsStore,
  request: () => void,
  locale: Locale = getLocale()
): Promise<SessionSendOutcome | void> {
  return awaitStoreRequest<
    { requestId: number },
    SessionBusyInputSettlement,
    SessionSendOutcome | void
  >({
    notAcceptedMessage: m.web_core_busy_input_request_was_not_accepted({}, { locale }),
    request,
    resolveSettlement: settlement => {
      if (settlement.outcome === "failed") throw settlement.error;
      return sessionSendOutcomeFromResult(settlement.result) ?? undefined;
    },
    subscribeAccepted: listener => store.on("busyInputAccepted", listener),
    subscribeSettled: listener => store.on("busyInputSettled", listener),
  });
}
