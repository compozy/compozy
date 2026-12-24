import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/web_chat";
import { useEffect, useEffectEvent, useLayoutEffect, useRef } from "react";
import { useAui, useAuiEvent, useAuiState } from "@assistant-ui/react";
import { useSelector, useStore } from "@xstate/store-react";
import { toast } from "@compozy/ui";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { appendToComposerDraft } from "@/systems/session/lib/session-side";
import { sessionRowKeyFor } from "@/systems/session/lib/session-row-ref";
import type { SessionComposerInputHandle } from "../session-composer-lexical-plugins";
import { sessionComposerSyncLogic } from "./session-composer-sync-store";
import { useSessionComposerArrivals } from "./use-session-composer-arrivals";
import {
  composerDraftAttachmentFiles,
  recordComposerDraftAttachments,
  retainSubmittedComposerAttachments,
  sessionStore,
  useSessionComposerDraft,
} from "@/systems/session";

/** What one busy send took from the composer, captured at submission time. */
export interface SessionComposerSubmission {
  /** Raw composer text (not the wire message) when the send was requested. */
  composerText: string;
  /** Composer attachment ids that rode along with the send. */
  attachmentIds: readonly string[];
}

export interface SessionComposerState {
  clearComposer: (options?: { retainAttachments?: boolean }) => void;
  /**
   * Removes exactly what an accepted busy send took, and returns the text left
   * in the field. The editor stays writable while a send is in flight, so
   * anything typed or attached after submission belongs to the operator.
   */
  consumeSubmittedDraft: (submission: SessionComposerSubmission) => string;
  persistComposerText: (text: string) => void;
  setComposerText: (text: string) => void;
  setComposerInputElement: (handle: SessionComposerInputHandle | null) => void;
  prefillComposer: (text: string) => void;
  replaceComposer: (text: string) => void;
  composerText: string;
  isRunning: boolean;
}

