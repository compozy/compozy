import { ResizableDrawer } from "@compozy/ui";
import type { ReactNode } from "react";

import {
  SessionSideCloseDialog,
  SessionSideDeleteDialog,
  SessionSideHeader,
  SessionSidePanelBody,
  type SessionPayload,
  SessionTranscriptSelectionToolbar,
  SIDE_CHAT_COPY,
  sideChatHostRefusal,
  sideChatTitle,
  type SubagentNavigation,
} from "@/systems/session";

import { useSessionSideDrawer } from "./hooks/use-session-side-drawer";
import { useSideThreadBody } from "./hooks/use-side-thread-body";
import { SessionSideDraftPane } from "./session-side-draft-pane";
import { SessionSideSubagentBody, SessionSideSubagentHeader } from "./session-side-subagent-view";
import type { SessionWindowSideChat } from "./use-session-window-side-chat";

/**
 * The side chat panel (`_uiux.md` S1–S5): the window's drawer placement shared with the subagent
 * drawer, non-modal so the main session stays usable beside it. Hiding keeps every side chat
 * running; focus returns to the main composer. A viewer follows side chats but changes none.
 */
export function SessionSideDrawer({
  chat,
  session,
  workspaceId,
  readOnly,
  openSession,
  children,
}: {
  chat: SessionWindowSideChat;
  session: SessionPayload;
  workspaceId: string;
  readOnly: boolean;
  openSession: SubagentNavigation["openSession"];
  children: ReactNode;
}) {
  const drawer = useSessionSideDrawer({ chat, session, workspaceId, readOnly, openSession });
  const { currentSide, currentDraft, drillIn, header } = drawer;
  const threadBody = useSideThreadBody({
    chat,
    parent: session,
    workspaceId,
    sideId: currentSide?.id ?? null,
    readOnly,
  });
  const drill = drillIn
    ? {
        sideId: drillIn.sideId,
        sideTitle: currentSide ? sideChatTitle(currentSide) : SIDE_CHAT_COPY.untitled,
        subagent: drillIn.subagent,
        workspaceId,
        readOnly,
        navigation: drawer.navigation,
        onBack: () => chat.store.trigger.sideDrillInClosed(),
        onHide: () => chat.store.trigger.sideHidden(),
      }
    : null;

  const body = (() => {
    if (drill) return <SessionSideSubagentBody {...drill} />;
    if (currentDraft) {
      return (
        <SessionSideDraftPane
          chat={chat}
          draft={currentDraft}
          parent={session}
          readOnly={readOnly}
          workspaceId={workspaceId}
        />
      );
    }
    const view = chat.panel.view;
    if (view?.kind === "side") return <SessionSidePanelBody state={threadBody} />;
    // The restored default waits for the first list: loading, or Retry when it can't be read.
    if (view?.kind === "pending") {
      return (
        <SessionSidePanelBody
          state={
            chat.list.isError ? { kind: "unavailable", onRetry: chat.list.refetch } : threadBody
          }
        />
      );
    }
    return (
      <SessionSidePanelBody state={{ kind: "empty", readOnly, onNew: () => chat.openNewDraft() }} />
    );
  })();

  return (
    <ResizableDrawer
      {...drawer.drawer}
      modal={false}
      title={SIDE_CHAT_COPY.toggle}
      header={
        drill ? <SessionSideSubagentHeader {...drill} /> : <SessionSideHeader model={header} />
      }
      content={
        <>
          <div className="contents" data-side-chat-pane="" ref={drawer.panelRef}>
            {body}
          </div>
          <SessionSideCloseDialog {...drawer.closeDialog} />
          <SessionSideDeleteDialog {...drawer.deleteDialog} />
        </>
      }
    >
      <div className="contents" ref={drawer.hostRef}>
        {children}
      </div>
      <SessionTranscriptSelectionToolbar
        enabled={!readOnly && session.archived_at === null && sideChatHostRefusal(session) === null}
        hostRef={drawer.hostRef}
        onAsk={quote => chat.openNewDraft(quote)}
      />
    </ResizableDrawer>
  );
}
