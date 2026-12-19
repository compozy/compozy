import { createClientId } from "@/lib/client-id";

import type { SessionSideItem } from "../adapters/session-side-api";
import type { SessionPayload } from "../types";

/**
 * Side chat read models (`_spec.md` side chat v2, `_uiux.md` S1–S9). A side chat is a hidden user
 * session with lineage kind `side`, listed only under its source session.
 */

/** Product copy for the side chat surfaces; `COPY.md` §Side Chat Terms owns these words. */
export const SIDE_CHAT_COPY = {
  toggle: "Side chats",
  newSideChat: "New side chat",
  closeSideChat: "Close side chat",
  closedSideChats: "Closed side chats",
  noClosedSideChats: "No closed side chats yet.",
  hide: "Hide side chats",
  untitled: "Side chat",
  draft: "Draft",
  discardDraft: "Discard draft",
  switcherLabel: "Open side chats",
  switcherFilter: "Filter by title or agent…",
  switcherEmpty: "No matching side chats.",
  noOpenSideChats: "No open side chats",
  askAboutSelection: "Ask about your selection",
  draftHint: "Only this side chat receives your question. Choose an agent and model below.",
  draftKeptHint: "Your draft, files and agent selection stay in this side chat.",
  rename: "Rename",
  renameLabel: "Rename side chat",
  renameInvalid: "Use 1 to 64 characters.",
  renameFailed: "Couldn't rename the side chat.",
  stop: "Stop",
  stopFailed: "Couldn't stop the side chat.",
  promote: "Promote to session",
  promoted: "Promoted to session",
  promoteFailed: "Couldn't promote the side chat.",
  openSession: "Open session",
  close: "Close",
  reopen: "Reopen",
  reopenFailed: "Couldn't reopen the side chat.",
  delete: "Delete",
  deleteConfirm: "Delete side chat",
  deleteConfirmAgain: "Confirm delete",
  deleteFailed: "Couldn't delete the side chat.",
  deleteGone: "This side chat was already promoted or is not a side chat.",
  deleteChanged: "This side chat changed. Check the details and confirm again.",
  deleteRereadFailed: "Couldn't load the side chat's changes. Close this and try again.",
  deleteCleanupFailed: "The side chat was deleted, but some cleanup failed.",
  deleteRestoreFailed:
    "Some files could not be restored. The side chat was not deleted. Check the files before you try again.",
  deleteUndo: "You can’t undo this action.",
  deleteUndoHint: "Your main session and other side chats stay unchanged.",
  deleteSubagentHint:
    "This includes archived subagents and those from earlier agents in this side chat. Active subagents stop first.",
  questionLabel: "Side chat question",
  replyLabel: "Side chat reply",
  questionPlaceholder: "Ask a side question. The session keeps working.",
  send: "Ask",
  attach: "Attach files",
  opening: "Opening the side chat…",
  openFailed: "Couldn't open the side chat.",
  retry: "Retry",
  closeConfirmTitle: "Stop this side chat and close it?",
  closeConfirmBody: "It's still answering. Closing stops it and removes it from the side chats.",
  closeConfirm: "Stop and close",
  closeFailed: "Couldn't close the side chat.",
  stoppedNote: "This side chat stopped. Sending a message resumes it.",
  deleteLine: "Also deletes its side chats.",
  listFailed: "Couldn't load side chats.",
  nested: "Side chats can't open side chats.",
  unsupported: "Side chats are available on your own sessions.",
  askInSideChat: "Ask in side chat",
  sendToMain: "Send to main",
  addedToMain: "Added to main composer",
  backTo: "Back to",
  stopSubagent: "Stop subagent",
  openSubagent: "Open subagent as session",
  readOnly: "Read-only",
  readOnlyHint:
    "You can follow this subagent’s activity here. The agent that started it controls the work.",
} as const;

/** The head toggle of the side chats panel, as `SessionPanelToggle` props. */
export const SIDE_CHAT_PANEL_TOGGLE = {
  icon: "messages-square",
  name: SIDE_CHAT_COPY.toggle,
  testId: "session-side-toggle",
} as const;

