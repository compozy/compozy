import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/composer_states";
import { createClientId } from "@/lib/client-id";

import type { SessionSideItem } from "../adapters/session-side-api";
import type { SessionPayload } from "../types";

/**
 * Side chat read models (`_spec.md` side chat v2, `_uiux.md` S1–S9). A side chat is a hidden user
 * session with lineage kind `side`, listed only under its source session.
 */

/** Product copy for the side chat surfaces; `COPY.md` §Side Chat Terms owns these words. */
export const sideChatCopy = (locale: Locale) =>
  ({
    get toggle() {
      return m.composer_states_side_toggle({}, { locale });
    },
    get newSideChat() {
      return m.composer_states_new_side_chat({}, { locale });
    },
    get closeSideChat() {
      return m.composer_states_side_close_side_chat({}, { locale });
    },
    get closedSideChats() {
      return m.composer_states_side_closed_side_chats({}, { locale });
    },
    get noClosedSideChats() {
      return m.composer_states_side_no_closed_side_chats({}, { locale });
    },
    get hide() {
      return m.composer_states_side_hide({}, { locale });
    },
    get untitled() {
      return m.composer_states_side_untitled({}, { locale });
    },
    get draft() {
      return m.composer_states_draft({}, { locale });
    },
    get discardDraft() {
      return m.composer_states_side_discard_draft({}, { locale });
    },
    get switcherLabel() {
      return m.composer_states_side_switcher_label({}, { locale });
    },
    get switcherFilter() {
      return m.composer_states_side_switcher_filter({}, { locale });
    },
    get switcherEmpty() {
      return m.composer_states_side_switcher_empty({}, { locale });
    },
    get noOpenSideChats() {
      return m.composer_states_side_no_open_side_chats({}, { locale });
    },
    get askAboutSelection() {
      return m.composer_states_side_ask_about_selection({}, { locale });
    },
    get draftHint() {
      return m.composer_states_side_draft_hint({}, { locale });
    },
    get draftKeptHint() {
      return m.composer_states_side_draft_kept_hint({}, { locale });
    },
    get rename() {
      return m.composer_states_side_rename({}, { locale });
    },
    get renameLabel() {
      return m.composer_states_side_rename_label({}, { locale });
    },
    get renameInvalid() {
      return m.composer_states_side_rename_invalid({}, { locale });
    },
    get renameFailed() {
      return m.composer_states_side_rename_failed({}, { locale });
    },
    get stop() {
      return m.composer_states_stop({}, { locale });
    },
    get stopFailed() {
      return m.composer_states_side_stop_failed({}, { locale });
    },
    get promote() {
      return m.composer_states_side_promote({}, { locale });
    },
    get promoted() {
      return m.composer_states_side_promoted({}, { locale });
    },
    get promoteFailed() {
      return m.composer_states_side_promote_failed({}, { locale });
    },
    get openSession() {
      return m.composer_states_open_session({}, { locale });
    },
    get close() {
      return m.composer_states_side_close({}, { locale });
    },
    get reopen() {
      return m.composer_states_side_reopen({}, { locale });
    },
    get reopenFailed() {
      return m.composer_states_side_reopen_failed({}, { locale });
    },
    get delete() {
      return m.composer_states_delete({}, { locale });
    },
    get deleteConfirm() {
      return m.composer_states_side_delete_confirm({}, { locale });
    },
    get deleteConfirmAgain() {
      return m.composer_states_side_delete_confirm_again({}, { locale });
    },
    get deleteFailed() {
      return m.composer_states_side_delete_failed({}, { locale });
    },
    get deleteGone() {
      return m.composer_states_side_delete_gone({}, { locale });
    },
    get deleteChanged() {
      return m.composer_states_side_delete_changed({}, { locale });
    },
    get deleteRereadFailed() {
      return m.composer_states_side_delete_reread_failed({}, { locale });
    },
    get deleteCleanupFailed() {
      return m.composer_states_side_delete_cleanup_failed({}, { locale });
    },
    get deleteRestoreFailed() {
      return m.composer_states_side_delete_restore_failed({}, { locale });
    },
    get deleteUndo() {
      return m.composer_states_side_delete_undo({}, { locale });
    },
    get deleteUndoHint() {
      return m.composer_states_side_delete_undo_hint({}, { locale });
    },
    get deleteSubagentHint() {
      return m.composer_states_side_delete_subagent_hint({}, { locale });
    },
    get questionLabel() {
      return m.composer_states_side_question_label({}, { locale });
    },
    get replyLabel() {
      return m.composer_states_side_reply_label({}, { locale });
    },
    get questionPlaceholder() {
      return m.composer_states_side_question_placeholder({}, { locale });
    },
    get send() {
      return m.composer_states_side_send({}, { locale });
    },
    get attach() {
      return m.composer_states_side_attach({}, { locale });
    },
    get opening() {
      return m.composer_states_side_opening({}, { locale });
    },
    get openFailed() {
      return m.composer_states_side_open_failed({}, { locale });
    },
    get retry() {
      return m.composer_states_side_retry({}, { locale });
    },
    get closeConfirmTitle() {
      return m.composer_states_side_close_confirm_title({}, { locale });
    },
    get closeConfirmBody() {
      return m.composer_states_side_close_confirm_body({}, { locale });
    },
    get closeConfirm() {
      return m.composer_states_side_close_confirm({}, { locale });
    },
    get closeFailed() {
      return m.composer_states_side_close_failed({}, { locale });
    },
    get stoppedNote() {
      return m.composer_states_side_stopped_note({}, { locale });
    },
    get deleteLine() {
      return m.composer_states_side_delete_line({}, { locale });
    },
    get listFailed() {
      return m.composer_states_side_list_failed({}, { locale });
    },
    get nested() {
      return m.composer_states_side_nested({}, { locale });
    },
    get unsupported() {
      return m.composer_states_side_unsupported({}, { locale });
    },
    get askInSideChat() {
      return m.composer_states_side_ask_in_side_chat({}, { locale });
    },
    get sendToMain() {
      return m.composer_states_side_send_to_main({}, { locale });
    },
    get addedToMain() {
      return m.composer_states_side_added_to_main({}, { locale });
    },
    get backTo() {
      return m.composer_states_side_back_to({}, { locale });
    },
    get stopSubagent() {
      return m.composer_states_side_stop_subagent({}, { locale });
    },
    get openSubagent() {
      return m.composer_states_side_open_subagent({}, { locale });
    },
    get readOnly() {
      return m.composer_states_side_read_only({}, { locale });
    },
    get readOnlyHint() {
      return m.composer_states_side_read_only_hint({}, { locale });
    },
  }) as const;

