import type { OpenSessionSideRequest, SessionSideItem } from "../adapters/session-side-api";
import type { SubagentView } from "../components/subagents/types";
import type { SessionContinueRuntimeOverride } from "../lib/session-continue-runtime";

/** One file staged for a draft: uploaded under the source session, sent by its server id. */
export interface SessionSideDraftAttachment {
  localId: string;
  /** Null while the upload runs or after it failed. */
  serverId: string | null;
  name: string;
  mimeType: string;
  bytes: number;
  state: "uploading" | "ready" | "error";
  error?: string;
}

/**
 * The question a draft sent. It left the composer: the panel shows it as a sent message, and the
 * composer starts on the next one. Retry re-sends this exact request with its key, so it reaches
 * the same side chat (US-001.EC-5).
 */
export interface SessionSideDraftOpening {
  key: string;
  message: string;
  attachments: SessionSideDraftAttachment[];
  request: OpenSessionSideRequest;
  error: string | null;
}

/**
 * A local "New side chat" draft (`draft-<uuid>`): text, agent, runtime and staged files survive
 * hide, switching and a failed or refused open. Nothing exists on the daemon until it is sent.
 */
export interface SessionSideDraft {
  id: string;
  text: string;
  /** Null keeps the source session's agent. */
  agentName: string | null;
  /** Null keeps the chosen agent's runtime. */
  runtime: SessionContinueRuntimeOverride | null;
  attachments: SessionSideDraftAttachment[];
  opening: SessionSideDraftOpening | null;
  /**
   * The failed request that Edit returned to the composer. The daemon can have its side chat, so a
   * send with the same content repeats this request and its key.
   */
  returned: OpenSessionSideRequest | null;
}

/** What the side chat panel shows. `pending` waits on the first list to pick a default. */
export type SessionSideView =
  | { kind: "pending" }
  | { kind: "draft"; draftId: string }
  | { kind: "side"; id: string };

/** A subagent of a side chat inspected inside the panel (`_uiux.md` S5). */
export interface SessionSideDrillIn {
  sideId: string;
  subagent: SubagentView;
}

/**
 * The delete confirmation: the row the operator reviews, frozen when the dialog opens so a later
 * list refresh never changes what Confirm authorizes; the subagent count seen before a family
 * change; and whether the reviewed row may be confirmed (false while a delete or reread runs, or
 * after a reread failed). `restoreFailed` marks a delete that deleted nothing but left files
 * unrestored: the dialog says so and offers no retry. `token` names this dialog instance: a delete
 * that settles after the dialog was canceled never changes a dialog opened again for the same
 * side chat.
 */
export interface SessionSideDeleteConfirm {
  token: string;
  side: SessionSideItem;
  confirmedSubagentCount: number | null;
  ready: boolean;
  restoreFailed: boolean;
}

export interface SessionSidePanelState {
  open: boolean;
  /** Kept while hidden, so the toggle or ⌘⌥S brings back the same side chat (US-007.AC-2). */
  view: SessionSideView | null;
  lastViewedId: string | null;
  drafts: SessionSideDraft[];
  drillIn: SessionSideDrillIn | null;
  /**
   * The last completed reply the operator saw, per side chat (`last_reply_revision`). It names
   * one reply, not a high-water mark: a cleared conversation restarts the sequence.
   */
  seenReplyRevisionById: Record<string, number>;
  /** The first successful list seeded `seenReplyRevisionById`; later side chats start at zero. */
  repliesSeeded: boolean;
  renamingId: string | null;
  /** The side chat whose Close waits on "Stop and close" (it still answers). */
  closingId: string | null;
  deleteConfirm: SessionSideDeleteConfirm | null;
}

export const SESSION_SIDE_PANEL_INITIAL: SessionSidePanelState = {
  open: false,
  view: null,
  lastViewedId: null,
  drafts: [],
  drillIn: null,
  seenReplyRevisionById: {},
  repliesSeeded: false,
  renamingId: null,
  closingId: null,
  deleteConfirm: null,
};

export function emptySideDraft(id: string, text = ""): SessionSideDraft {
  return {
    id,
    text,
    agentName: null,
    runtime: null,
    attachments: [],
    opening: null,
    returned: null,
  };
}

