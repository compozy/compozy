import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { toast, type ToastId } from "@compozy/ui";
import { createAtom } from "@xstate/store";
import { useAtom } from "@xstate/store-react";
import { use, useId, useLayoutEffect, useRef } from "react";

import { WindowScopeContext } from "@/hooks/use-window-scope";
import { OsShellContext, type OsDesktopRuntimeStore } from "@/systems/os";
import type { QueuedPromptEditOutcome } from "../lib/queued-prompt";
import { tryCopySessionText } from "../lib/session-copy";
import { sessionPromptRecovery } from "../lib/session-prompt-recovery";

export type EditNotice = { message: string | null; annotation?: string };
type PresentEditNotice = (reason: string, annotation?: string) => (() => void) | undefined;
// Only unclaimed copy actions carry text back to recovery when their pane hides.
type VisibleNotices = Map<ToastId, { reason: string; annotation: string } | null>;
const emptyDesktop = createAtom<OsDesktopRuntimeStore | null>(null);

// Another split can have focus, and a hidden tab can still hold a live-data lease.
function queuePaneShown(state: OsDesktopRuntimeStore | null | undefined, windowId: string | null) {
  if (!state || windowId === null) return true;
  const pane = state.windows[windowId];
  return pane !== undefined && pane.shown && pane.desktopId === state.activeDesktopId;
}

/** The action toast closes on click. A failed write needs a fresh, individually guarded action. */
function offerCopy(
  reason: string,
  annotation: string,
  sessionKey: string,
  isCurrent: () => boolean,
  notices: VisibleNotices,
  locale: Locale = getLocale()
) {
  const edit = { reason, annotation };
  const copy = async () => {
    if (notices.get(id) !== edit || !isCurrent()) return;
    // The in-flight write now owns recovery until it settles.
    notices.set(id, null);
    if (await tryCopySessionText(annotation)) {
      if (isCurrent())
        notices.set(toast.success(m.session_actions_edit_copied({}, { locale })), null);
      return;
    }
    notices.delete(id);
    const failure = m.session_actions_couldnt_copy_the_edit({}, { locale });
    if (isCurrent()) {
      offerCopy(failure, annotation, sessionKey, isCurrent, notices, locale);
    } else {
      sessionPromptRecovery.recoverQueuedEdit({ sessionKey, reason: failure, annotation });
    }
  };
  const id = toast.error(reason, {
    action: { label: m.session_actions_copy_edit({}, { locale }), onClick: () => void copy() },
    onDismiss: () => {
      if (notices.get(id) === edit) notices.delete(id);
    },
    closeButton: true,
    duration: Number.POSITIVE_INFINITY,
  });
  notices.set(id, edit);
}

/** The strip owns all edit notices for its session, including late Save and clipboard results. */
export function useQueuedEditNotices(key: string | undefined, notice: EditNotice | undefined) {
  const locale = useLocale();

  const standaloneKey = useId();
  const sessionKey = key ?? standaloneKey;
  const shell = use(OsShellContext);
  const windowId = use(WindowScopeContext);
  const projection = shell?.projection ?? emptyDesktop;
  const visible = useAtom(projection, (state: OsDesktopRuntimeStore | null | undefined) =>
    queuePaneShown(state, windowId)
  );
  const presenter = useRef<PresentEditNotice | null>(null);
  useLayoutEffect(() => {
    if (!visible) return;
    const notices: VisibleNotices = new Map();
    const show: PresentEditNotice = (reason, annotation) => {
      if (annotation !== undefined) {
        offerCopy(reason, annotation, sessionKey, isCurrent, notices, getLocale());
        return;
      }
      const id = toast.error(reason);
      notices.set(id, null);
      return () => {
        if (notices.delete(id)) toast.dismiss(id);
      };
    };
    function isCurrent() {
      return presenter.current === show && queuePaneShown(projection.get(), windowId);
    }
    presenter.current = show;
    let unsubscribe: (() => void) | undefined;
    // Skip the transient Strict Mode mount before claiming a one-shot recovery.
    queueMicrotask(() => {
      if (presenter.current !== show) return;
      unsubscribe = sessionPromptRecovery.subscribeQueuedEdits(sessionKey, edit => {
        if (!isCurrent()) return false;
        show(edit.reason, edit.annotation);
        return true;
      });
    });
    return () => {
      presenter.current = null;
      unsubscribe?.();
      for (const [id, edit] of notices) {
        if (edit) sessionPromptRecovery.recoverQueuedEdit({ sessionKey, ...edit });
        toast.dismiss(id);
      }
      notices.clear();
    };
  }, [projection, sessionKey, visible, windowId]);

  // A retry error retires with its editor. A copy action can outlive it.
  useLayoutEffect(() => {
    if (!notice?.message) return;
    if (presenter.current && queuePaneShown(projection.get(), windowId)) {
      return presenter.current(notice.message, notice.annotation);
    }
    if (notice.annotation !== undefined) {
      sessionPromptRecovery.recoverQueuedEdit({
        sessionKey,
        reason: notice.message,
        annotation: notice.annotation,
      });
    }
  }, [notice, projection, sessionKey, windowId]);

  return function beginSave(annotation: string, original: string) {
    const startedIn = presenter.current;
    const changed = annotation.trim() !== original.trim();
    return (outcome: QueuedPromptEditOutcome) => {
      if (outcome === "replaced") return null;
      if (
        !startedIn ||
        startedIn !== presenter.current ||
        !queuePaneShown(projection.get(), windowId)
      ) {
        if (changed) {
          sessionPromptRecovery.recoverQueuedEdit({
            sessionKey,
            reason:
              outcome.kind === "refused"
                ? outcome.message
                : m.session_actions_couldnt_update_queued_prompt({}, { locale }),
            annotation,
          });
        }
        return null;
      }
      if (outcome.kind === "failed") return outcome;
      if (outcome.handOff) outcome.handOff();
      else startedIn(outcome.message, changed ? annotation : undefined);
      return null;
    };
  };
}
