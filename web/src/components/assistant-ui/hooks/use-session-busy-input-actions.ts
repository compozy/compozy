import { createAtom } from "@xstate/store";
import { useAtom, useSelector, useStore } from "@xstate/store-react";
import { useAui } from "@assistant-ui/react";
import { toast, type ToastId } from "@compozy/ui";
import { use, useLayoutEffect, useRef } from "react";

import { WindowScopeContext } from "@/hooks/use-window-scope";
import { OsShellContext, type OsDesktopRuntimeStore } from "@/systems/os";
import { sessionBusyInputLogic } from "./session-busy-input-store";
import type { SessionComposerSubmission } from "./use-session-composer-state";
import {
  composeQuotedPrompt,
  describeQueuedPromptRefusal,
  findUnconfirmedSend,
  offerQueuedEditCopy,
  oppositeSessionBusyInputMode,
  sessionBusyInputRefusalFromError,
  sessionPromptRecovery,
  splitQuotedPrompt,
  type QueuedPrompt,
  type QueuedPromptEditOutcome,
  type SessionBusyInputAction,
  type SessionBusyInputDraft,
  type SessionBusyInputHandler,
  type SessionBusyInputMode,
  type SessionSendOutcome,
  type UnconfirmedSend,
} from "@/systems/session";

export type { SessionBusyInputHandler } from "@/systems/session";

interface UseSessionBusyInputActionsOptions {
  busyInputDefaultMode: SessionBusyInputMode;
  canSubmitBusyInput: boolean;
  consumeSubmittedDraft: (submission: SessionComposerSubmission) => string;
  /** The raw composer text and attachment ids a send would take right now. */
  submission: SessionComposerSubmission;
  onQueuePrompt?: SessionBusyInputHandler;
  onRemoveQueuedPrompt?: (id: string) => void;
  onReplaceQueuedPrompt?: (prompt: QueuedPrompt, message: string) => Promise<unknown>;
  onRetryUnconfirmedSend?: (id: string) => Promise<SessionSendOutcome | void>;
  onSteerPrompt?: SessionBusyInputHandler;
  setComposerText: (text: string) => void;
  /** The live stream is down: a send fails at once and keeps the draft (US-018.AC-3). */
  transportDisconnected: boolean;
  unconfirmedSends: UnconfirmedSend[];
  draft: SessionBusyInputDraft;
  /** Fires after a queued or steered draft is accepted. */
  onDraftConsumed?: () => void;
}

type PresentEditNotice = (reason: string, annotation?: string) => (() => void) | undefined;
const emptyDesktop = createAtom<OsDesktopRuntimeStore | null>(null);

// Another split can have focus, and a hidden tab can still hold a live-data lease.
function queuePaneShown(state: OsDesktopRuntimeStore | null | undefined, windowId: string | null) {
  if (!state || windowId === null) return true;
  const pane = state.windows[windowId];
  return pane !== undefined && pane.shown && pane.desktopId === state.activeDesktopId;
}

/** A retained tab can outlive its visibility. Only the visible queue owns global notices. */
export function useQueuedEditOrigin(sessionKey: string) {
  const shell = use(OsShellContext);
  const windowId = use(WindowScopeContext);
  const projection = shell?.projection ?? emptyDesktop;
  const visible = useAtom(projection, (state: OsDesktopRuntimeStore | null | undefined) =>
    queuePaneShown(state, windowId)
  );
  const presenter = useRef<PresentEditNotice | null>(null);
  useLayoutEffect(() => {
    if (!visible) return;
    const notices = new Set<ToastId>();
    const show: PresentEditNotice = (reason, annotation) => {
      const id =
        annotation === undefined
          ? toast.error(reason)
          : offerQueuedEditCopy(reason, annotation, isCurrent);
      notices.add(id);
      // A copy action survives opening another editor in this pane. Retry
      // errors also retire when the editor closes or the operator retries.
      if (annotation !== undefined) return;
      return () => {
        if (notices.delete(id)) toast.dismiss(id);
      };
    };
    // A delivery or click can race the commit that hides this pane.
    function isCurrent() {
      return presenter.current === show && queuePaneShown(projection.get(), windowId);
    }
    presenter.current = show;
    let unsubscribe: (() => void) | undefined;
    // Let a transient Strict Mode mount retire before claiming a one-shot notice.
    queueMicrotask(() => {
      if (presenter.current !== show) return;
      unsubscribe = sessionPromptRecovery.subscribeQueuedEdits(
        sessionKey,
        ({ reason, annotation }) => {
          if (!isCurrent()) return false;
          show(reason, annotation);
          return true;
        }
      );
    });
    return () => {
      presenter.current = null;
      unsubscribe?.();
      for (const id of notices) toast.dismiss(id);
      notices.clear();
    };
  }, [projection, sessionKey, visible, windowId]);
  const currentPresenter = () =>
    queuePaneShown(projection.get(), windowId) ? presenter.current : null;
  const notify: PresentEditNotice = (reason, annotation) => {
    const show = currentPresenter();
    if (show) return show(reason, annotation);
    if (annotation !== undefined) {
      sessionPromptRecovery.recoverQueuedEdit({ sessionKey, reason, annotation });
    }
    return undefined;
  };
  return { currentPresenter, notify };
}

