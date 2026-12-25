import { useLocale } from "@compozy/i18n/react";
import { toast } from "@compozy/ui";
import { useSelector, useStore } from "@xstate/store-react";
import { useEffect, useEffectEvent } from "react";

import type {
  SessionComposerSubmitInterceptor,
  SessionComposerSubmitResult,
} from "@/components/assistant-ui/session-composer";
import {
  canHostSideChats,
  newSideDraftId,
  parseSideCommand,
  type SessionPayload,
  type SessionSideView,
  sideChatPanelToggle,
  sideChatHostRefusal,
  sideChatUnread,
  sessionWindowDrawerLogic,
  subscribeSessionNewSideChat,
  subscribeSessionSideToggle,
  useOpenSideChat,
  useSessionSides,
} from "@/systems/session";

import { useShortcutActionLabel } from "./hooks/use-shortcut-action-label";

const SIDE_COMMANDS = new Set(["/side", "/btw"]);

/**
 * One session window's side chats (`_uiux.md` Component plan): the window's single drawer store
 * (shared with the subagent drawer), the side list, the open mutation, the head toggle, the
 * `session.side.toggle` shortcut, and the `/side` and `/btw` routing for both submit paths.
 */
export function useSessionWindowSideChat({
  windowId,
  session,
  workspaceId,
}: {
  windowId: string;
  session: SessionPayload;
  workspaceId: string;
}) {
  const locale = useLocale();
  const store = useStore(sessionWindowDrawerLogic);
  const panel = useSelector(store, snapshot => snapshot.context.side);
  const supported = canHostSideChats(session);
  const list = useSessionSides(workspaceId, session.id, { enabled: supported });
  const opener = useOpenSideChat({
    workspaceId,
    sessionId: session.id,
    store,
    onRefused: message => toast.error(message),
  });
  const shortcut = useShortcutActionLabel("session.side.toggle");
  const view = panel.view;
  const visibleId = panel.open && view?.kind === "side" && !panel.drillIn ? view.id : null;

  /**
   * The kept view while its side chat or draft still exists, else the last viewed or newest side
   * chat, else a new draft. Before the first list arrives that choice is `pending`: an empty
   * placeholder list must not pick a new draft over existing side chats (B-009).
   */
  const restoredView = (): SessionSideView | null => {
    const { view: kept, lastViewedId, drafts } = store.getSnapshot().context.side;
    if (kept?.kind === "draft" && drafts.some(draft => draft.id === kept.draftId)) return kept;
    if (!list.loaded) return { kind: "pending" };
    if (kept?.kind === "side" && list.sides.some(side => side.id === kept.id)) return kept;
    const id =
      lastViewedId && list.sides.some(side => side.id === lastViewedId)
        ? lastViewedId
        : list.sides[0]?.id;
    if (id) return { kind: "side", id };
    const draft = drafts.at(-1);
    return draft ? { kind: "draft", draftId: draft.id } : null;
  };
  const revisionOf = (id: string) => list.sides.find(side => side.id === id)?.last_reply_revision;

  /** "New side chat": an empty draft is reused; `text` seeds a quote from the main transcript. */
  const openNewDraft = (text?: string) => {
    if (!supported) return;
    store.trigger.sideDraftOpened({ draftId: newSideDraftId(), ...(text ? { text } : {}) });
  };
  /** Shows `view`, or restores the kept one; a side chat shown counts its reply as seen. */
  const show = (next?: SessionSideView) => {
    const target = next ?? restoredView();
    if (target === null) {
      openNewDraft();
      return;
    }
    store.trigger.sideShown({
      view: target,
      ...(target.kind === "side" ? { seenRevision: revisionOf(target.id) } : {}),
    });
  };
  const toggle = () => {
    if (!supported) return;
    if (store.getSnapshot().context.side.open) store.trigger.sideHidden();
    else show();
  };

  const onShortcut = useEffectEvent(toggle);
  useEffect(() => subscribeSessionSideToggle(windowId, () => onShortcut()), [windowId]);

  const onNewSideChatRequest = useEffectEvent(() => openNewDraft());
  useEffect(
    () => subscribeSessionNewSideChat(session.id, () => onNewSideChatRequest()),
    [session.id]
  );

  // Each successful list read is the server's word on which side chats are open: it settles a
  // pending default and moves off a side chat closed or deleted in another window (US-008.EC-1).
  const onListed = useEffectEvent(() => {
    store.trigger.sidesListed({
      ids: list.sides.map(side => side.id),
      revisions: Object.fromEntries(list.sides.map(side => [side.id, side.last_reply_revision])),
      draftId: newSideDraftId(),
    });
  });
  const listedAt = list.listedAt;
  useEffect(() => {
    if (listedAt > 0) onListed();
  }, [listedAt]);

  // A reply that completes while its side chat is on screen is read at once (B-016).
  const visibleRevision = visibleId ? (revisionOf(visibleId) ?? 0) : 0;
  useEffect(() => {
    if (visibleId && visibleRevision > 0) {
      store.trigger.sideReplySeen({ id: visibleId, revision: visibleRevision });
    }
  }, [store, visibleId, visibleRevision]);

  const unreadCount = list.sides.filter(side =>
    sideChatUnread(side, panel.seenReplyRevisionById[side.id] ?? 0, side.id === visibleId)
  ).length;

  const submitInterceptor: SessionComposerSubmitInterceptor = {
    claims: text => parseSideCommand(text) !== null,
    submit: async ({
      text,
      attachmentCount,
      attachments,
      attachmentBlocker,
    }): Promise<SessionComposerSubmitResult> => {
      const command = parseSideCommand(text);
      if (!command) return false;
      // The same eligibility as the toggle and the command menu; the text stays in the composer.
      const refusal = sideChatHostRefusal(session, locale);
      if (refusal) {
        toast.error(refusal);
        return false;
      }
      // A file still saving (or refused) can't travel yet: the draft stays where it was typed.
      if (attachmentCount > 0 && attachmentBlocker) {
        toast.error(attachmentBlocker);
        return false;
      }
      const files = attachments.map(({ serverId, name, mimeType, bytes }) => ({
        serverId,
        name,
        mimeType,
        bytes,
      }));
      // A bare `/side` without files opens a new side chat draft and sends nothing (US-001.AC-4).
      if (command.message === "" && files.length === 0) {
        openNewDraft();
        return true;
      }
      // With files, even a bare `/side` sends them alone. The composer holds the submission until
      // its side chat opens, through Retry too, and then lets go of the text and the files sent.
      const outcome = await opener.openFromMain({ message: command.message }, files);
      if (outcome === "refused") return false;
      return files.length > 0 ? { consumeAttachments: true } : true;
    },
  };

  /** The `/side` or `/btw` chip picked from the command menu: a new side chat draft. */
  const onCommandAction = (token: string): boolean => {
    if (!SIDE_COMMANDS.has(token) || !supported) return false;
    openNewDraft();
    return true;
  };

  return {
    store,
    panel,
    list,
    opener,
    show,
    openNewDraft,
    toggle,
    submitInterceptor,
    onCommandAction,
    /** The head toggle; absent where the session can't hold side chats. */
    control: supported
      ? {
          ...sideChatPanelToggle(locale),
          attention: list.attention,
          count: list.sides.length,
          runningCount: list.runningCount,
          unreadCount,
          onToggle: toggle,
          open: panel.open,
          shortcut: shortcut ?? undefined,
        }
      : undefined,
  };
}

export type SessionWindowSideChat = ReturnType<typeof useSessionWindowSideChat>;
