import * as m from "@compozy/i18n/messages/composer_states";
import { createClientId } from "@/lib/client-id";

import type { SessionSideItem } from "../adapters/session-side-api";
import type { SessionPayload } from "../types";

/**
 * Side chat read models (`_spec.md` side chat v2, `_uiux.md` S1–S9). A side chat is a hidden user
 * session with lineage kind `side`, listed only under its source session.
 */

/** Product copy for the side chat surfaces; `COPY.md` §Side Chat Terms owns these words. */
export const SIDE_CHAT_COPY = {
  get toggle() {
    return m.composer_states_side_toggle();
  },
  get newSideChat() {
    return m.composer_states_new_side_chat();
  },
  get closeSideChat() {
    return m.composer_states_side_close_side_chat();
  },
  get closedSideChats() {
    return m.composer_states_side_closed_side_chats();
  },
  get noClosedSideChats() {
    return m.composer_states_side_no_closed_side_chats();
  },
  get hide() {
    return m.composer_states_side_hide();
  },
  get untitled() {
    return m.composer_states_side_untitled();
  },
  get draft() {
    return m.composer_states_draft();
  },
  get discardDraft() {
    return m.composer_states_side_discard_draft();
  },
  get switcherLabel() {
    return m.composer_states_side_switcher_label();
  },
  get switcherFilter() {
    return m.composer_states_side_switcher_filter();
  },
  get switcherEmpty() {
    return m.composer_states_side_switcher_empty();
  },
  get noOpenSideChats() {
    return m.composer_states_side_no_open_side_chats();
  },
  get askAboutSelection() {
    return m.composer_states_side_ask_about_selection();
  },
  get draftHint() {
    return m.composer_states_side_draft_hint();
  },
  get draftKeptHint() {
    return m.composer_states_side_draft_kept_hint();
  },
  get rename() {
    return m.composer_states_side_rename();
  },
  get renameLabel() {
    return m.composer_states_side_rename_label();
  },
  get renameInvalid() {
    return m.composer_states_side_rename_invalid();
  },
  get renameFailed() {
    return m.composer_states_side_rename_failed();
  },
  get stop() {
    return m.composer_states_stop();
  },
  get stopFailed() {
    return m.composer_states_side_stop_failed();
  },
  get promote() {
    return m.composer_states_side_promote();
  },
  get promoted() {
    return m.composer_states_side_promoted();
  },
  get promoteFailed() {
    return m.composer_states_side_promote_failed();
  },
  get openSession() {
    return m.composer_states_open_session();
  },
  get close() {
    return m.composer_states_side_close();
  },
  get reopen() {
    return m.composer_states_side_reopen();
  },
  get reopenFailed() {
    return m.composer_states_side_reopen_failed();
  },
  get delete() {
    return m.composer_states_delete();
  },
  get deleteConfirm() {
    return m.composer_states_side_delete_confirm();
  },
  get deleteConfirmAgain() {
    return m.composer_states_side_delete_confirm_again();
  },
  get deleteFailed() {
    return m.composer_states_side_delete_failed();
  },
  get deleteGone() {
    return m.composer_states_side_delete_gone();
  },
  get deleteChanged() {
    return m.composer_states_side_delete_changed();
  },
  get deleteRereadFailed() {
    return m.composer_states_side_delete_reread_failed();
  },
  get deleteCleanupFailed() {
    return m.composer_states_side_delete_cleanup_failed();
  },
  get deleteRestoreFailed() {
    return m.composer_states_side_delete_restore_failed();
  },
  get deleteUndo() {
    return m.composer_states_side_delete_undo();
  },
  get deleteUndoHint() {
    return m.composer_states_side_delete_undo_hint();
  },
  get deleteSubagentHint() {
    return m.composer_states_side_delete_subagent_hint();
  },
  get questionLabel() {
    return m.composer_states_side_question_label();
  },
  get replyLabel() {
    return m.composer_states_side_reply_label();
  },
  get questionPlaceholder() {
    return m.composer_states_side_question_placeholder();
  },
  get send() {
    return m.composer_states_side_send();
  },
  get attach() {
    return m.composer_states_side_attach();
  },
  get opening() {
    return m.composer_states_side_opening();
  },
  get openFailed() {
    return m.composer_states_side_open_failed();
  },
  get retry() {
    return m.composer_states_side_retry();
  },
  get closeConfirmTitle() {
    return m.composer_states_side_close_confirm_title();
  },
  get closeConfirmBody() {
    return m.composer_states_side_close_confirm_body();
  },
  get closeConfirm() {
    return m.composer_states_side_close_confirm();
  },
  get closeFailed() {
    return m.composer_states_side_close_failed();
  },
  get stoppedNote() {
    return m.composer_states_side_stopped_note();
  },
  get deleteLine() {
    return m.composer_states_side_delete_line();
  },
  get listFailed() {
    return m.composer_states_side_list_failed();
  },
  get nested() {
    return m.composer_states_side_nested();
  },
  get unsupported() {
    return m.composer_states_side_unsupported();
  },
  get askInSideChat() {
    return m.composer_states_side_ask_in_side_chat();
  },
  get sendToMain() {
    return m.composer_states_side_send_to_main();
  },
  get addedToMain() {
    return m.composer_states_side_added_to_main();
  },
  get backTo() {
    return m.composer_states_side_back_to();
  },
  get stopSubagent() {
    return m.composer_states_side_stop_subagent();
  },
  get openSubagent() {
    return m.composer_states_side_open_subagent();
  },
  get readOnly() {
    return m.composer_states_side_read_only();
  },
  get readOnlyHint() {
    return m.composer_states_side_read_only_hint();
  },
} as const;

/** The head toggle of the side chats panel, as `SessionPanelToggle` props. */
export const SIDE_CHAT_PANEL_TOGGLE = {
  icon: "messages-square",
  get name() {
    return SIDE_CHAT_COPY.toggle;
  },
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
