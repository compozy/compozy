import type { TranscriptRowKey } from "@compozy/client-core/transcript";

import type { ComputerId } from "@/lib/computer-scope";
import { createStoreLogic } from "@xstate/store";
import { z } from "zod";

import type { SessionSideItem } from "../adapters/session-side-api";
import type { SubagentView } from "../components/subagents/types";
import {
  closeSide,
  confirmSideClose,
  confirmSideDelete,
  dismissSideDelete,
  type SessionSideDeleteSettlement,
  settleSideDelete,
  startSideDelete,
} from "./session-side-confirm-state";
import {
  discardSideDraft,
  editSideDraft,
  failSideDraftOpen,
  leaveSideChat,
  openSideDraft,
  releaseSideDraftAttachments,
  replaceSideView,
  requestSideDraftOpen,
  restoreSideDraft,
  retrySideDraftOpen,
  returnSideDraftQuestion,
  SESSION_SIDE_PANEL_INITIAL,
  type SessionSideDraft,
  type SessionSideDraftAttachment,
  type SessionSideDraftOpening,
  type SessionSidePanelState,
  type SessionSideView,
  seedSideReplies,
  seeSideReply,
  settleSideDraftAttachment,
  settleSideDraftOpen,
  settleSideList,
  showSideView,
  stageSideDraftAttachment,
} from "./session-side-panel-state";

export type { SessionSideDeleteSettlement } from "./session-side-confirm-state";
export type {
  SessionSideDeleteConfirm,
  SessionSideDraft,
  SessionSideDraftAttachment,
  SessionSideDrillIn,
  SessionSidePanelState,
  SessionSideView,
} from "./session-side-panel-state";

interface SubagentDrawerSelection {
  subagent: SubagentView;
  workspaceId: string;
  computerId?: ComputerId;
}

/** Target fields supplied by a caller requesting a jump; the store assigns `seq`. */
export interface MessagesDrawerTargetRequest {
  /** An item, never a mark: marks change when older history loads. */
  itemKey: string;
  /** Set by a press on a face, a quote, a find result or "See the talk". */
  ring: boolean;
  /** The words of a find result, highlighted in the message. */
  needles?: readonly string[];
}

/** Where the messages drawer opens. */
export interface MessagesDrawerTarget extends MessagesDrawerTargetRequest {
  /** Monotonic jump counter assigned on every `messagesShown`; highlight-only updates keep it. */
  seq: number;
}

export type MessagesDrawerOpenOrigin = "questions";

export interface MessagesDrawerOpenEvent extends MessagesDrawerTargetRequest {
  /** The control that opened the drawer; defaults to the focused element outside the drawer. */
  trigger?: HTMLElement | null;
  /** Keep focus in the opener when the drawer opens inline (e.g. Find). */
  keepFocus?: boolean;
  /** Explicit origin when another surface coordinates with the drawer opening (e.g. Questions). */
  from?: MessagesDrawerOpenOrigin;
}

/** A transcript scroll request issued by Previous/Next mark for virtualized rows far away. */
export interface MessagesTranscriptReveal {
  row: TranscriptRowKey;
  seq: number;
}

export interface MessagesReturnFocus {
  element: HTMLElement | null;
  itemKey: string;
  preferFace: boolean;
}

interface MessagesDrawerState {
  target: MessagesDrawerTarget | null;
  /** Monotonic jump counter for `target.seq`; survives close/reopen so every jump is distinct. */
  targetSeq: number;
  /** The item on screen, which lights its mark. The target until the reader scrolls. */
  visibleKey: string | null;
  width: number;
  transcriptReveal: MessagesTranscriptReveal | null;
  /** The control that opened the drawer; preserved across scroll sync and in-drawer jumps. */
  returnFocus: MessagesReturnFocus | null;
  /** When true, an inline drawer leaves focus in its opener; narrow overlay still takes focus. */
  keepFocus: boolean;
}

function sameNeedles(
  left: readonly string[] | undefined,
  right: readonly string[] | undefined
): boolean {
  const a = left ?? [];
  const b = right ?? [];
  if (a.length !== b.length) return false;
  for (let index = 0; index < a.length; index += 1) {
    if (a[index] !== b[index]) return false;
  }
  return true;
}

