import { toast } from "@compozy/ui";
import { useEffect, useRef, useState } from "react";

import { createClientId } from "@/lib/client-id";

import {
  type SessionPayload,
  type SessionSideItem,
  SIDE_CHAT_COPY,
  sessionHasUnsentInput,
  type SideChatDeleteOutcome,
  sideChatStoppable,
  sideChatTitle,
  sideChatTitleError,
  type SubagentNavigation,
  useCloseSideChat,
  useSideChatLifecycle,
} from "@/systems/session";

import type { SessionWindowSideChat } from "../use-session-window-side-chat";

/**
 * The delete confirmation: the row the operator reviews, frozen when the dialog opens so a later
 * list refresh never changes what Confirm authorizes; the subagent count seen before a family
 * change; and whether the reviewed row may be confirmed (false while a delete or reread runs, or
 * after a reread failed). `restoreFailed` marks a delete that deleted nothing but left files
 * unrestored: the dialog says so and offers no retry. `token` names this dialog instance: a delete
 * that settles after the dialog was canceled never changes a dialog opened again for the same
 * side chat.
 */
interface DeleteTarget {
  token: string;
  side: SessionSideItem;
  confirmedSubagentCount: number | null;
  ready: boolean;
  restoreFailed: boolean;
}

/**
 * The confirmation after a delete settled; null dismisses it. Only a family change replaces the
 * reviewed row: the dialog names what grew and the operator confirms again against the reread row
 * (`_uiux.md` S4). A failed reread stays unconfirmable. A rolled-back delete deleted nothing, so
 * the same reviewed row can be confirmed again. A delete whose file restore failed stays open,
 * unconfirmable, until the operator checks the files and opens it again.
 */
function settledDeleteTarget(
  outcome: SideChatDeleteOutcome,
  side: SessionSideItem,
  target: DeleteTarget
): DeleteTarget | null {
  switch (outcome.kind) {
    case "changed":
      return {
        token: target.token,
        side: outcome.side ?? target.side,
        confirmedSubagentCount: side.owned_subagent_count,
        ready: outcome.side !== null,
        restoreFailed: false,
      };
    case "failed":
      return { ...target, ready: true };
    case "restore-failed":
      return { ...target, ready: false, restoreFailed: true };
    default:
      return null;
  }
}

/** What a settled delete tells the operator; a committed delete with failed cleanup says so. */
function reportDeleteOutcome(outcome: SideChatDeleteOutcome): void {
  switch (outcome.kind) {
    case "changed":
      if (outcome.side === null) toast.error(SIDE_CHAT_COPY.deleteRereadFailed);
      return;
    case "gone":
      toast.error(SIDE_CHAT_COPY.deleteGone);
      return;
    case "cleanup-failed":
      toast.error(SIDE_CHAT_COPY.deleteCleanupFailed, { description: outcome.message });
      return;
    case "failed":
      toast.error(outcome.message ?? SIDE_CHAT_COPY.deleteFailed);
      return;
    case "restore-failed":
    case "deleted":
      return;
  }
}

/**
 * The side chat lifecycle as the panel offers it (`_uiux.md` S1/S4): rename, Stop, Promote, Close
 * (confirmed while it answers), Delete (re-confirmed after a family change), and Reopen. Each
 * action binds to the side chat it opened for, never to the one on screen when it settles.
 */
