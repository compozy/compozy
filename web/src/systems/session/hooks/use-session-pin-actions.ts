import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/session_actions";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { toast } from "@compozy/ui";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";

import { SessionApiError } from "../adapters/session-api-errors";
import { setSessionPinned } from "../adapters/session-pin-api";
import { useSessionTitleOf } from "./use-session-display-title";
import { settleSessionChange } from "../lib/session-change-settle";
import { invalidateSessionMutationQueries } from "../lib/session-query-invalidation";
import { sessionComputerOf, sessionRowKeyFor } from "../lib/session-row-ref";
import type { SessionPayload } from "../types";
import type { SessionLifecycleActionHandlers } from "./session-lifecycle-types";
import { requireWorkspace } from "./session-action-workspace";
import { useSessionRowWork } from "./use-session-row-work";

export interface SessionPinActions {
  onPin: (session: SessionPayload) => void;
  onUnpin: (session: SessionPayload) => void;
  /** The rows with a pin change in flight, until its catalogs reread: their verbs wait for it. */
  pendingSessionIds: readonly string[];
  /** The polite announcement of the last pin change: "Pinned <title>." */
  announcement: string;
}

/**
 * Pin to top and Unpin for a session list. The acting list rereads its catalogs at once rather
 * than waiting for the catalog stream, then moves focus to the session's row in its new place
 * (`focusSession`) and announces the change; other windows follow on the stream.
 */
export function useSessionPinActions(
  focusSession: (sessionId: string, pinned: boolean) => void,
  computerOf?: (session: SessionPayload) => ComputerId | undefined
): SessionPinActions {
  const locale = useLocale();

  const titleOf = useSessionTitleOf();
  const queryClient = useQueryClient();
  const [announcement, setAnnouncement] = useState("");
  const rowWork = useSessionRowWork();
  const mutation = useMutation({
    mutationFn: ({
      session,
      pinned,
      computerId,
    }: {
      session: SessionPayload;
      pinned: boolean;
      computerId?: ComputerId;
    }) =>
      isRemoteComputerId(computerId)
        ? setSessionPinned(
            requireWorkspace(session.workspace_id ?? "", locale),
            session.id,
            session.profile_name,
            pinned,
            undefined,
            computerId
          )
        : setSessionPinned(
            requireWorkspace(session.workspace_id ?? "", locale),
            session.id,
            session.profile_name,
            pinned
          ),
    onSuccess: async (_data, { session, pinned, computerId }) => {
      const workspaceId = requireWorkspace(session.workspace_id ?? "", locale);
      const pinnedAt = pinned ? new Date().toISOString() : undefined;
      const { reread } = await settleSessionChange(
        queryClient,
        { workspaceId, sessionIds: [session.id], computerId },
        row => ({ ...row, pinned_at: pinned ? (row.pinned_at ?? pinnedAt) : undefined })
      );
      // Only a read that started after the change has the row in its new place.
      await reread;
      const title = titleOf(session);
      setAnnouncement(
        pinned
          ? m.session_actions_pinned_title({ title }, { locale })
          : m.session_actions_unpinned_title({ title }, { locale })
      );
      focusSession(sessionRowKeyFor(session, computerId), pinned);
    },
    onError: (error, { session, pinned, computerId }) => {
      const title = titleOf(session);
      if (error instanceof SessionApiError && error.code === "session_superseded") {
        const workspace = requireWorkspace(session.workspace_id ?? "", locale);
        void invalidateSessionMutationQueries(
          queryClient,
          workspace,
          error.currentMainSessionId ?? session.id,
          computerId
        );
        toast.error(
          m.session_actions_title_rotated_to_a_newer_session_list_refreshed({ title }, { locale })
        );
        return;
      }
      toast.error(
        pinned
          ? m.session_actions_couldnt_pin_title_try_again({ title }, { locale })
          : m.session_actions_couldnt_unpin_title_try_again({ title }, { locale })
      );
    },
  });
  const setPinned = (session: SessionPayload, pinned: boolean) =>
    rowWork.run(
      session,
      () =>
        mutation.mutateAsync({
          session,
          pinned,
          computerId: computerOf?.(session) ?? sessionComputerOf(session),
        }),
      // The mutation reports its own failure.
      () => {}
    );
  return {
    onPin: session => setPinned(session, true),
    onUnpin: session => setPinned(session, false),
    pendingSessionIds: rowWork.workingIds,
    announcement,
  };
}

