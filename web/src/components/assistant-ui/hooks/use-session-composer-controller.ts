import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/web_attachments";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { sessionRowKeyFor } from "@/systems/session/lib/session-row-ref";
import { useAuiState } from "@assistant-ui/react";
import { use, useEffect, useRef, useState } from "react";

import {
  attachmentsFromPromptMessageParts,
  composeSessionPromptWithTerminalQuote,
  sessionStore,
  DEFAULT_SESSION_BUSY_INPUT_MODE,
  discardSessionTerminalQuote,
  isSessionTransportDisconnected,
  operatorQueuedCount,
  oppositeSessionBusyInputMode,
  useSessionTerminalQuote,
  useSessionTransportState,
  type QueuedPrompt,
  type SessionBusyInputMode,
  type UnconfirmedSend,
} from "@/systems/session";

import type { SessionComposerProps } from "../session-composer";
import { createSessionCommandFormatter } from "../session-command-formatter";
import type { CommandCatalogScope } from "../session-composer-command-menu";
import { useSessionBusyInputActions } from "./use-session-busy-input-actions";
import { usePendingCommandAction } from "./use-pending-command-action";
import { useSessionMentionTrigger } from "./use-session-mention-trigger";
import type { SessionComposerState } from "./use-session-composer-state";
import { sessionComposerSendBlocker } from "./use-session-composer-send-gate";

import { SessionMessageEditContext } from "../session-message-edit-context";

const EMPTY_QUEUED_PROMPTS: QueuedPrompt[] = [];
const EMPTY_UNCONFIRMED_SENDS: UnconfirmedSend[] = [];

/** A disposition or refusal note stays until the operator types again or this elapses. */
export const SESSION_COMPOSER_FEEDBACK_TTL_MS = 6_000;

/** What Enter does right now, plus the one-shot opposite the modifier applies. */
export interface SessionComposerEnterHint {
  enter: "send" | SessionBusyInputMode;
  modifier: SessionBusyInputMode | null;
}