/** A side chat title is 1 to 64 characters (`_uiux.md` S1 inline rename). */
export const SIDE_CHAT_TITLE_MAX = 64;

/** A quoted selection longer than this is cut with `…` (`_uiux.md` S6). */
export const SIDE_CHAT_QUOTE_MAX = 2_000;

/** A side chat is a session whose lineage kind is `side`. */
export function isSideChatSession(session: Pick<SessionPayload, "lineage">): boolean {
  return session.lineage?.kind === "side";
}

/**
 * Why a session can't hold side chats, or null when it can (Business Rule 2). Mirrors the daemon's
 * `/side` availability (`internal/session/side_ingress.go`): a side chat can't nest one, and only
 * a user session that no agent spawned can hold them.
 */
export function sideChatHostRefusal(
  session: Pick<SessionPayload, "lineage" | "type">
): string | null {
  if (isSideChatSession(session)) return SIDE_CHAT_COPY.nested;
  if ((session.type ?? "user") !== "user" || session.lineage?.kind === "spawn") {
    return SIDE_CHAT_COPY.unsupported;
  }
  return null;
}

export function canHostSideChats(session: Pick<SessionPayload, "lineage" | "type">): boolean {
  return sideChatHostRefusal(session) === null;
}

/**
 * A composer submission whose leading token is `/side` or its `/btw` alias: `message` is the
 * question, empty for a bare command (which opens a new, empty side chat unless files go with it).
 */
export function parseSideCommand(text: string): { message: string } | null {
  const match = /^\/(?:side|btw)(?:\s+([\s\S]*))?$/.exec(text.trim());
  if (!match) return null;
  return { message: (match[1] ?? "").trim() };
}

export function sideChatTitle(side: Pick<SessionSideItem, "name">): string {
  return side.name.trim() || SIDE_CHAT_COPY.untitled;
}

/** A valid rename title, or the reason it is refused. */
export function sideChatTitleError(title: string): string | null {
  const trimmed = title.trim();
  return trimmed.length === 0 || trimmed.length > SIDE_CHAT_TITLE_MAX
    ? SIDE_CHAT_COPY.renameInvalid
    : null;
}

/** The daemon list is ordered newest first; closed side chats never show in the switcher. */
export function openSideChats(sides: readonly SessionSideItem[]): SessionSideItem[] {
  return sides.filter(side => side.archived_at === null);
}

/** Closed side chats only, newest first (the Closed popover). */
export function closedSideChats(sides: readonly SessionSideItem[]): SessionSideItem[] {
  return sides.filter(side => side.archived_at !== null);
}

/** After closing `closedId`, the panel moves to the next most recent side chat or hides (US-008.EC-1). */
export function nextSideChatId(sides: readonly SessionSideItem[], closedId: string): string | null {
  return openSideChats(sides).find(side => side.id !== closedId)?.id ?? null;
}

/** A local draft id: never a session id, so a draft and a side chat never collide. */
export function newSideDraftId(): string {
  return `draft-${createClientId()}`;
}

/** The switcher title of a draft: its question without quote marks, else "New side chat". */
export function sideDraftTitle(text: string): string {
  return text.replace(/^>\s*/gm, "").trim() || SIDE_CHAT_COPY.newSideChat;
}

/**
 * A main transcript selection as the first lines of a side chat question: a Markdown blockquote,
 * cut at `SIDE_CHAT_QUOTE_MAX` characters, followed by an empty line for the question.
 */
export function sideChatQuote(selection: string): string {
  const trimmed = selection.trim();
  const cut =
    trimmed.length > SIDE_CHAT_QUOTE_MAX ? `${trimmed.slice(0, SIDE_CHAT_QUOTE_MAX)}…` : trimmed;
  const quoted = cut
    .split("\n")
    .map(line => (line.trim() === "" ? ">" : `> ${line}`))
    .join("\n");
  return `${quoted}\n\n`;
}

/** Appends `addition` to a draft with one empty line between them (Send to main, S7). */
export function appendToComposerDraft(draft: string, addition: string): string {
  const next = addition.trim();
  if (draft.trim() === "") return next;
  return `${draft.trimEnd()}\n\n${next}`;
}
