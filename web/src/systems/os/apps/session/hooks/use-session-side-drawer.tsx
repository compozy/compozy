import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import type { ResizableDrawerProps } from "@compozy/ui";
import { useSelector } from "@xstate/store-react";
import { useRef, useState } from "react";

import {
  canHostSideChats,
  findSessionFocusTarget,
  isSideDraftEmpty,
  type SessionPayload,
  type SessionSideDraft,
  type SessionSideDraftTab,
  type SessionSideHeaderModel,
  type SessionSideItem,
  type SessionSidePanelState,
  sideDraftSending,
  sideDraftTitle,
  type SubagentNavigation,
  useSessionSides,
} from "@/systems/session";

import type { SessionWindowSideChat } from "../use-session-window-side-chat";
import { useSideChatActions } from "./use-side-chat-actions";

type SideChatStore = SessionWindowSideChat["store"];

/** What the panel shows: the side chat or draft on screen, the draft tabs, and the drill-in. */
interface SidePanelView {
  currentSide: SessionSideItem | null;
  currentDraft: SessionSideDraft | null;
  drafts: SessionSideDraftTab[];
  current: SessionSideHeaderModel["current"];
  drillIn: SessionSidePanelState["drillIn"];
}

function draftTabs(
  panel: SessionSidePanelState,
  parent: SessionPayload,
  locale: Locale
): SessionSideDraftTab[] {
  return panel.drafts.map(draft => ({
    id: draft.id,
    title: sideDraftTitle(draft.text, locale),
    agentName: draft.agentName ?? parent.agent_name,
  }));
}

function findDraft(panel: SessionSidePanelState): SessionSideDraft | null {
  const view = panel.view;
  if (view?.kind !== "draft") return null;
  return panel.drafts.find(draft => draft.id === view.draftId) ?? null;
}

function findSide(
  panel: SessionSidePanelState,
  sides: readonly SessionSideItem[]
): SessionSideItem | null {
  const view = panel.view;
  if (view?.kind !== "side") return null;
  return sides.find(side => side.id === view.id) ?? null;
}

function headerCurrent(
  side: SessionSideItem | null,
  tab: SessionSideDraftTab | undefined
): SessionSideHeaderModel["current"] {
  if (side) return { kind: "side", side };
  return tab ? { kind: "draft", draft: tab } : null;
}

/** A viewer reads side chats but never writes one: drafts stay out of its panel. */
function sidePanelView(
  panel: SessionSidePanelState,
  sides: readonly SessionSideItem[],
  parent: SessionPayload,
  readOnly: boolean,
  locale: Locale
): SidePanelView {
  const currentSide = findSide(panel, sides);
  const currentDraft = readOnly ? null : findDraft(panel);
  const drafts = readOnly ? [] : draftTabs(panel, parent, locale);
  const tab = drafts.find(item => item.id === currentDraft?.id);
  const drillIn = currentSide && panel.drillIn?.sideId === currentSide.id ? panel.drillIn : null;
  return { currentSide, currentDraft, drafts, current: headerCurrent(currentSide, tab), drillIn };
}

/**
 * A discardable draft shows × in place of the `…` menu: one with content, or one among others.
 * A draft whose open request is on its way stays until the request settles: its side chat may
 * already exist, and the submission that sent it waits on that outcome.
 */
function isDiscardable(view: SidePanelView, sideCount: number): boolean {
  if (view.currentDraft === null || sideDraftSending(view.currentDraft)) return false;
  return !isSideDraftEmpty(view.currentDraft) || view.drafts.length + sideCount > 1;
}

/**
 * Escape reaches every open drawer of a non-modal window, so only the one holding focus acts: it
 * cancels a rename first, then leaves the drill-in, then hides the panel (`_uiux.md`).
 */
function onSidePanelOpenChange(
  store: SideChatStore,
  panelHasFocus: () => boolean,
  open: boolean,
  details: Parameters<ResizableDrawerProps["onOpenChange"]>[1]
): void {
  if (open) return;
  if (details.reason === "escape-key") {
    if (!panelHasFocus()) return;
    const { renamingId, drillIn } = store.getSnapshot().context.side;
    if (renamingId) {
      store.trigger.sideRenameStarted({ id: null });
      return;
    }
    if (drillIn) {
      store.trigger.sideDrillInClosed();
      return;
    }
  }
  store.trigger.sideHidden();
}

/**
 * The side chat panel's behavior (`_uiux.md` S1–S5): the header model, the lifecycle actions and
 * their confirmations, the subagent drill-in, focus back to the main pane, and Escape.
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
  const locale = useLocale();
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
  const view = sidePanelView(panel, list.sides, session, readOnly, locale);
  const renaming = view.currentSide !== null && panel.renamingId === view.currentSide.id;
  const mainComposer = () => findSessionFocusTarget(hostRef.current, "composer");
  /** Focus is in this panel: the drawer's popup holds the panel body. */
  const panelHasFocus = () => {
    const popup = panelRef.current?.closest<HTMLElement>('[data-slot="resizable-drawer"]');
    return Boolean(popup?.contains(popup.ownerDocument.activeElement));
  };
  const discard = (draftId: string) =>
    chat.opener.discard(
      draftId,
      list.sides.map(side => side.id)
    );

  const header: SessionSideHeaderModel = {
    sides: list.sides,
    drafts: view.drafts,
    current: view.current,
    seenReplyRevisionById: panel.seenReplyRevisionById,
    readOnly,
    renaming,
    closed: closedList.closed,
    closedStatus: closedList.closedStatus,
    onClosedRetry: closedList.refetchClosed,
    closedOpen,
    onClosedOpenChange: setClosedOpen,
    onSelectSide: id => chat.show({ kind: "side", id }),
    onSelectDraft: draftId => chat.show({ kind: "draft", draftId }),
    onNew: () => chat.openNewDraft(),
    ...(isDiscardable(view, list.sides.length) ? { onDiscardDraft: discard } : {}),
    onHide: () => store.trigger.sideHidden(),
    ...actions,
  };

  return {
    hostRef,
    panelRef,
    header,
    currentSide: view.currentSide,
    currentDraft: view.currentDraft,
    drillIn: view.drillIn,
    drawer: {
      open: panel.open,
      width,
      returnFocus: mainComposer,
      onOpenChange: ((open, details) =>
        onSidePanelOpenChange(
          store,
          panelHasFocus,
          open,
          details
        )) satisfies ResizableDrawerProps["onOpenChange"],
      onWidthChange: (next: number) => store.trigger.resized({ width: next }),
    },
    closeDialog,
    deleteDialog,
    /** A drill-in's subagent navigation: its own window, never inside this panel. */
    navigation: { openSession } satisfies SubagentNavigation,
  };
}