export function useSessionComposerController({
  composerState,
  contentInset,
  canPrompt,
  onCancelPrompt,
  onQueuePrompt,
  onSteerPrompt,
  isBusyInputPending = false,
  isSessionRunning = false,
  stopPhase = "idle",
  allowBusyInput = true,
  busyInputDefaultMode = DEFAULT_SESSION_BUSY_INPUT_MODE,
  queuedPrompts = EMPTY_QUEUED_PROMPTS,
  onRemoveQueuedPrompt,
  onReplaceQueuedPrompt,
  onSteerQueuedPrompt,
  onClearQueue,
  queueCap = null,
  unconfirmedSends = EMPTY_UNCONFIRMED_SENDS,
  onRetryUnconfirmedSend,
  onDiscardUnconfirmedSend,
  inactivePlaceholder,
  decisionDock,
  editorBanner,
  runtimeControl,
  environmentControl,
  contextControl,
  mcpControl,
  subagentControl,
  monitorControl,
  processControl,
  commandCatalog,
  commandCatalogStatus,
  onCommandCatalogOpen,
  onCommandAction,
  submitInterceptor,
  promptImageCapability = "unknown",
  promptEmbeddedContextCapability = "unknown",
  sessionId,
  quoteSlot,
  placeholder,
  attachments = true,
  backdrop = true,
  autoFocus = false,
}: SessionComposerProps & { composerState: SessionComposerState }) {
  const locale = useLocale();
  const edit = use(SessionMessageEditContext);
  const { consumeSubmittedDraft, setComposerInputElement, setComposerText, isRunning } =
    composerState;
  const composerText = useAuiState(state => state.composer.text);
  const pendingCommandActionRef = usePendingCommandAction(composerText);
  const [commandScope, setCommandScope] = useState<CommandCatalogScope>("inline");
  const commandFormatter = createSessionCommandFormatter(
    commandCatalog ?? { standaloneSections: [], inlineSkills: [] }
  );
  const {
    mentionTrigger,
    mentionRecents,
    observeMentionTrigger,
    dismissMentionTrigger,
    recordMentionPick,
  } = useSessionMentionTrigger();
  const sessionKey = sessionRowKeyFor({ id: sessionId, computerId: useCurrentComputerId() });
  const stagedQuote = useSessionTerminalQuote(sessionKey);
  const transportDisconnected = isSessionTransportDisconnected(useSessionTransportState());
  const trimmedComposerText = composerText.trim();
  const promptText = composeSessionPromptWithTerminalQuote(sessionKey, trimmedComposerText);
  const composerAttachments = useAuiState(state => state.composer.attachments);
  const promptAttachments = composerAttachments.flatMap(attachment =>
    attachmentsFromPromptMessageParts(attachment.content)
  );
  const attachmentBlocker = sessionComposerSendBlocker({
    locale,
    attachments: composerAttachments,
    promptEmbeddedContextCapability,
    promptImageCapability,
  });
  const busy = deriveComposerBusyState({
    allowBusyInput,
    attachmentBlocked: attachmentBlocker !== null,
    attachmentCount: promptAttachments.length,
    busyInputDefaultMode,
    canPrompt,
    draftTextLength: trimmedComposerText.length,
    hasQueueHandler: Boolean(onQueuePrompt),
    // The strip must observe the last row leaving to recover an interrupted edit.
    hasQueuedStrip: Boolean(onRemoveQueuedPrompt && onSteerQueuedPrompt),
    hasStagedQuote: Boolean(stagedQuote),
    hasSteerHandler: Boolean(onSteerPrompt),
    isBusyInputPending,
    isRunning: !edit?.active && isRunning,
    isSessionRunning,
    queueCap,
    queuedCount: operatorQueuedCount(queuedPrompts),
    stopPhase,
    transportDisconnected,
  });
  const {
    busyEnterActive,
    canSubmitBusyInput,
    effectiveBusyInputMode,
    isStopping,
    queueFull,
    runtimeRunning,
    showBusyControls,
    showQueuedStrip,
  } = busy;
  const busyActions = useSessionBusyInputActions({
    busyInputDefaultMode: effectiveBusyInputMode,
    canSubmitBusyInput,
    consumeSubmittedDraft,
    submission: {
      attachmentIds: composerAttachments.map(attachment => attachment.id),
      composerText,
    },
    onQueuePrompt,
    onRemoveQueuedPrompt,
    onReplaceQueuedPrompt,
    onRetryUnconfirmedSend,
    onSteerPrompt: isStopping ? undefined : onSteerPrompt,
    setComposerText,
    transportDisconnected,
    unconfirmedSends,
    draft: { attachments: promptAttachments, message: promptText },
    onDraftConsumed: () => {
      discardSessionTerminalQuote(sessionKey);
      sessionStore.trigger.composerPromptRefusalDismissed({ sessionId: sessionKey });
    },
  });
  const { dismissFeedback, feedback } = busyActions;
  useEffect(() => {
    if (feedback) sessionStore.trigger.composerPromptRefusalDismissed({ sessionId: sessionKey });
  }, [feedback, sessionKey]);
  const visibleFeedback = visibleComposerFeedback(feedback, composerText);

  useEffect(() => {
    if (!visibleFeedback) return;
    const timer = window.setTimeout(dismissFeedback, SESSION_COMPOSER_FEEDBACK_TTL_MS);
    return () => window.clearTimeout(timer);
  }, [dismissFeedback, visibleFeedback]);

  // A claimed submission (`/side …`) leaves through the interceptor on every submit path, idle or
  // busy, so it never lands in this session's thread. It clears the field only once it was taken.
  // A second press (Enter, ⌘Enter, Send) of the same submission before it settles is swallowed,
  // since each submission opens its own side chat. A different submission (another command, or
  // the field rewritten) is a new one and goes through. Only the latest submission clears its
  // text: an earlier one that settles later takes its files only, so it never cuts its shared
  // prefix out of a newer question still on its way.
  const interceptsInFlight = useRef(new Set<string>());
  const latestIntercept = useRef<object | null>(null);
  const intercepting = !edit?.active && submitInterceptor?.claims(composerText) === true;
  const submitIntercepted = (): boolean => {
    if (!submitInterceptor || edit?.active || !submitInterceptor.claims(composerText)) return false;
    const submitted = composerText;
    const submission = JSON.stringify([submitted, composerAttachments.map(item => item.id)]);
    if (interceptsInFlight.current.has(submission)) return true;
    interceptsInFlight.current.add(submission);
    const token = {};
    latestIntercept.current = token;
    const staged = composerAttachments.flatMap(attachment =>
      attachmentsFromPromptMessageParts(attachment.content).map(saved => ({
        localId: attachment.id,
        serverId: saved.id,
        name: saved.name,
        mimeType: saved.mime_type,
        bytes: saved.bytes,
      }))
    );
    void Promise.resolve(
      submitInterceptor.submit({
        text: submitted,
        attachmentCount: composerAttachments.length,
        attachments: staged,
        attachmentBlocker,
      })
    )
      .then(result => {
        if (result === false) return;
        const attachmentIds = result === true ? [] : staged.map(item => item.localId);
        // An empty prefix leaves the whole field to the operator.
        const consumedText = latestIntercept.current === token ? submitted : "";
        consumeSubmittedDraft({ composerText: consumedText, attachmentIds });
      })
      .finally(() => {
        interceptsInFlight.current.delete(submission);
      });
    return true;
  };
  const intercepted =
    <T extends unknown[]>(action: (...args: T) => void) =>
    (...args: T) => {
      if (!submitIntercepted()) action(...args);
    };

  const enterHint = composerEnterHint(busyEnterActive, isStopping, busyInputDefaultMode, queueFull);

  return {
    state: {
      busyEnterActive,
      canSubmitBusyInput,
      commandFormatter,
      intercepting,
      commandScope,
      composerAttachmentCount: composerAttachments.length,
      composerText,
      enterHint,
      feedback: visibleFeedback,
      hasStagedQuote: Boolean(stagedQuote),
      mentionRecents,
      mentionTrigger,
      queueFull,
      runtimeRunning,
      sendBlocker: attachmentBlocker,
      showBusyControls,
      showQueuedStrip,
      stopping: isStopping,
      transportDisconnected,
    },
    actions: {
      ...busyActions,
      // The modifier has no opposite to perform while stopping: both variants queue.
      handleEnterAction: intercepted((variant: "default" | "opposite") =>
        busyActions.handleEnterAction(isStopping ? "default" : variant)
      ),
      submitIntercepted: () => {
        submitIntercepted();
      },
      recordPendingCommandAction: (token: string, beforeSelection: string) => {
        pendingCommandActionRef.current = { beforeSelection, token };
      },
      dismissMentionTrigger,
      observeMentionTrigger,
      recordMentionPick,
      setCommandScope,
      setComposerInputElement,
    },
    meta: {
      attachments,
      autoFocus,
      backdrop,
      placeholder,
      canPrompt,
      commandCatalog,
      commandCatalogStatus,
      contentInset,
      decisionDock,
      editorBanner,
      environmentControl,
      contextControl,
      mcpControl,
      subagentControl,
      monitorControl,
      processControl,
      inactivePlaceholder: inactivePlaceholder ?? m.web_attachments_inactive({}, { locale }),
      isBusyInputPending,
      onCancelPrompt,
      onClearQueue,
      onCommandAction,
      onCommandCatalogOpen,
      onDiscardUnconfirmedSend,
      onReplaceQueuedPrompt,
      onRetryUnconfirmedSend,
      onSteerQueuedPrompt,
      promptEmbeddedContextCapability,
      promptImageCapability,
      queueCap,
      queuedPrompts,
      quoteSlot,
      runtimeControl,
      sessionId,
      sessionKey,
      unconfirmedSends,
    },
  };
}