export function useSideChatActions({
  chat,
  session,
  workspaceId,
  closed,
  openSession,
  onClosedOpenChange,
}: {
  chat: SessionWindowSideChat;
  session: SessionPayload;
  workspaceId: string;
  /** Closed side chats, newest first (the Closed popover). */
  closed: readonly SessionSideItem[];
  openSession: SubagentNavigation["openSession"];
  onClosedOpenChange: (open: boolean) => void;
}) {
  const { list, store } = chat;
  const scope = { workspaceId, parentSessionId: session.id, profile: session.profile_name };
  const lifecycle = useSideChatLifecycle(scope);
  const close = useCloseSideChat(scope);
  const [closingId, setClosingId] = useState<string | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<DeleteTarget | null>(null);
  // A lifecycle action settles after later list reads: it leaves for the side chats listed now,
  // not the ones listed when it started.
  const listedSides = useRef(list.sides);
  useEffect(() => {
    listedSides.current = list.sides;
  });
  const openIds = () => listedSides.current.map(side => side.id);
  const findSide = (id: string) =>
    list.sides.find(side => side.id === id) ?? closed.find(side => side.id === id) ?? null;
  // A confirmation whose side chat left the list (closed elsewhere) dismisses itself.
  const closeTarget = list.sides.find(side => side.id === closingId) ?? null;
  const deleteSide = deleteTarget?.side ?? null;
  /** Updates the confirmation only while the same dialog instance is still open. */
  const updateDeleteTarget = (token: string, next: (target: DeleteTarget) => DeleteTarget | null) =>
    setDeleteTarget(current => (current?.token === token ? next(current) : current));

  const closeSide = (id: string) => {
    close.mutate(
      { sideId: id },
      {
        onSuccess: () => {
          setClosingId(null);
          store.trigger.sideLeft({ id, openIds: openIds() });
        },
        onError: () => toast.error(SIDE_CHAT_COPY.closeFailed),
      }
    );
  };

  const confirmDelete = async (token: string, side: SessionSideItem) => {
    updateDeleteTarget(token, target => ({ ...target, ready: false }));
    const outcome = await lifecycle.deleteSide(side);
    updateDeleteTarget(token, target => settledDeleteTarget(outcome, side, target));
    if (outcome.kind === "deleted" || outcome.kind === "cleanup-failed") {
      store.trigger.sideLeft({ id: side.id, openIds: openIds() });
    }
    reportDeleteOutcome(outcome);
  };

  const promote = (id: string) => {
    lifecycle.promote.mutate(
      { sideId: id },
      {
        onSuccess: result => {
          store.trigger.sideLeft({ id, openIds: openIds() });
          const promoted = result.session;
          toast.success(SIDE_CHAT_COPY.promoted, {
            action: {
              label: SIDE_CHAT_COPY.openSession,
              onClick: () =>
                openSession(
                  {
                    sessionId: promoted.id,
                    agentName: promoted.agent_name,
                    workspaceId,
                    ...(session.computerId ? { computerId: session.computerId } : {}),
                  },
                  { newWindow: false }
                ),
            },
          });
        },
        onError: () => toast.error(SIDE_CHAT_COPY.promoteFailed),
      }
    );
  };

  /** Resolves the refusal to show under the input, or null once the title is taken. */
  const commitRename = (id: string, title: string): string | null => {
    const error = sideChatTitleError(title);
    if (error) return error;
    store.trigger.sideRenameStarted({ id: null });
    const side = findSide(id);
    const name = title.trim();
    if (side && sideChatTitle(side) === name) return null;
    lifecycle.rename.mutate(
      { sideId: id, name },
      { onError: () => toast.error(SIDE_CHAT_COPY.renameFailed) }
    );
    return null;
  };

  return {
    actions: {
      onRenameStart: (id: string) => store.trigger.sideRenameStarted({ id }),
      onRenameCommit: commitRename,
      onRenameCancel: () => store.trigger.sideRenameStarted({ id: null }),
      onStop: (id: string) =>
        lifecycle.stop.mutate(
          { sideId: id },
          { onError: () => toast.error(SIDE_CHAT_COPY.stopFailed) }
        ),
      onPromote: promote,
      // Closing a side chat that answers or whose subagents still work stops them: confirm first
      // (US-008.AC-2).
      onClose: (id: string) => {
        const side = findSide(id);
        if (side && sideChatStoppable(side)) setClosingId(id);
        else closeSide(id);
      },
      onDelete: (id: string) => {
        const side = findSide(id);
        if (side) {
          setDeleteTarget({
            token: createClientId(),
            side,
            confirmedSubagentCount: null,
            ready: true,
            restoreFailed: false,
          });
        }
      },
      onReopen: (id: string) =>
        lifecycle.reopen.mutate(
          { sideId: id },
          {
            onSuccess: () => {
              onClosedOpenChange(false);
              chat.show({ kind: "side", id });
            },
            onError: () => toast.error(SIDE_CHAT_COPY.reopenFailed),
          }
        ),
    },
    closeDialog: {
      closing: close.isPending,
      open: closeTarget !== null,
      onConfirm: () => {
        if (closeTarget) closeSide(closeTarget.id);
      },
      onOpenChange: (open: boolean) => {
        if (!open) setClosingId(null);
      },
    },
    deleteDialog: {
      side: deleteSide,
      confirmedSubagentCount: deleteTarget?.confirmedSubagentCount ?? null,
      hasDraft: deleteSide ? sessionHasUnsentInput(deleteSide.id, session.computerId) : false,
      deleting: lifecycle.deleting,
      previewReady: deleteTarget?.ready ?? false,
      restoreFailed: deleteTarget?.restoreFailed ?? false,
      onOpenChange: (open: boolean) => {
        if (!open) setDeleteTarget(null);
      },
      onConfirm: (side: SessionSideItem) => {
        if (deleteTarget) void confirmDelete(deleteTarget.token, side);
      },
    },
  };
}
