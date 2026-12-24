import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/web_chat";
import { useRef } from "react";
import { useAui, useAuiState } from "@assistant-ui/react";
import { toast } from "@compozy/ui";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { sessionRowKeyFor } from "@/systems/session/lib/session-row-ref";
import type { SessionComposerInputHandle } from "../session-composer-lexical-plugins";
import { retainSubmittedComposerAttachments, sessionStore } from "@/systems/session";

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
  focusComposer: () => void;
  isRunning: boolean;
}

/**
 * The composer's actions, scoped to its session. It does not read the text: the thread root holds
 * this object, and a keystroke must not render the thread. `SessionComposerSync` observes the text.
 */
export function useSessionComposerState(daemonSessionId: string): SessionComposerState {
  const locale = useLocale();

  const aui = useAui();
  const computerId = useCurrentComputerId();
  const sessionId = sessionRowKeyFor({ id: daemonSessionId, computerId });
  const isRunning = useAuiState(state => state.thread.isRunning);
  const composerInputHandleRef = useRef<SessionComposerInputHandle | null>(null);

  const setComposerInputElement = (handle: SessionComposerInputHandle | null) => {
    composerInputHandleRef.current = handle;
  };

  const focusComposer = () => composerInputHandleRef.current?.focus();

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
      focusComposer();
      return;
    }
    setComposerText(text);
    focusComposer();
  };

  const replaceComposer = (text: string) => {
    // The composer observer persists this change after the runtime publishes it.
    // Updating both stores here lets a stale observation rehydrate the old draft.
    aui.composer.setText(text);
    focusComposer();
  };

  return {
    clearComposer,
    consumeSubmittedDraft,
    focusComposer,
    isRunning,
    persistComposerText,
    prefillComposer,
    replaceComposer,
    setComposerInputElement,
    setComposerText,
  };
}
