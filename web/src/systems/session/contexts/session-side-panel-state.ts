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

/** The open request of a draft: the key makes Retry reach the same side chat (US-001.EC-5). */
export interface SessionSideDraftOpening {
  key: string;
  message: string;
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

export interface SessionSidePanelState {
  open: boolean;
  /** Kept while hidden, so the toggle or ⌘⌥S brings back the same side chat (US-007.AC-2). */
  view: SessionSideView | null;
  lastViewedId: string | null;
  drafts: SessionSideDraft[];
  drillIn: SessionSideDrillIn | null;
  /** The last completed reply the operator saw, per side chat (`last_reply_revision`). */
  seenReplyRevisionById: Record<string, number>;
  renamingId: string | null;
}

export const SESSION_SIDE_PANEL_INITIAL: SessionSidePanelState = {
  open: false,
  view: null,
  lastViewedId: null,
  drafts: [],
  drillIn: null,
  seenReplyRevisionById: {},
  renamingId: null,
};

export function emptySideDraft(id: string, text = ""): SessionSideDraft {
  return { id, text, agentName: null, runtime: null, attachments: [], opening: null };
}

/** A draft holds nothing the operator would lose by discarding it. */
export function isSideDraftEmpty(draft: SessionSideDraft): boolean {
  return draft.text.trim() === "" && draft.attachments.length === 0 && draft.opening === null;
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

/** Shows `view`; a side chat becomes the last viewed one and its reply counts as seen. */
export function showSideView(
  state: SessionSidePanelState,
  view: SessionSideView,
  seenRevision?: number
): SessionSidePanelState {
  const side = view.kind === "side" ? view.id : null;
  return {
    ...state,
    open: true,
    view,
    lastViewedId: side ?? state.lastViewedId,
    drillIn: state.drillIn && state.drillIn.sideId === side ? state.drillIn : null,
    renamingId: null,
    seenReplyRevisionById:
      side !== null && seenRevision !== undefined
        ? markSeen(state.seenReplyRevisionById, side, seenRevision)
        : state.seenReplyRevisionById,
  };
}

function markSeen(seen: Record<string, number>, id: string, revision: number) {
  return (seen[id] ?? 0) >= revision ? seen : { ...seen, [id]: revision };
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

/** Edits a draft's text, agent, runtime or staged files; a refusal note clears on edit. */
export function editSideDraft(
  state: SessionSidePanelState,
  draftId: string,
  patch: Partial<Pick<SessionSideDraft, "text" | "agentName" | "runtime">>
): SessionSidePanelState {
  return updateDraft(state, draftId, draft => ({ ...draft, ...patch }));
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

export function requestSideDraftOpen(
  state: SessionSidePanelState,
  draftId: string,
  opening: SessionSideDraftOpening
): SessionSidePanelState {
  return updateDraft(state, draftId, draft => ({ ...draft, opening }));
}

/** The draft's side chat exists: the draft leaves and its tab becomes that side chat. */
export function settleSideDraftOpen(
  state: SessionSidePanelState,
  key: string,
  sideId: string
): SessionSidePanelState {
  const draft = state.drafts.find(item => item.opening?.key === key);
  if (!draft) return state;
  const drafts = state.drafts.filter(item => item.id !== draft.id);
  const viewing = state.view?.kind === "draft" && state.view.draftId === draft.id;
  return viewing
    ? { ...state, drafts, view: { kind: "side", id: sideId }, lastViewedId: sideId }
    : { ...state, drafts };
}

/** A failed open keeps the draft with Retry; a refusal (`error: null`) puts it back to edit. */
export function failSideDraftOpen(
  state: SessionSidePanelState,
  key: string,
  error: string | null
): SessionSidePanelState {
  const draft = state.drafts.find(item => item.opening?.key === key);
  if (!draft || !draft.opening) return state;
  const opening = draft.opening;
  return updateDraft(state, draft.id, item => ({
    ...item,
    opening: error === null ? null : { ...opening, error },
  }));
}

/**
 * A successful list (open side chats, newest first) settles the view: a pending default picks the
 * last viewed or newest one, else a new draft; a side chat closed, deleted or promoted elsewhere
 * moves to the newest remaining one, a draft, or hides the panel (US-008.EC-1).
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
      : openSideDraft({ ...kept, view: null }, newDraftId);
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

/** First list read: every reply already there counts as seen, so nothing starts unread. */
export function seedSideReplies(
  state: SessionSidePanelState,
  revisions: Readonly<Record<string, number>>
): SessionSidePanelState {
  let seen = state.seenReplyRevisionById;
  for (const [id, revision] of Object.entries(revisions)) {
    if (!(id in seen)) seen = { ...seen, [id]: revision };
  }
  return seen === state.seenReplyRevisionById ? state : { ...state, seenReplyRevisionById: seen };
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