/** Keeps composer input scoped to its session and protects edits during Goal draft handoff. */
export function useSessionComposerState(daemonSessionId: string): SessionComposerState {
  const locale = useLocale();

  const aui = useAui();
  const computerId = useCurrentComputerId();
  const sessionId = sessionRowKeyFor({ id: daemonSessionId, computerId });
  const draftText = useSessionComposerDraft(daemonSessionId, computerId);
  const composerText = useAuiState(state => state.composer.text);
  const composerAttachments = useAuiState(state => state.composer.attachments);
  const isRunning = useAuiState(state => state.thread.isRunning);
  const syncStore = useStore(sessionComposerSyncLogic);
  const restoringAttachments = useSelector(
    syncStore,
    snapshot => snapshot.context.restoringAttachments
  );
  const composerInputHandleRef = useRef<SessionComposerInputHandle | null>(null);

  const setComposerInputElement = (handle: SessionComposerInputHandle | null) => {
    composerInputHandleRef.current = handle;
  };

  const clearDraftForSession = () => sessionStore.trigger.composerDraftDiscarded({ sessionId });

  const clearComposer = ({ retainAttachments = false }: { retainAttachments?: boolean } = {}) => {
    if (retainAttachments) {
      retainSubmittedComposerAttachments(aui.composer.getState().attachments);
    }
    sessionStore.trigger.composerDraftDiscarded({ sessionId });
    aui.composer.setText("");
    composerInputHandleRef.current?.clear();
    void aui.composer.clearAttachments();
  };

  const consumeSubmittedDraft = ({
    composerText: submittedText,
    attachmentIds,
  }: SessionComposerSubmission) => {
    const state = aui.composer.getState();
    const submittedIds = new Set(attachmentIds);
    const submittedAttachments = state.attachments.filter(attachment =>
      submittedIds.has(attachment.id)
    );
    retainSubmittedComposerAttachments(submittedAttachments);
    for (const attachment of submittedAttachments) {
      void aui.composer.attachment({ id: attachment.id }).remove();
    }
    const currentText = state.text;
    if (!currentText.startsWith(submittedText)) {
      // The operator rewrote the field while the send was in flight: it is theirs.
      sessionStore.trigger.composerSubmissionAccepted({ sessionId, remainder: currentText });
      return currentText;
    }
    // Exact remainder: whatever the operator authored after the sent prefix,
    // leading whitespace and indentation included (an attachment-only send has
    // an empty prefix, so the whole field is theirs).
    const remainder = currentText.slice(submittedText.length);
    sessionStore.trigger.composerSubmissionAccepted({ sessionId, remainder });
    if (remainder.length === 0) {
      aui.composer.setText("");
      composerInputHandleRef.current?.clear();
      return "";
    }
    aui.composer.setText(remainder);
    return remainder;
  };

  const persistComposerText = (text: string) => {
    sessionStore.trigger.composerDraftChanged({ sessionId, text });
  };

  const setComposerText = (text: string) => {
    persistComposerText(text);
    aui.composer.setText(text);
  };

  const prefillComposer = (text: string) => {
    const currentText = aui.composer.getState().text;
    if (currentText.trim().length > 0 && currentText !== text) {
      toast.warning(m.web_chat_send_or_discard_the_current_draft_before_prefilling({}, { locale }));
      composerInputHandleRef.current?.focus();
      return;
    }
    setComposerText(text);
    composerInputHandleRef.current?.focus();
  };

  const replaceComposer = (text: string) => {
    // The composer observer persists this change after the runtime publishes it.
    // Updating both stores here lets a stale observation rehydrate the old draft.
    aui.composer.setText(text);
    composerInputHandleRef.current?.focus();
  };

  const onGoalDraftCompleted = useEffectEvent((event: { sessionId: string; text: string }) => {
    if (event.sessionId === sessionId) prefillComposer(event.text);
  });

  useEffect(() => {
    const subscription = sessionStore.on("goalDraftCompleted", event =>
      onGoalDraftCompleted(event)
    );
    return () => subscription.unsubscribe();
  }, []);

  // A side chat reply sent to main, or page content from a Browser, lands after the operator's own
  // draft, never over it (S6). An empty text only moves the focus.
  const onComposerTextAppended = useEffectEvent((event: { sessionId: string; text: string }) => {
    if (event.sessionId !== sessionId) return;
    if (event.text) {
      setComposerText(appendToComposerDraft(aui.composer.getState().text, event.text));
    }
    composerInputHandleRef.current?.focus();
  });
  useEffect(() => {
    const subscription = sessionStore.on("composerTextAppended", event =>
      onComposerTextAppended(event)
    );
    return () => subscription.unsubscribe();
  }, []);

  useLayoutEffect(() => {
    syncStore.trigger.draftObserved({
      composerText: aui.composer.getState().text,
      draftText,
      hydrate: text => aui.composer.setText(text),
      sessionId,
    });
  }, [aui, draftText, sessionId, syncStore]);

  useEffect(() => {
    if (
      !isRunning &&
      !composerText &&
      !draftText &&
      composerAttachments.length === 0 &&
      composerDraftAttachmentFiles(sessionId).length === 0
    ) {
      sessionStore.trigger.composerPromptRefusalDismissed({ sessionId });
    }
    syncStore.trigger.composerObserved({
      composerText,
      draftText,
      persist: text => sessionStore.trigger.composerDraftChanged({ sessionId, text }),
    });
  }, [composerText, composerAttachments.length, draftText, isRunning, sessionId, syncStore]);

  // The runtime is rebuilt per session, so unsent attachments re-enter the new
  // composer through the native adapter, which reuses their uploads.
  useLayoutEffect(() => {
    // An unsent first prompt re-stages its own files; restoring them too would duplicate them.
    const firstPromptFiles = new Set(
      sessionStore.getSnapshot().context.firstPrompts[sessionId]?.files ?? []
    );
    syncStore.trigger.attachmentDraftMounted({
      sessionId,
      retainedFiles: composerDraftAttachmentFiles(sessionId).filter(
        file => !firstPromptFiles.has(file)
      ),
      composerAttachmentCount: aui.composer.getState().attachments.length,
      restore: files =>
        Promise.allSettled(
          files.map(file =>
            aui.composer.getState().attachments.some(attachment => attachment.file === file)
              ? undefined
              : aui.composer.addAttachment(file)
          )
        ),
      settled: () => syncStore.trigger.attachmentRestoreSettled(),
    });
  }, [aui, sessionId, syncStore]);

  useEffect(() => {
    // A restore in progress publishes a partial list; record once it settles.
    if (restoringAttachments || syncStore.getSnapshot().context.restoringAttachments) return;
    recordComposerDraftAttachments(
      sessionId,
      composerAttachments.flatMap(attachment => (attachment.file ? [attachment.file] : []))
    );
  }, [composerAttachments, restoringAttachments, sessionId, syncStore]);

  // Before the draft and its files are back, an arrival would replace them.
  const attachmentsReady = useSelector(
    syncStore,
    ({ context }) =>
      context.attachmentsMountedSessionId === sessionId && !context.restoringAttachments
  );
  useSessionComposerArrivals(sessionId, attachmentsReady && composerText === draftText);

  useAuiEvent("composer.send", () => {
    clearDraftForSession();
  });

  return {
    clearComposer,
    composerText,
    consumeSubmittedDraft,
    isRunning,
    persistComposerText,
    prefillComposer,
    replaceComposer,
    setComposerInputElement,
    setComposerText,
  };
}