/**
 * A draft holds nothing the operator would lose by discarding it: no text, files, open request,
 * or chosen agent or runtime.
 */
export function isSideDraftEmpty(draft: SessionSideDraft): boolean {
  return (
    draft.text.trim() === "" &&
    draft.attachments.length === 0 &&
    draft.opening === null &&
    draft.agentName === null &&
    draft.runtime === null
  );
}

/** The draft's open request is on its way: neither opened nor failed yet. */
export function sideDraftSending(draft: SessionSideDraft): boolean {
  return draft.opening !== null && draft.opening.error === null;
}

export function findSideDraft(
  state: SessionSidePanelState,
  draftId: string
): SessionSideDraft | undefined {
  return state.drafts.find(draft => draft.id === draftId);
}

function updateDraft(
  state: SessionSidePanelState,
  draftId: string,
  update: (draft: SessionSideDraft) => SessionSideDraft
): SessionSidePanelState {
  if (!findSideDraft(state, draftId)) return state;
  return {
    ...state,
    drafts: state.drafts.map(draft => (draft.id === draftId ? update(draft) : draft)),
  };
}

/**
 * Shows `view`; a side chat becomes the last viewed one and its reply counts as seen. A drill-in
 * kept for that side chat shows the subagent instead, so its reply stays unread until the
 * operator goes back to the side chat.
 */
export function showSideView(
  state: SessionSidePanelState,
  view: SessionSideView,
  seenRevision?: number
): SessionSidePanelState {
  const side = view.kind === "side" ? view.id : null;
  const drillIn = state.drillIn && state.drillIn.sideId === side ? state.drillIn : null;
  return {
    ...state,
    open: true,
    view,
    lastViewedId: side ?? state.lastViewedId,
    drillIn,
    renamingId: null,
    seenReplyRevisionById:
      side !== null && seenRevision !== undefined && drillIn === null
        ? markSeen(state.seenReplyRevisionById, side, seenRevision)
        : state.seenReplyRevisionById,
  };
}

/**
 * Records the reply the operator saw. A revision lower than the recorded one replaces it: a
 * cleared conversation restarts its event sequence, so the old revision no longer names a reply.
 */
function markSeen(seen: Record<string, number>, id: string, revision: number) {
  return seen[id] === revision ? seen : { ...seen, [id]: revision };
}

/**
 * Opens a draft: an empty one is reused (a second "New side chat" never piles up blanks), else a
 * new one with `draftId`. `text` seeds a quote from the main transcript (S6): it reuses an empty
 * draft only when that draft is completely empty.
 */
export function openSideDraft(
  state: SessionSidePanelState,
  draftId: string,
  text = ""
): SessionSidePanelState {
  const reusable = state.drafts.find(isSideDraftEmpty);
  if (reusable) {
    const seeded = text ? updateDraft(state, reusable.id, d => ({ ...d, text })) : state;
    return showSideView(seeded, { kind: "draft", draftId: reusable.id });
  }
  return showSideView(
    { ...state, drafts: [...state.drafts, emptySideDraft(draftId, text)] },
    { kind: "draft", draftId }
  );
}

/** Adds a draft that an earlier window of the session left. It never takes a view in use. */
export function restoreSideDraft(
  state: SessionSidePanelState,
  draft: SessionSideDraft,
  show: boolean
): SessionSidePanelState {
  const restored = { ...state, drafts: [...state.drafts, draft] };
  return show ? showSideView(restored, { kind: "draft", draftId: draft.id }) : restored;
}

/** Edits a draft's text, agent or runtime. */
export function editSideDraft(
  state: SessionSidePanelState,
  draftId: string,
  patch: Partial<Pick<SessionSideDraft, "text" | "agentName" | "runtime">>
): SessionSidePanelState {
  return updateDraft(state, draftId, draft => {
    const changed = (Object.keys(patch) as (keyof typeof patch)[]).some(
      key => patch[key] !== draft[key]
    );
    return changed ? { ...draft, ...patch } : draft;
  });
}

export function stageSideDraftAttachment(
  state: SessionSidePanelState,
  draftId: string,
  attachment: SessionSideDraftAttachment
): SessionSidePanelState {
  return updateDraft(state, draftId, draft => ({
    ...draft,
    attachments: [
      ...draft.attachments.filter(item => item.localId !== attachment.localId),
      attachment,
    ],
  }));
}