function normalizeNeedles(
  needles: readonly string[] | null | undefined
): readonly string[] | undefined {
  return needles && needles.length > 0 ? needles : undefined;
}

type Context = {
  selected: SubagentDrawerSelection | null;
  messages: MessagesDrawerState;
  side: SessionSidePanelState;
  width: number;
  returnFocus: HTMLElement | null;
};

function captureDrawerTrigger(explicit?: HTMLElement | null): HTMLElement | null {
  if (explicit !== undefined) return explicit;
  if (typeof document === "undefined") return null;
  const active = document.activeElement;
  if (!(active instanceof HTMLElement)) return null;
  if (active === document.body || active === document.documentElement) return null;
  if (active.closest('[data-slot="resizable-drawer"]')) return null;
  return active;
}

const withoutMessages = (messages: MessagesDrawerState): MessagesDrawerState =>
  messages.target === null
    ? messages
    : {
        ...messages,
        target: null,
        visibleKey: null,
        transcriptReveal: null,
        returnFocus: null,
        keepFocus: false,
      };

const withSide = (context: Context, side: SessionSidePanelState): Context =>
  side === context.side ? context : { ...context, side };

/**
 * The session window's one drawer (`_uiux.md` Component plan): a subagent transcript, the side
 * chat panel or the agent messages, never two. Exclusivity lives in these transitions only —
 * opening one closes the others — so no drawer coordinates another. A subagent of a side chat opens inside the side
 * panel instead (`sideDrillIn`, S5), so the side panel stays open.
 */