/** The head toggle of the side chats panel, as SessionPanelToggle props. */
export function sideChatPanelToggle(locale: Locale) {
  return {
    icon: "messages-square",
    name: sideChatCopy(locale).toggle,
    testId: "session-side-toggle",
  } as const;
}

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
function sideChatHostRefusalKey(session: Pick<SessionPayload, "lineage" | "type">) {
  if (isSideChatSession(session)) return "nested";
  if ((session.type ?? "user") !== "user" || session.lineage?.kind === "spawn") {
    return "unsupported";
  }
  return null;
}

export function sideChatHostRefusal(
  session: Pick<SessionPayload, "lineage" | "type">,
  locale: Locale = getLocale()
): string | null {
  const key = sideChatHostRefusalKey(session);
  return key === null ? null : sideChatCopy(locale)[key];
}

export function canHostSideChats(session: Pick<SessionPayload, "lineage" | "type">): boolean {
  return sideChatHostRefusalKey(session) === null;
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

export function sideChatTitle(
  side: Pick<SessionSideItem, "name">,
  locale: Locale = getLocale()
): string {
  return side.name.trim() || sideChatCopy(locale).untitled;
}

/** A valid rename title, or the reason it is refused. */
export function sideChatTitleError(title: string, locale: Locale = getLocale()): string | null {
  const trimmed = title.trim();
  return trimmed.length === 0 || trimmed.length > SIDE_CHAT_TITLE_MAX
    ? sideChatCopy(locale).renameInvalid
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
export function sideDraftTitle(text: string, locale: Locale = getLocale()): string {
  return text.replace(/^>\s*/gm, "").trim() || sideChatCopy(locale).newSideChat;
}

/**
 * A main transcript selection as the first lines of a side chat question: a Markdown blockquote,
 * cut at `SIDE_CHAT_QUOTE_MAX` characters, followed by an empty line for the question.
 */
export function sideChatQuote(selection: string): string {
  const trimmed = selection.trim();
  const cut =
    trimmed.length > SIDE_CHAT_QUOTE_MAX ? `${trimmed.slice(0, SIDE_CHAT_QUOTE_MAX)}…` : trimmed;
  return `${markdownQuote(cut)}\n\n`;
}

/** Marks each line of `text` as a Markdown quote. */
export function markdownQuote(text: string): string {
  return text
    .split("\n")
    .map(line => (line.trim() === "" ? ">" : `> ${line}`))
    .join("\n");
}

/** What keeps the operator's next word out of the end of an added text. */
function draftTail(addition: string): string {
  // With the caret right after `@path` or `/path`, the composer would open its picker.
  if (/(^|\s)[@/]\S+$/u.test(addition)) return " ";
  // Text on the line of a closing fence would leave the block open.
  return /(^|\n)`{3,}$/u.test(addition) ? "\n" : "";
}

/** Appends `addition` to a draft with one empty line between them (Send to main, S7). */
export function appendToComposerDraft(draft: string, addition: string): string {
  const trimmed = addition.trim();
  const next = `${trimmed}${draftTail(trimmed)}`;
  if (draft.trim() === "") return next;
  return `${draft.trimEnd()}\n\n${next}`;
}