/**
 * An upload of the draft finished: only a file still pending under `(draftId, localId)` takes the
 * result. A file the operator removed meanwhile stays removed, so a late upload never returns it.
 */
export function settleSideDraftAttachment(
  state: SessionSidePanelState,
  draftId: string,
  localId: string,
  result: Pick<SessionSideDraftAttachment, "serverId" | "state" | "error">
): SessionSidePanelState {
  const pending = findSideDraft(state, draftId)?.attachments.some(
    item => item.localId === localId && item.state === "uploading"
  );
  if (!pending) return state;
  return updateDraft(state, draftId, draft => ({
    ...draft,
    attachments: draft.attachments.map(item =>
      item.localId === localId ? { ...item, ...result } : item
    ),
  }));
}

/** Lossless discard: the draft lets go of local ids only; nothing is deleted on the daemon. */
export function releaseSideDraftAttachments(
  state: SessionSidePanelState,
  draftId: string,
  localIds: readonly string[]
): SessionSidePanelState {
  const released = new Set(localIds);
  return updateDraft(state, draftId, draft => ({
    ...draft,
    attachments: draft.attachments.filter(item => !released.has(item.localId)),
  }));
}

/** Drops a draft and moves to the next open draft or side chat, else hides the panel. */
export function discardSideDraft(
  state: SessionSidePanelState,
  draftId: string,
  openIds: readonly string[]
): SessionSidePanelState {
  const drafts = state.drafts.filter(draft => draft.id !== draftId);
  const next = { ...state, drafts };
  if (state.view?.kind !== "draft" || state.view.draftId !== draftId) return next;
  return fallbackView(next, openIds);
}

/** The newest remaining side chat, else the last draft, else a hidden panel. */
function fallbackView(state: SessionSidePanelState, openIds: readonly string[]) {
  const nextId = openIds[0];
  if (nextId)
    return { ...state, view: { kind: "side", id: nextId } as const, lastViewedId: nextId };
  const draft = state.drafts.at(-1);
  if (draft) return { ...state, view: { kind: "draft", draftId: draft.id } as const };
  return { ...state, open: false, view: null, lastViewedId: null, drillIn: null };
}

/** Sends the draft: its question and files move from the composer into the open request. */
export function requestSideDraftOpen(
  state: SessionSidePanelState,
  draftId: string,
  { key, request }: Pick<SessionSideDraftOpening, "key" | "request">
): SessionSidePanelState {
  return updateDraft(state, draftId, draft => ({
    ...draft,
    text: "",
    attachments: [],
    opening: {
      key,
      request,
      message: draft.text.trim(),
      attachments: draft.attachments,
      error: null,
    },
  }));
}

/** Retry: the same request is on its way again. Text typed since stays in the composer. */
export function retrySideDraftOpen(
  state: SessionSidePanelState,
  key: string
): SessionSidePanelState {
  return updateOpening(state, key, opening => ({ ...opening, error: null }));
}

/** The draft's side chat exists: the draft leaves and its tab becomes that side chat. */
export function settleSideDraftOpen(
  state: SessionSidePanelState,
  key: string,
  sideId: string
): SessionSidePanelState {
  const draft = findOpeningDraft(state, key);
  if (!draft) return state;
  const drafts = state.drafts.filter(item => item.id !== draft.id);
  const viewing = state.view?.kind === "draft" && state.view.draftId === draft.id;
  return viewing
    ? { ...state, drafts, view: { kind: "side", id: sideId }, lastViewedId: sideId }
    : { ...state, drafts };
}

/** An open without an answer: the question stays sent, with its error. */
export function failSideDraftOpen(
  state: SessionSidePanelState,
  key: string,
  error: string
): SessionSidePanelState {
  return updateOpening(state, key, opening => ({ ...opening, error }));
}

/**
 * Puts a sent question back in the composer: the daemon refused it, or the operator edits one that
 * failed. The question comes before any text typed since.
 */
export function returnSideDraftQuestion(
  state: SessionSidePanelState,
  key: string
): SessionSidePanelState {
  const draft = findOpeningDraft(state, key);
  const opening = draft?.opening;
  if (!draft || !opening) return state;
  return updateDraft(state, draft.id, item => ({
    ...item,
    text: [opening.message, item.text].filter(part => part.trim() !== "").join("\n\n"),
    attachments: [...opening.attachments, ...item.attachments],
    opening: null,
    // A refusal carries no error here: the daemon created nothing, so its key has no use.
    returned: opening.error === null ? null : opening.request,
  }));
}

