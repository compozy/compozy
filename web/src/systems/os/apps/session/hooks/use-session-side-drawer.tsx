import type { ResizableDrawerProps } from "@compozy/ui";
import { useSelector } from "@xstate/store-react";
import { useRef, useState } from "react";

import {
  canHostSideChats,
  findSessionFocusTarget,
  isSideDraftEmpty,
  type SessionPayload,
  type SessionSideDraftTab,
  type SessionSideHeaderModel,
  type SessionSidePanelState,
  sideDraftTitle,
  type SubagentNavigation,
  useSessionSides,
} from "@/systems/session";

import type { SessionWindowSideChat } from "../use-session-window-side-chat";
import { useSideChatActions } from "./use-side-chat-actions";

function draftTabs(panel: SessionSidePanelState, parent: SessionPayload): SessionSideDraftTab[] {
  return panel.drafts.map(draft => ({
    id: draft.id,
    title: sideDraftTitle(draft.text),
    agentName: draft.agentName ?? parent.agent_name,
  }));
}

/**
 * The side chat panel's behavior (`_uiux.md` S1–S5): the header model, the lifecycle actions and
 * their confirmations, the subagent drill-in, focus back to the main pane, and Escape — rename
 * first, then the drill-in, then the panel — only while focus is inside the non-modal panel.
 */
export function useSessionSideDrawer({
  chat,
  session,
  workspaceId,
  readOnly,
  openSession,
}: {
  chat: SessionWindowSideChat;
  session: SessionPayload;
  workspaceId: string;
  readOnly: boolean;
  openSession: SubagentNavigation["openSession"];
}) {
  const hostRef = useRef<HTMLDivElement>(null);
  const panelRef = useRef<HTMLDivElement>(null);
  const width = useSelector(chat.store, snapshot => snapshot.context.width);
  const [closedOpen, setClosedOpen] = useState(false);
  const { panel, list, store } = chat;
  const closedList = useSessionSides(workspaceId, session.id, {
    enabled: canHostSideChats(session),
    closed: panel.open && closedOpen,
  });
  const { actions, closeDialog, deleteDialog } = useSideChatActions({
    chat,
    session,
    workspaceId,
    closed: closedList.closed,
    openSession,
    onClosedOpenChange: setClosedOpen,
  });
  const view = panel.view;
  const currentSide =
    view?.kind === "side" ? (list.sides.find(side => side.id === view.id) ?? null) : null;
  // A viewer reads side chats but never writes one: drafts stay out of its panel.
  const currentDraft =
    !readOnly && view?.kind === "draft"
      ? (panel.drafts.find(draft => draft.id === view.draftId) ?? null)
      : null;
  const drafts = readOnly ? [] : draftTabs(panel, session);
  const currentTab = drafts.find(tab => tab.id === currentDraft?.id) ?? null;
  const drillIn =
    panel.drillIn && currentSide && panel.drillIn.sideId === currentSide.id ? panel.drillIn : null;

  const mainComposer = () => findSessionFocusTarget(hostRef.current, "composer");
  /** Focus is in this panel: the drawer's popup holds the panel body. */
  const panelHasFocus = () => {
    const popup = panelRef.current?.closest<HTMLElement>('[data-slot="resizable-drawer"]');
    return Boolean(popup?.contains(popup.ownerDocument.activeElement));
  };
  const openIds = () => list.sides.map(side => side.id);
  // A discardable draft shows × in place of the `…` menu: one with content, or one among others.
  const discardable =
    currentDraft !== null &&
    (!isSideDraftEmpty(currentDraft) || drafts.length + list.sides.length > 1);

  const header: SessionSideHeaderModel = {
    sides: list.sides,
    drafts,
    current: currentSide
      ? { kind: "side", side: currentSide }
      : currentTab
        ? { kind: "draft", draft: currentTab }
        : null,
    seenReplyRevisionById: panel.seenReplyRevisionById,
    readOnly,
    renaming: currentSide !== null && panel.renamingId === currentSide.id,
    closed: closedList.closed,
    closedOpen,
    onClosedOpenChange: setClosedOpen,
    onSelectSide: id => chat.show({ kind: "side", id }),
    onSelectDraft: draftId => chat.show({ kind: "draft", draftId }),
    onNew: () => chat.openNewDraft(),
    ...(discardable
      ? {
          onDiscardDraft: (draftId: string) =>
            store.trigger.sideDraftDiscarded({ draftId, openIds: openIds() }),
        }
      : {}),
    onHide: () => store.trigger.sideHidden(),
    ...actions,
  };

  return {
    hostRef,
    panelRef,
    header,
    currentSide,
    currentDraft,
    drillIn,
    drawer: {
      open: panel.open,
      width,
      returnFocus: mainComposer,
      onOpenChange: ((open, details) => {
        if (open) return;
        // Non-modal: Escape reaches every open drawer, so only one holding focus acts (`_uiux.md`).
        if (details.reason === "escape-key") {
          if (!panelHasFocus()) return;
          const { renamingId, drillIn: drilled } = store.getSnapshot().context.side;
          if (renamingId) {
            store.trigger.sideRenameStarted({ id: null });
            return;
          }
          if (drilled) {
            store.trigger.sideDrillInClosed();
            return;
          }
        }
        store.trigger.sideHidden();
      }) satisfies ResizableDrawerProps["onOpenChange"],
      onWidthChange: (next: number) => store.trigger.resized({ width: next }),
    },
    closeDialog,
    deleteDialog,
    /** A drill-in's subagent navigation: its own window, never inside this panel. */
    navigation: { openSession } satisfies SubagentNavigation,
  };
}
