import { useEffect, useEffectEvent, useLayoutEffect } from "react";
import { useAui, useAuiEvent, useAuiState } from "@assistant-ui/react";
import { useSelector, useStore } from "@xstate/store-react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import {
  composerDraftAttachmentFiles,
  recordComposerDraftAttachments,
  sessionStore,
  useSessionComposerDraft,
} from "@/systems/session";
import { sessionRowKeyFor } from "@/systems/session/lib/session-row-ref";
import { appendToComposerDraft } from "@/systems/session/lib/session-side";
import { sessionComposerSyncLogic } from "./session-composer-sync-store";
import { useSessionComposerArrivals } from "./use-session-composer-arrivals";
import type { SessionComposerState } from "./use-session-composer-state";

/**
 * Keeps the composer and its saved draft equal, and protects edits during Goal draft handoff. It
 * reads the text on each keystroke, so it belongs to a leaf and never to the thread root.
 */
export function useSessionComposerSync(
  daemonSessionId: string,
  { focusComposer, isRunning, prefillComposer, setComposerText }: SessionComposerState
): void {
  const aui = useAui();
  const computerId = useCurrentComputerId();
  const sessionId = sessionRowKeyFor({ id: daemonSessionId, computerId });
  const draftText = useSessionComposerDraft(daemonSessionId, computerId);
  const composerText = useAuiState(state => state.composer.text);
  const composerAttachments = useAuiState(state => state.composer.attachments);
  const syncStore = useStore(sessionComposerSyncLogic);
  const restoringAttachments = useSelector(
    syncStore,
    snapshot => snapshot.context.restoringAttachments
  );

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
    focusComposer();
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
    sessionStore.trigger.composerDraftDiscarded({ sessionId });
  });
}
