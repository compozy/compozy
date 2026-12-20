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
const createSideChatCopy = (readLocale: () => Locale) =>
  ({
    get toggle() {
      return m.composer_states_side_toggle({}, { locale: readLocale() });
    },
    get newSideChat() {
      return m.composer_states_new_side_chat({}, { locale: readLocale() });
    },
    get closeSideChat() {
      return m.composer_states_side_close_side_chat({}, { locale: readLocale() });
    },
    get closedSideChats() {
      return m.composer_states_side_closed_side_chats({}, { locale: readLocale() });
    },
    get noClosedSideChats() {
      return m.composer_states_side_no_closed_side_chats({}, { locale: readLocale() });
    },
    get hide() {
      return m.composer_states_side_hide({}, { locale: readLocale() });
    },
    get untitled() {
      return m.composer_states_side_untitled({}, { locale: readLocale() });
    },
    get draft() {
      return m.composer_states_draft({}, { locale: readLocale() });
    },
    get discardDraft() {
      return m.composer_states_side_discard_draft({}, { locale: readLocale() });
    },
    get switcherLabel() {
      return m.composer_states_side_switcher_label({}, { locale: readLocale() });
    },
    get switcherFilter() {
      return m.composer_states_side_switcher_filter({}, { locale: readLocale() });
    },
    get switcherEmpty() {
      return m.composer_states_side_switcher_empty({}, { locale: readLocale() });
    },
    get noOpenSideChats() {
      return m.composer_states_side_no_open_side_chats({}, { locale: readLocale() });
    },
    get askAboutSelection() {
      return m.composer_states_side_ask_about_selection({}, { locale: readLocale() });
    },
    get draftHint() {
      return m.composer_states_side_draft_hint({}, { locale: readLocale() });
    },
    get draftKeptHint() {
      return m.composer_states_side_draft_kept_hint({}, { locale: readLocale() });
    },
    get rename() {
      return m.composer_states_side_rename({}, { locale: readLocale() });
    },
    get renameLabel() {
      return m.composer_states_side_rename_label({}, { locale: readLocale() });
    },
    get renameInvalid() {
      return m.composer_states_side_rename_invalid({}, { locale: readLocale() });
    },
    get renameFailed() {
      return m.composer_states_side_rename_failed({}, { locale: readLocale() });
    },
    get stop() {
      return m.composer_states_stop({}, { locale: readLocale() });
    },
    get stopFailed() {
      return m.composer_states_side_stop_failed({}, { locale: readLocale() });
    },
    get promote() {
      return m.composer_states_side_promote({}, { locale: readLocale() });
    },
    get promoted() {
      return m.composer_states_side_promoted({}, { locale: readLocale() });
    },
    get promoteFailed() {
      return m.composer_states_side_promote_failed({}, { locale: readLocale() });
    },
    get openSession() {
      return m.composer_states_open_session({}, { locale: readLocale() });
    },
    get close() {
      return m.composer_states_side_close({}, { locale: readLocale() });
    },
    get reopen() {
      return m.composer_states_side_reopen({}, { locale: readLocale() });
    },
    get reopenFailed() {
      return m.composer_states_side_reopen_failed({}, { locale: readLocale() });
    },
    get delete() {
      return m.composer_states_delete({}, { locale: readLocale() });
    },
    get deleteConfirm() {
      return m.composer_states_side_delete_confirm({}, { locale: readLocale() });
    },
    get deleteConfirmAgain() {
      return m.composer_states_side_delete_confirm_again({}, { locale: readLocale() });
    },
    get deleteFailed() {
      return m.composer_states_side_delete_failed({}, { locale: readLocale() });
    },
    get deleteGone() {
      return m.composer_states_side_delete_gone({}, { locale: readLocale() });
    },
    get deleteChanged() {
      return m.composer_states_side_delete_changed({}, { locale: readLocale() });
    },
    get deleteRereadFailed() {
      return m.composer_states_side_delete_reread_failed({}, { locale: readLocale() });
    },
    get deleteCleanupFailed() {
      return m.composer_states_side_delete_cleanup_failed({}, { locale: readLocale() });
    },
    get deleteRestoreFailed() {
      return m.composer_states_side_delete_restore_failed({}, { locale: readLocale() });
    },
    get deleteUndo() {
      return m.composer_states_side_delete_undo({}, { locale: readLocale() });
    },
    get deleteUndoHint() {
      return m.composer_states_side_delete_undo_hint({}, { locale: readLocale() });
    },
    get deleteSubagentHint() {
      return m.composer_states_side_delete_subagent_hint({}, { locale: readLocale() });
    },
    get questionLabel() {
      return m.composer_states_side_question_label({}, { locale: readLocale() });
    },
    get replyLabel() {
      return m.composer_states_side_reply_label({}, { locale: readLocale() });
    },
    get questionPlaceholder() {
      return m.composer_states_side_question_placeholder({}, { locale: readLocale() });
    },
    get send() {
      return m.composer_states_side_send({}, { locale: readLocale() });
    },
    get attach() {
      return m.composer_states_side_attach({}, { locale: readLocale() });
    },
    get opening() {
      return m.composer_states_side_opening({}, { locale: readLocale() });
    },
    get openFailed() {
      return m.composer_states_side_open_failed({}, { locale: readLocale() });
    },
    get retry() {
      return m.composer_states_side_retry({}, { locale: readLocale() });
    },
    get closeConfirmTitle() {
      return m.composer_states_side_close_confirm_title({}, { locale: readLocale() });
    },
    get closeConfirmBody() {
      return m.composer_states_side_close_confirm_body({}, { locale: readLocale() });
    },
    get closeConfirm() {
      return m.composer_states_side_close_confirm({}, { locale: readLocale() });
    },
    get closeFailed() {
      return m.composer_states_side_close_failed({}, { locale: readLocale() });
    },
    get stoppedNote() {
      return m.composer_states_side_stopped_note({}, { locale: readLocale() });
    },
    get deleteLine() {
      return m.composer_states_side_delete_line({}, { locale: readLocale() });
    },
    get listFailed() {
      return m.composer_states_side_list_failed({}, { locale: readLocale() });
    },
    get nested() {
      return m.composer_states_side_nested({}, { locale: readLocale() });
    },
    get unsupported() {
      return m.composer_states_side_unsupported({}, { locale: readLocale() });
    },
    get askInSideChat() {
      return m.composer_states_side_ask_in_side_chat({}, { locale: readLocale() });
    },
    get sendToMain() {
      return m.composer_states_side_send_to_main({}, { locale: readLocale() });
    },
    get addedToMain() {
      return m.composer_states_side_added_to_main({}, { locale: readLocale() });
    },
    get backTo() {
      return m.composer_states_side_back_to({}, { locale: readLocale() });
    },
    get stopSubagent() {
      return m.composer_states_side_stop_subagent({}, { locale: readLocale() });
    },
    get openSubagent() {
      return m.composer_states_side_open_subagent({}, { locale: readLocale() });
    },
    get readOnly() {
      return m.composer_states_side_read_only({}, { locale: readLocale() });
    },
    get readOnlyHint() {
      return m.composer_states_side_read_only_hint({}, { locale: readLocale() });
    },
  }) as const;

export function sideChatCopy(locale: Locale) {
  return createSideChatCopy(() => locale);
}

/** The head toggle of the side chats panel, as SessionPanelToggle props. */
function panelToggle(copy: ReturnType<typeof sideChatCopy>) {
  return {
    icon: "messages-square",
    get name() {
      return copy.toggle;
    },
    testId: "session-side-toggle",
  } as const;
}

export function sideChatPanelToggle(locale: Locale) {
  return panelToggle(sideChatCopy(locale));
}

// The window shell and design drafts read these properties on demand.
export const SIDE_CHAT_COPY = createSideChatCopy(getLocale);
export const SIDE_CHAT_PANEL_TOGGLE = panelToggle(SIDE_CHAT_COPY);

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
