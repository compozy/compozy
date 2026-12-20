import { getLocale } from "@compozy/i18n";
import { toast } from "@compozy/ui";
import { useEffect, useRef } from "react";

import { createClientId } from "@/lib/client-id";

import {
  type SessionPayload,
  type SessionSideItem,
  sideChatCopy,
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

/** What a settled delete tells the operator; a committed delete with failed cleanup says so. */
function reportDeleteOutcome(outcome: SideChatDeleteOutcome): void {
  const copy = sideChatCopy(getLocale());
  switch (outcome.kind) {
    case "changed":
      if (outcome.side === null) toast.error(copy.deleteRereadFailed);
      return;
    case "gone":
      toast.error(copy.deleteGone);
      return;
    case "cleanup-failed":
      toast.error(copy.deleteCleanupFailed, { description: outcome.message });
      return;
    case "failed":
      toast.error(outcome.message ?? copy.deleteFailed);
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
  const { list, panel, store } = chat;
  const scope = { workspaceId, parentSessionId: session.id, profile: session.profile_name };
  const lifecycle = useSideChatLifecycle(scope);
  const close = useCloseSideChat(scope);
  // The drawer store owns both confirmations and their transitions (`session-side-confirm-state`).
  const { closingId, deleteConfirm } = panel;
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
  const deleteSide = deleteConfirm?.side ?? null;

  const closeSide = (id: string) => {
    close.mutate(
      { sideId: id },
      {
        onSuccess: () => store.trigger.sideClosed({ id, openIds: openIds() }),
        onError: () => toast.error(sideChatCopy(getLocale()).closeFailed),
      }
    );
  };

  const confirmDelete = async (token: string, side: SessionSideItem) => {
    store.trigger.sideDeleteStarted({ token });
    const outcome = await lifecycle.deleteSide(side);
    store.trigger.sideDeleteSettled({ token, side, outcome, openIds: openIds() });
    reportDeleteOutcome(outcome);
  };

  const promote = (id: string) => {
    lifecycle.promote.mutate(
      { sideId: id },
      {
        onSuccess: result => {
          store.trigger.sideLeft({ id, openIds: openIds() });
          const promoted = result.session;
          const copy = sideChatCopy(getLocale());
          toast.success(copy.promoted, {
            action: {
              label: copy.openSession,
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
        onError: () => toast.error(sideChatCopy(getLocale()).promoteFailed),
      }
    );
  };

  /** Resolves the refusal to show under the input, or null once the title is taken. */
  const commitRename = (id: string, title: string): string | null => {
    const locale = getLocale();
    const error = sideChatTitleError(title, locale);
    if (error) return error;
    store.trigger.sideRenameStarted({ id: null });
    const side = findSide(id);
    const name = title.trim();
    if (side && sideChatTitle(side, locale) === name) return null;
    lifecycle.rename.mutate(
      { sideId: id, name },
      { onError: () => toast.error(sideChatCopy(getLocale()).renameFailed) }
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
          { onError: () => toast.error(sideChatCopy(getLocale()).stopFailed) }
        ),
      onPromote: promote,
      // Closing a side chat that answers or whose subagents still work stops them: confirm first
      // (US-008.AC-2).
      onClose: (id: string) => {
        const side = findSide(id);
        if (side && sideChatStoppable(side)) store.trigger.sideCloseConfirmed({ id });
        else closeSide(id);
      },
      onDelete: (id: string) => {
        const side = findSide(id);
        if (side) store.trigger.sideDeleteConfirmed({ token: createClientId(), side });
      },
      onReopen: (id: string) =>
        lifecycle.reopen.mutate(
          { sideId: id },
          {
            onSuccess: () => {
              onClosedOpenChange(false);
              chat.show({ kind: "side", id });
            },
            onError: () => toast.error(sideChatCopy(getLocale()).reopenFailed),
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
        if (!open) store.trigger.sideCloseConfirmed({ id: null });
      },
    },
    deleteDialog: {
      side: deleteSide,
      confirmedSubagentCount: deleteConfirm?.confirmedSubagentCount ?? null,
      hasDraft: deleteSide ? sessionHasUnsentInput(deleteSide.id, session.computerId) : false,
      deleting: lifecycle.deleting,
      previewReady: deleteConfirm?.ready ?? false,
      restoreFailed: deleteConfirm?.restoreFailed ?? false,
      onOpenChange: (open: boolean) => {
        if (!open) store.trigger.sideDeleteDismissed();
      },
      onConfirm: (side: SessionSideItem) => {
        if (deleteConfirm) void confirmDelete(deleteConfirm.token, side);
      },
    },
  };
}