export function useSessionBusyInputActions({
  busyInputDefaultMode,
  canSubmitBusyInput,
  consumeSubmittedDraft,
  submission,
  onQueuePrompt,
  onRemoveQueuedPrompt,
  onReplaceQueuedPrompt,
  onRetryUnconfirmedSend,
  onSteerPrompt,
  setComposerText,
  transportDisconnected,
  unconfirmedSends,
  draft,
  onDraftConsumed,
}: UseSessionBusyInputActionsOptions) {
  const aui = useAui();
  const store = useStore(sessionBusyInputLogic);
  const feedback = useSelector(store, snapshot => snapshot.context.feedback);

  /**
   * Sending while disconnected fails now and keeps the draft (US-018.AC-3):
   * one note, nothing consumed, no request leaves. A second press repeats the
   * note — never a silent no-op.
   */
  const refuseDisconnectedSend = (action: SessionBusyInputAction) => {
    store.trigger.submissionRefused({
      action,
      composerText: submission.composerText,
      refusal: {
        attachmentCount: draft.attachments.length,
        code: "disconnected",
        currentTurnId: null,
        message: null,
        queueCap: null,
      },
    });
  };

  const handleBusyInputAction = (
    action: SessionBusyInputAction,
    handler: SessionBusyInputHandler | undefined,
    options: { onFailure?: (error: unknown) => void; onSuccess?: () => void } = {}
  ) => {
    if (transportDisconnected) {
      refuseDisconnectedSend(action);
      return;
    }
    store.trigger.submissionRequested({
      action,
      canSubmit: canSubmitBusyInput,
      consumeSubmittedDraft,
      handler,
      draft: {
        attachments: draft.attachments.map(attachment => ({ ...attachment })),
        message: draft.message,
      },
      submission: {
        attachmentIds: [...submission.attachmentIds],
        composerText: submission.composerText,
      },
      onFailure: options.onFailure,
      onSuccess: () => {
        onDraftConsumed?.();
        options.onSuccess?.();
      },
    });
  };

  /**
   * Saves an in-row edit as one atomic replacement (US-005.AC-3). The editor
   * held the annotation only; the terminal-context envelope, when any, rides
   * back unchanged. When the entry had already started dispatching the daemon
   * refuses with `entry_dispatching`: its word lands in the composer note and
   * the edited text becomes a fresh draft there, after anything the operator
   * was already typing — nothing typed is lost (US-005.EC-2).
   */
  const handleSaveQueuedPromptEdit = async (
    prompt: QueuedPrompt,
    annotation: string,
    origin: ReturnType<typeof useQueuedEditOrigin>
  ): Promise<QueuedPromptEditOutcome> => {
    if (!onReplaceQueuedPrompt) {
      return { kind: "failed", message: "Couldn't update queued prompt." };
    }
    const { quote, annotation: original } = splitQuotedPrompt(prompt.text);
    const text = annotation.trim();
    const startedIn = origin.currentPresenter();
    try {
      await onReplaceQueuedPrompt(prompt, composeQuotedPrompt(text, quote));
      return "replaced";
    } catch (error) {
      const reason = describeQueuedPromptRefusal(error, "edit");
      if (!startedIn || startedIn !== origin.currentPresenter()) {
        if (text !== original.trim()) {
          origin.notify(reason ?? "Couldn't update queued prompt.", annotation);
        }
        return "refused";
      }
      const refusal = sessionBusyInputRefusalFromError(error);
      if (refusal?.code === "entry_dispatching") {
        const current = aui.composer.getState().text;
        const handedOff = current.trim().length > 0 ? `${current}\n\n${text}` : text;
        setComposerText(handedOff);
        store.trigger.submissionRefused({ action: "queue", composerText: handedOff, refusal });
        return "handed_off";
      }
      if (reason) {
        origin.notify(reason, text === original.trim() ? undefined : annotation);
        return "refused";
      }
      // Only the strip knows whether the row is still available for retry.
      return {
        kind: "failed",
        message: refusal ? (refusal.message ?? "Couldn't update queued prompt.") : null,
      };
    }
  };

  /**
   * Retry replays a retained identity through the same submission gate, so the
   * daemon's answer lands in the composer note like any other busy send —
   * `replayed` when it had arrived, a fresh disposition when it had not. The
   * field is untouched: nothing was taken from it and nothing is consumed.
   */
  const handleRetryUnconfirmedSend = (id: string) => {
    const send = findUnconfirmedSend(unconfirmedSends, id);
    if (!send || !onRetryUnconfirmedSend) return;
    store.trigger.submissionRequested({
      action: send.action,
      canSubmit: true,
      consumeSubmittedDraft: submitted => submitted.composerText,
      handler: () => onRetryUnconfirmedSend(id),
      draft: {
        attachments: send.attachments.map(attachment => ({ ...attachment })),
        message: send.text,
      },
      submission: { attachmentIds: [], composerText: submission.composerText },
    });
  };

  /**
   * Enter follows the daemon default; the modifier performs the opposite for
   * exactly one send (US-003.AC-3).
   */
  const handleEnterAction = (variant: "default" | "opposite") => {
    const mode =
      variant === "default"
        ? busyInputDefaultMode
        : oppositeSessionBusyInputMode(busyInputDefaultMode);
    handleBusyInputAction(mode, mode === "queue" ? onQueuePrompt : onSteerPrompt);
  };

  const handleRemoveQueuedPrompt = (id: string) => {
    onRemoveQueuedPrompt?.(id);
  };

  const dismissFeedback = () => {
    store.trigger.feedbackDismissed();
  };

  return {
    dismissFeedback,
    feedback,
    /** The idle Send control's answer while disconnected: the same note, the draft untouched. */
    handleDisconnectedSend: () => refuseDisconnectedSend("steer"),
    handleEnterAction,
    handleRemoveQueuedPrompt,
    handleRetryUnconfirmedSend,
    handleSaveQueuedPromptEdit,
  };
}