export const sessionWindowDrawerLogic = createStoreLogic({
  schemas: {
    emitted: {
      messagesOpened: z.object({
        from: z.literal("questions").optional(),
        width: z.number(),
      }),
    },
  },
  context: {
    selected: null,
    messages: {
      target: null,
      targetSeq: 0,
      visibleKey: null,
      width: 540,
      transcriptReveal: null,
      returnFocus: null,
      keepFocus: false,
    },
    side: SESSION_SIDE_PANEL_INITIAL,
    width: 480,
    returnFocus: null,
  } as Context,
  on: {
    opened: (
      context,
      {
        subagent,
        workspaceId,
        computerId,
        trigger,
      }: SubagentDrawerSelection & { trigger: HTMLElement | null }
    ) => ({
      ...context,
      selected: computerId ? { subagent, workspaceId, computerId } : { subagent, workspaceId },
      messages: withoutMessages(context.messages),
      side: { ...context.side, open: false },
      returnFocus: context.selected ? context.returnFocus : trigger,
    }),
    closed: context => ({ ...context, selected: null }),
    resized: (context, event: { width: number }) => ({
      ...context,
      width: Math.max(360, Math.min(800, event.width)),
    }),
    messagesShown: (context, event: MessagesDrawerOpenEvent, enqueue) => {
      const alreadyOpen = context.messages.target !== null;
      const capturedTrigger = captureDrawerTrigger(event.trigger);
      const isFindTrigger = Boolean(capturedTrigger?.closest('[data-testid="session-find-input"]'));
      const isMarkButtonTrigger = Boolean(capturedTrigger?.closest("button[data-item-key]"));
      const nextKeepFocus =
        event.keepFocus ?? (Boolean(event.needles && event.needles.length > 0) || isFindTrigger);
      const preserveReturnFocus =
        alreadyOpen && event.trigger === undefined && !isMarkButtonTrigger;
      const nextReturnFocus: MessagesReturnFocus = preserveReturnFocus
        ? (context.messages.returnFocus ?? {
            element: null,
            itemKey: event.itemKey,
            preferFace: event.ring,
          })
        : {
            element: capturedTrigger,
            itemKey: event.itemKey,
            preferFace: event.ring,
          };
      const nextNeedles = normalizeNeedles(event.needles);
      const nextSeq = context.messages.targetSeq + 1;
      enqueue.emit.messagesOpened({
        ...(event.from ? { from: event.from } : {}),
        width: context.messages.width,
      });
      return {
        ...context,
        selected: null,
        side: { ...context.side, open: false, renamingId: null },
        messages: {
          ...context.messages,
          target: {
            itemKey: event.itemKey,
            ring: event.ring,
            ...(nextNeedles ? { needles: nextNeedles } : {}),
            seq: nextSeq,
          },
          targetSeq: nextSeq,
          visibleKey: event.itemKey,
          returnFocus: nextReturnFocus,
          keepFocus: nextKeepFocus,
        },
      };
    },
    /** Updates or clears Find highlights on the open target without jumping or changing `visibleKey`. */
    messagesHighlighted: (context, event: { needles: readonly string[] | null }) => {
      const target = context.messages.target;
      if (target === null) return context;
      const nextNeedles = normalizeNeedles(event.needles);
      if (sameNeedles(target.needles, nextNeedles)) return context;
      return {
        ...context,
        messages: {
          ...context.messages,
          target: {
            itemKey: target.itemKey,
            ring: target.ring,
            ...(nextNeedles ? { needles: nextNeedles } : {}),
            seq: target.seq,
          },
        },
      };
    },
    /** The reader scrolled the open drawer to `itemKey`. */
    messagesViewed: (context, event: { itemKey: string }) =>
      context.messages.target === null || context.messages.visibleKey === event.itemKey
        ? context
        : { ...context, messages: { ...context.messages, visibleKey: event.itemKey } },
    messagesHidden: context =>
      context.messages.target === null
        ? context
        : { ...context, messages: withoutMessages(context.messages) },
    messagesTranscriptRevealed: (context, event: { row: TranscriptRowKey }) => ({
      ...context,
      messages: {
        ...context.messages,
        transcriptReveal: {
          row: event.row,
          seq: (context.messages.transcriptReveal?.seq ?? 0) + 1,
        },
      },
    }),
    messagesResized: (context, event: { width: number }) => ({
      ...context,
      messages: {
        ...context.messages,
        width: Math.max(420, Math.min(760, event.width)),
      },
    }),
    /** Shows the side panel on `view`, or on the view it kept while hidden. */
    sideShown: (context, event: { view?: SessionSideView; seenRevision?: number }) => ({
      ...context,
      selected: null,
      messages: withoutMessages(context.messages),
      side: event.view
        ? showSideView(context.side, event.view, event.seenRevision)
        : { ...context.side, open: true },
    }),
    sideHidden: context => ({
      ...context,
      side: { ...context.side, open: false, renamingId: null },
    }),
    /** "New side chat": an empty draft is reused, else `draftId` starts one; `text` seeds it. */
    sideDraftOpened: (context, event: { draftId: string; text?: string }) => ({
      ...context,
      selected: null,
      messages: withoutMessages(context.messages),
      side: openSideDraft(context.side, event.draftId, event.text),
    }),
    /** A draft whose open failed after its window closed: shown unless a drawer is in use. */
    sideDraftRestored: (context, event: { draft: SessionSideDraft }) =>
      withSide(
        context,
        restoreSideDraft(
          context.side,
          event.draft,
          context.selected === null && context.messages.target === null && !context.side.open
        )
      ),
    sideDraftEdited: (
      context,
      event: { draftId: string } & Partial<Pick<SessionSideDraft, "text" | "agentName" | "runtime">>
    ) => {
      const { draftId, ...patch } = event;
      return withSide(context, editSideDraft(context.side, draftId, patch));
    },
    sideDraftAttachmentStaged: (
      context,
      event: { draftId: string; attachment: SessionSideDraftAttachment }
    ) => withSide(context, stageSideDraftAttachment(context.side, event.draftId, event.attachment)),
    /** An upload finished: it updates its pending file only, never one removed meanwhile. */
    sideDraftAttachmentSettled: (
      context,
      event: {
        draftId: string;
        localId: string;
        result: Pick<SessionSideDraftAttachment, "serverId" | "state" | "error">;
      }
    ) =>
      withSide(
        context,
        settleSideDraftAttachment(context.side, event.draftId, event.localId, event.result)
      ),
    sideDraftAttachmentsReleased: (
      context,
      event: { draftId: string; localIds: readonly string[] }
    ) =>
      withSide(context, releaseSideDraftAttachments(context.side, event.draftId, event.localIds)),
    sideDraftDiscarded: (context, event: { draftId: string; openIds: readonly string[] }) =>
      withSide(context, discardSideDraft(context.side, event.draftId, event.openIds)),
    /** The draft's question and files leave the composer for the open request. */
    sideDraftRequested: (
      context,
      event: { draftId: string } & Pick<SessionSideDraftOpening, "key" | "request">
    ) => withSide(context, requestSideDraftOpen(context.side, event.draftId, event)),
    sideDraftRetried: (context, event: { key: string }) =>
      withSide(context, retrySideDraftOpen(context.side, event.key)),
    /** The side chat exists: its draft leaves and the panel shows the side chat. */
    sideDraftSettled: (context, event: { key: string; id: string }) =>
      withSide(context, settleSideDraftOpen(context.side, event.key, event.id)),
    sideDraftFailed: (context, event: { key: string; error: string }) =>
      withSide(context, failSideDraftOpen(context.side, event.key, event.error)),
    /** The sent question returns to the composer: refused by the daemon, or edited after a failure. */
    sideDraftQuestionReturned: (context, event: { key: string }) =>
      withSide(context, returnSideDraftQuestion(context.side, event.key)),
    /** A side chat closed, deleted or promoted here leaves the panel on the next one. */
    sideLeft: (context, event: { id: string; openIds: readonly string[] }) =>
      withSide(context, leaveSideChat(context.side, event.id, event.openIds)),
    /** An agent switch replaced a side chat with a new one: its tab follows (`_uiux.md` S3). */
    sideReplaced: (context, event: { fromId: string; toId: string }) =>
      withSide(context, replaceSideView(context.side, event.fromId, event.toId)),
    /** Close waits on "Stop and close" for `id`; null dismisses that confirmation. */
    sideCloseConfirmed: (context, event: { id: string | null }) =>
      withSide(context, confirmSideClose(context.side, event.id)),
    /** A side chat closed here: its confirmation ends and the panel leaves it. */
    sideClosed: (context, event: { id: string; openIds: readonly string[] }) =>
      withSide(context, closeSide(context.side, event.id, event.openIds)),
    /** The delete confirmation opens on the row as listed now; `token` names this instance. */
    sideDeleteConfirmed: (context, event: { token: string; side: SessionSideItem }) =>
      withSide(context, confirmSideDelete(context.side, event.token, event.side)),
    sideDeleteDismissed: context => withSide(context, dismissSideDelete(context.side)),
    sideDeleteStarted: (context, event: { token: string }) =>
      withSide(context, startSideDelete(context.side, event.token)),
    /** A delete settled: its confirmation follows `outcome`, and a gone family leaves the panel. */
    sideDeleteSettled: (
      context,
      event: {
        token: string;
        side: SessionSideItem;
        outcome: SessionSideDeleteSettlement;
        openIds: readonly string[];
      }
    ) => withSide(context, settleSideDelete(context.side, event)),
    sideRenameStarted: (context, event: { id: string | null }) =>
      withSide(context, { ...context.side, renamingId: event.id }),
    /** A subagent of the side chat on screen, inspected inside the panel (S5). */
    sideDrillInOpened: (context, event: { sideId: string; subagent: SubagentView }) => ({
      ...context,
      selected: null,
      messages: withoutMessages(context.messages),
      side: { ...context.side, open: true, drillIn: { ...event } },
    }),
    sideDrillInClosed: context => withSide(context, { ...context.side, drillIn: null }),
    sideReplySeen: (context, event: { id: string; revision: number }) =>
      withSide(context, seeSideReply(context.side, event.id, event.revision)),
    /**
     * A successful side list settles the view (`settleSideList`). The first read seeds every
     * reply as seen, so nothing that was there before this window opened starts unread.
     */
    sidesListed: (
      context,
      event: {
        ids: readonly string[];
        revisions: Readonly<Record<string, number>>;
        draftId: string;
      }
    ) =>
      withSide(
        context,
        settleSideList(seedSideReplies(context.side, event.revisions), event.ids, event.draftId)
      ),
  },
});

export type SessionWindowDrawerStore = ReturnType<typeof sessionWindowDrawerLogic.createStore>;
export type SessionWindowDrawerContext = ReturnType<
  SessionWindowDrawerStore["getSnapshot"]
>["context"];

/** Which drawer the window shows: at most one. */
export function sessionWindowDrawerKind(
  context: SessionWindowDrawerContext
): "subagent" | "side" | "messages" | "none" {
  if (context.selected !== null) return "subagent";
  if (context.messages.target !== null) return "messages";
  return context.side.open ? "side" : "none";
}
