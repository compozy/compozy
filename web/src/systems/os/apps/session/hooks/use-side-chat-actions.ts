import { toast } from "@compozy/ui";
import { useState } from "react";

import {
  type SessionPayload,
  type SessionSideItem,
  SIDE_CHAT_COPY,
  sessionHasUnsentInput,
  sideChatTitle,
  sideChatTitleError,
  type SubagentNavigation,
  useCloseSideChat,
  useSideChatLifecycle,
} from "@/systems/session";

import type { SessionWindowSideChat } from "../use-session-window-side-chat";

/** The side chat a delete confirmation is for, and the subagent count seen before a conflict. */
interface DeleteTarget {
  id: string;
  confirmedSubagentCount: number | null;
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
  const openIds = () => list.sides.map(side => side.id);
  const findSide = (id: string) =>
    list.sides.find(side => side.id === id) ?? closed.find(side => side.id === id) ?? null;
  // A confirmation whose side chat left the list (closed elsewhere) dismisses itself.
  const closeTarget = list.sides.find(side => side.id === closingId) ?? null;
  const deleteSide = deleteTarget ? findSide(deleteTarget.id) : null;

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

  const confirmDelete = async (side: SessionSideItem) => {
    const outcome = await lifecycle.deleteSide(side);
    switch (outcome.kind) {
      case "deleted":
        setDeleteTarget(null);
        store.trigger.sideLeft({ id: side.id, openIds: openIds() });
        return;
      case "changed":
        // The list was reread: the dialog names what grew and asks again (`_uiux.md` S4).
        setDeleteTarget({ id: side.id, confirmedSubagentCount: side.owned_subagent_count });
        return;
      case "gone":
        setDeleteTarget(null);
        toast.error(SIDE_CHAT_COPY.deleteGone);
        return;
      case "failed":
        toast.error(outcome.message ?? SIDE_CHAT_COPY.deleteFailed);
    }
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
      // Closing a side chat that is still answering stops it: confirm first (US-008.AC-2).
      onClose: (id: string) => {
        if (findSide(id)?.prompting) setClosingId(id);
        else closeSide(id);
      },
      onDelete: (id: string) => setDeleteTarget({ id, confirmedSubagentCount: null }),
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
      onOpenChange: (open: boolean) => {
        if (!open) setDeleteTarget(null);
      },
      onConfirm: (side: SessionSideItem) => void confirmDelete(side),
    },
  };
}