/** How long a settled pin change waits for its row to mount in its new place. */
const PIN_FOCUS_WAIT_MS = 1_000;

/**
 * Moves focus to a session's row in the place a pin change sends it: the Pinned section after a
 * pin, the list below it after an unpin. The list can commit the move frames after the change
 * settles, so the row still in its old place is never the target. A place that does not show the
 * row (a folded Pinned section, a folded group or a later page) hands focus to the Pinned header
 * after a pin, else to the filter field. Focus the operator moved out of the list meanwhile stays,
 * and any focus the operator gives during the wait cancels the move. Returns the cancel for a wait
 * still open.
 */
function focusMovedSessionRow(
  list: HTMLElement,
  testIdPrefix: string,
  sessionKey: string,
  pinned: boolean
): () => void {
  const section = () => list.querySelector<HTMLElement>(`[data-testid="${testIdPrefix}-pinned"]`);
  const placedRow = () => {
    const pins = section();
    return Array.from(list.querySelectorAll<HTMLElement>('[data-slot="session-row-target"]')).find(
      target => {
        const id = target.dataset.sessionId;
        const computerId = target.closest<HTMLElement>("[data-computer-id]")?.dataset.computerId;
        return (
          id !== undefined &&
          sessionRowKeyFor({ id, computerId }) === sessionKey &&
          (pins?.contains(target) ?? false) === pinned
        );
      }
    );
  };
  const fallback = () =>
    (pinned
      ? list.querySelector<HTMLElement>(`[data-testid="${testIdPrefix}-pinned-toggle"]`)
      : null) ?? list.querySelector<HTMLElement>('input[data-slot="search-input-control"]');
  const land = (target: HTMLElement | null | undefined) => {
    const active = list.ownerDocument.activeElement;
    if (active !== null && active !== list.ownerDocument.body && !list.contains(active)) return;
    target?.focus();
  };
  const settle = () => {
    const row = placedRow();
    if (row) land(row);
    else if (pinned && section()?.dataset.collapsed === "true") land(fallback());
    else return false;
    return true;
  };
  if (settle()) return () => {};
  const doc = list.ownerDocument;
  // A deliberate focus during the wait wins. The removed old row blurs to the body without focusin.
  const onFocus = () => stop();
  const observer = new MutationObserver(() => {
    if (settle()) stop();
  });
  const timer = window.setTimeout(() => {
    stop();
    land(fallback());
  }, PIN_FOCUS_WAIT_MS);
  function stop() {
    observer.disconnect();
    window.clearTimeout(timer);
    doc.removeEventListener("focusin", onFocus);
  }
  doc.addEventListener("focusin", onFocus);
  observer.observe(list, {
    childList: true,
    subtree: true,
    attributes: true,
    attributeFilter: ["data-collapsed"],
  });
  return stop;
}

/**
 * A session list's host actions with Pin to top and Unpin added, the list's content ref the focus
 * move searches, and the polite announcement to render: after a pin change settles, focus lands
 * on the session's row (`<testIdPrefix>-session-<id>`) in its new place once the list shows it
 * there (`focusMovedSessionRow`). While a change is in flight, only its row's verbs wait.
 */
export function useSessionListPin(
  hostActions: SessionLifecycleActionHandlers,
  testIdPrefix: string
) {
  const contentRef = useRef<HTMLDivElement>(null);
  const cancelFocus = useRef<(() => void) | null>(null);
  useEffect(() => () => cancelFocus.current?.(), []);
  const pin = useSessionPinActions(
    (sessionId, pinned) => {
      cancelFocus.current?.();
      const list = contentRef.current;
      cancelFocus.current = list
        ? focusMovedSessionRow(list, testIdPrefix, sessionId, pinned)
        : null;
    },
    session => sessionComputerOf(session)
  );
  return {
    contentRef,
    sessionActions: {
      ...hostActions,
      onPin: pin.onPin,
      onUnpin: pin.onUnpin,
      pendingSessionIds:
        pin.pendingSessionIds.length > 0
          ? [...hostActions.pendingSessionIds, ...pin.pendingSessionIds]
          : hostActions.pendingSessionIds,
    },
    announcement: pin.announcement,
  };
}
