import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/web_chat";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { sessionRowKey } from "@/systems/session/lib/session-row-ref";
import { sessionRowKeyFor } from "@/systems/session/lib/session-row-ref";
import { useAui } from "@assistant-ui/react";
import { createStoreLogic } from "@xstate/store";
import { useSelector, useStore } from "@xstate/store-react";
import { useEffect, useRef } from "react";
import { toast } from "@compozy/ui";

import { createClientId } from "@/lib/client-id";
import { releaseComposerDraftFile } from "@/systems/session/lib/session-composer-attachment-drafts";
import type { UIMessage } from "ai";
import {
  attachmentsFromPromptMessageParts,
  sessionStore,
  isSendAcknowledgmentLost,
  discardSessionTerminalQuote,
} from "@/systems/session";
import { readSessionAttachmentFile } from "@/systems/session/adapters/session-attachment-api";
import { useSessionRewind } from "@/systems/session/hooks/use-session-rewind";
import { useSessionRuntimeRenderContext } from "@/systems/session/hooks/use-session-runtime-render-context";
import { subscribeSessionRewindCommitted } from "@/systems/session/lib/session-rewind-committed";
import type { SessionMessageEdit } from "../session-message-edit-context";
import { restageMessageFiles } from "../session-message-edit-files";
import type { SessionComposerState } from "./use-session-composer-state";

const editLogic = createStoreLogic({
  context: {
    messageId: null as string | null,
    idempotencyKey: "",
    pending: false,
    loadingFiles: false,
    missingFiles: [] as readonly string[],
  },
  on: {
    selected: (
      context,
      event: { messageId: string; idempotencyKey: string; loadingFiles: boolean }
    ) =>
      context.pending
        ? undefined
        : {
            ...context,
            messageId: event.messageId,
            idempotencyKey: event.idempotencyKey,
            loadingFiles: event.loadingFiles,
            missingFiles: [],
          },
    // The key names one selection, so files that arrive late never touch a newer edit.
    filesSettled: (context, event: { idempotencyKey: string; missingFiles: readonly string[] }) =>
      context.idempotencyKey === event.idempotencyKey
        ? { ...context, loadingFiles: false, missingFiles: event.missingFiles }
        : undefined,
    canceled: context =>
      context.pending || context.messageId === null
        ? undefined
        : { ...context, messageId: null, loadingFiles: false },
    submitting: context => (context.pending ? undefined : { ...context, pending: true }),
    settled: (context, event: { accepted: boolean }) => ({
      ...context,
      messageId: event.accepted ? null : context.messageId,
      pending: false,
    }),
  },
});

/** The edit belongs to the composer, which survives removal of the selected transcript row. */
export function useSessionMessageEdit(
  composer: Pick<SessionComposerState, "clearComposer" | "replaceComposer">
): SessionMessageEdit {
  const locale = useLocale();

  const aui = useAui();
  const runtime = useSessionRuntimeRenderContext();
  const computerId = useCurrentComputerId();
  const rewind = useSessionRewind(runtime?.workspaceId ?? "");
  const store = useStore(editLogic);
  const state = useSelector(store, snapshot => snapshot.context);
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  // Confirming a direct checkpoint rewind exits any open Edit message mode cleanly
  // without touching unrelated composer drafts (`US-007.EC-1`).
  const runtimeSessionId = runtime?.sessionId;
  useEffect(() => {
    if (!runtimeSessionId) return;
    return subscribeSessionRewindCommitted(runtimeSessionId, () => {
      store.trigger.canceled();
    });
  }, [runtimeSessionId, store]);

  return {
    active: state.messageId !== null,
    pending: state.pending,
    loadingFiles: state.loadingFiles,
    missingFiles: state.missingFiles,
    start: (messageId, text, files) => {
      if (store.getSnapshot().context.pending) return;
      const idempotencyKey = createClientId();
      const loadingFiles = runtime !== null && files.length > 0;
      store.trigger.selected({ messageId, idempotencyKey, loadingFiles });
      void aui.composer.clearAttachments();
      if (runtime)
        discardSessionTerminalQuote(sessionRowKey({ sessionId: runtime.sessionId, computerId }));
      composer.replaceComposer(text);
      if (!runtime || !loadingFiles) return;
      const isCurrent = () => {
        const current = store.getSnapshot().context;
        return (
          mounted.current && current.messageId !== null && current.idempotencyKey === idempotencyKey
        );
      };
      void restageMessageFiles(
        files,
        file => readSessionAttachmentFile(runtime.workspaceId, runtime.sessionId, file, computerId),
        file => aui.composer.addAttachment(file),
        isCurrent
      ).then(missingFiles => {
        if (missingFiles) store.trigger.filesSettled({ idempotencyKey, missingFiles });
      });
    },
    composerEmptied: () => {
      // The files of the message are still on their way: the edit has content.
      if (!store.getSnapshot().context.loadingFiles) store.trigger.canceled();
    },
    cancel: () => {
      if (store.getSnapshot().context.pending) return;
      store.trigger.canceled();
      composer.clearComposer();
    },
    submit: async () => {
      const current = store.getSnapshot().context;
      if (
        !current.messageId ||
        current.pending ||
        current.loadingFiles ||
        !runtime?.resetRuntime ||
        !runtime.sendDetachedPrompt
      )
        return;
      const submitted = aui.composer.getState();
      const hasText = submitted.text.trim().length > 0;
      if (!hasText && submitted.attachments.length === 0) return;
      const message: UIMessage = {
        id: createClientId(),
        role: "user",
        parts: [
          ...(hasText ? [{ type: "text" as const, text: submitted.text }] : []),
          ...submitted.attachments.flatMap(attachment =>
            attachmentsFromPromptMessageParts(attachment.content).map(data => ({
              type: "data-compozy-attachment" as const,
              data,
            }))
          ),
        ],
      };
      store.trigger.submitting();
      try {
        await rewind.mutateAsync({
          idempotencyKey: current.idempotencyKey,
          messageId: current.messageId,
          sessionId: runtime.sessionId,
          signal: new AbortController().signal,
        });
      } catch (error) {
        store.trigger.settled({ accepted: false });
        toast.error(m.web_chat_couldnt_edit_this_message({}, { locale }), {
          description:
            error instanceof Error
              ? error.message
              : m.web_chat_refresh_the_conversation_and_try_again({}, { locale }),
        });
        return;
      }
      store.trigger.settled({ accepted: true });
      if (!mounted.current) {
        try {
          await runtime.sendDetachedPrompt(message);
        } catch (error) {
          toast.error(m.web_chat_couldnt_send_the_edited_message({}, { locale }), {
            description: error instanceof Error ? error.message : undefined,
          });
          if (!isSendAcknowledgmentLost(error)) return;
        }
        // An unconfirmed send belongs to Retry, including its uploaded attachments.
        // Keeping the submitted draft would allow a second send with a new identity.
        for (const attachment of submitted.attachments) {
          if (attachment.file) releaseComposerDraftFile(attachment.file);
        }
        const key = sessionRowKeyFor({ id: runtime.sessionId, computerId });
        const draft = sessionStore.getSnapshot().context.drafts[key];
        if (draft === submitted.text)
          sessionStore.trigger.composerDraftDiscarded({ sessionId: key });
        return;
      }
      runtime.resetRuntime();
      // The normal send path owns attachments, prompt identity, and refused-send recovery.
      aui.composer.send();
    },
  };
}