export type SessionComposerController = ReturnType<typeof useSessionComposerController>;

interface ComposerBusyInput {
  allowBusyInput: boolean;
  attachmentBlocked: boolean;
  attachmentCount: number;
  busyInputDefaultMode: SessionBusyInputMode;
  canPrompt: boolean;
  draftTextLength: number;
  hasQueueHandler: boolean;
  hasQueuedStrip: boolean;
  hasStagedQuote: boolean;
  hasSteerHandler: boolean;
  isBusyInputPending: boolean;
  isRunning: boolean;
  isSessionRunning: boolean;
  queueCap: number | null;
  queuedCount: number;
  stopPhase: "idle" | "stopping";
  transportDisconnected: boolean;
}

/**
 * The busy-turn read model the composer renders from. While a stop is landing
 * the turn is ending: guidance can't be honored, but queued work survives a
 * stop (ADR-003), so both Enter variants queue.
 */
function deriveComposerBusyState(input: ComposerBusyInput) {
  const runtimeRunning = input.isRunning || input.isSessionRunning;
  const isStopping = input.stopPhase === "stopping";
  const busyControlsActive = runtimeRunning || isStopping;
  const effectiveBusyInputMode: SessionBusyInputMode = isStopping
    ? "queue"
    : input.busyInputDefaultMode;
  const hasDraft = input.draftTextLength > 0 || input.attachmentCount > 0 || input.hasStagedQuote;
  const canSubmitBusyInput =
    busyControlsActive &&
    input.canPrompt &&
    input.allowBusyInput &&
    hasDraft &&
    !input.attachmentBlocked &&
    !input.isBusyInputPending;
  // Enter answers through the busy path so a disconnected send is refused with
  // its reason instead of leaving into a dead stream (US-018.AC-3).
  const busyEnterActive =
    (busyControlsActive &&
      input.allowBusyInput &&
      (input.hasQueueHandler || (input.hasSteerHandler && !isStopping))) ||
    (input.transportDisconnected && input.canPrompt);
  // At cap the runtime refuses to park anything more: the queue affordances
  // are absent, not disabled (US-005.EC-1). The cap is only known once named.
  const queueFull = input.queueCap !== null && input.queuedCount >= input.queueCap;
  return {
    busyEnterActive,
    canSubmitBusyInput,
    effectiveBusyInputMode,
    isStopping,
    queueFull,
    runtimeRunning,
    showBusyControls: busyControlsActive || input.isBusyInputPending,
    showQueuedStrip: input.hasQueuedStrip,
  };
}

function composerEnterHint(
  busyEnterActive: boolean,
  isStopping: boolean,
  busyInputDefaultMode: SessionBusyInputMode,
  queueFull: boolean
): SessionComposerEnterHint {
  if (!busyEnterActive) return { enter: "send", modifier: null };
  if (isStopping) return { enter: "queue", modifier: null };
  const modifier = oppositeSessionBusyInputMode(busyInputDefaultMode);
  return {
    enter: busyInputDefaultMode,
    modifier: queueFull && modifier === "queue" ? null : modifier,
  };
}

/** The note belongs to the raw field text it answered: typing again hides it (derived, no sync). */
function visibleComposerFeedback<T extends { draftText: string }>(
  feedback: T | null,
  composerText: string
): T | null {
  return feedback && feedback.draftText === composerText ? feedback : null;
}