/** The draft whose open request carries `key`. */
export function findOpeningDraft(
  state: SessionSidePanelState,
  key: string
): SessionSideDraft | undefined {
  return state.drafts.find(draft => draft.opening?.key === key);
}

function updateOpening(
  state: SessionSidePanelState,
  key: string,
  update: (opening: SessionSideDraftOpening) => SessionSideDraftOpening
): SessionSidePanelState {
  const draft = findOpeningDraft(state, key);
  if (!draft?.opening) return state;
  const opening = update(draft.opening);
  return updateDraft(state, draft.id, item => ({ ...item, opening }));
}

/**
 * A successful list (open side chats, newest first) settles the view: a pending default picks the
 * last viewed or newest one, else a new draft; a side chat closed, deleted or promoted elsewhere
 * moves to the newest remaining one, a draft, or hides the panel (US-008.EC-1). Settling never
 * shows a panel the operator hid while the list loaded.
 */
export function settleSideList(
  state: SessionSidePanelState,
  ids: readonly string[],
  newDraftId: string
): SessionSidePanelState {
  const { view, lastViewedId } = state;
  const drillIn = state.drillIn && ids.includes(state.drillIn.sideId) ? state.drillIn : null;
  const kept = { ...state, drillIn };
  if (view?.kind === "pending") {
    const id = lastViewedId && ids.includes(lastViewedId) ? lastViewedId : ids[0];
    return id
      ? { ...kept, view: { kind: "side", id }, lastViewedId: id }
      : { ...openSideDraft({ ...kept, view: null }, newDraftId), open: state.open };
  }
  if (view?.kind !== "side" || ids.includes(view.id)) return kept;
  return fallbackView(kept, ids);
}

/** The side chat on screen got a new completed reply while visible: it is read, not unread. */
export function seeSideReply(
  state: SessionSidePanelState,
  sideId: string,
  revision: number
): SessionSidePanelState {
  const seen = markSeen(state.seenReplyRevisionById, sideId, revision);
  return seen === state.seenReplyRevisionById ? state : { ...state, seenReplyRevisionById: seen };
}

/**
 * The first successful list read, empty or not: every reply already there counts as seen, so
 * nothing starts unread. It seeds once: a side chat first listed later starts at revision zero,
 * so a reply it gave while hidden stays unread until the operator sees it.
 */
export function seedSideReplies(
  state: SessionSidePanelState,
  revisions: Readonly<Record<string, number>>
): SessionSidePanelState {
  if (state.repliesSeeded) return state;
  let seen = state.seenReplyRevisionById;
  for (const [id, revision] of Object.entries(revisions)) {
    if (!(id in seen)) seen = { ...seen, [id]: revision };
  }
  return { ...state, seenReplyRevisionById: seen, repliesSeeded: true };
}

/** An agent switch replaced side chat `fromId` with `toId`: the tab follows the new session. */
export function replaceSideView(
  state: SessionSidePanelState,
  fromId: string,
  toId: string
): SessionSidePanelState {
  const viewing = state.view?.kind === "side" && state.view.id === fromId;
  return {
    ...state,
    view: viewing ? { kind: "side", id: toId } : state.view,
    lastViewedId: state.lastViewedId === fromId ? toId : state.lastViewedId,
    drillIn: state.drillIn?.sideId === fromId ? null : state.drillIn,
  };
}

/**
 * Side chat `id` left the open list here (closed, deleted or promoted): a panel on it moves to the
 * newest remaining side chat, a draft, or hides.
 */
export function leaveSideChat(
  state: SessionSidePanelState,
  id: string,
  openIds: readonly string[]
): SessionSidePanelState {
  const remaining = openIds.filter(openId => openId !== id);
  const drillIn = state.drillIn?.sideId === id ? null : state.drillIn;
  const renamingId = state.renamingId === id ? null : state.renamingId;
  const next = { ...state, drillIn, renamingId };
  if (state.view?.kind !== "side" || state.view.id !== id) return next;
  return fallbackView(next, remaining);
}
