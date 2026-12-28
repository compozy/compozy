import { canMarkSeen } from "./session-seen";
import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import {
  Archive,
  ArrowRightLeft,
  Bookmark,
  CheckCheck,
  Copy,
  CornerLeftUp,
  CornerDownRight,
  Eraser,
  GitFork,
  Hash,
  MessageSquarePlus,
  MonitorUp,
  Pencil,
  Pin,
  PinOff,
  RotateCcw,
  Square,
  Tag,
  Trash2,
  Undo2,
  UserRound,
} from "@compozy/ui/icons";
import type { SessionPayload } from "@/systems/session/types";
import { batchSkipReason } from "@/systems/session/lib/session-batch-eligibility";
import { isSessionLabelOwner } from "@/systems/session/lib/session-labels-model";
import { sessionCanMakeTopLevel } from "@/systems/session/lib/session-reparent";

/** Labels, icons and batch eligibility have one owner for row and selection menus. */
export const sessionMenuActions = (locale: Locale) =>
  ({
    rename: {
      get label() {
        return m.session_list_rename_session({}, { locale });
      },
      icon: Pencil,
    },
    "copy-id": {
      get label() {
        return m.session_list_copy_session_id({}, { locale });
      },
      get batchLabel() {
        return m.session_list_copy_session_ids({}, { locale });
      },
      icon: Hash,
      eligible: () => true,
    },
    "copy-title": {
      get label() {
        return m.session_list_copy_title({}, { locale });
      },
      get batchLabel() {
        return m.session_list_copy_titles({}, { locale });
      },
      icon: Copy,
      eligible: () => true,
    },
    continue: {
      get label() {
        return m.session_list_continue_with_another_agent({}, { locale });
      },
      icon: ArrowRightLeft,
    },
    fork: {
      get label() {
        return m.session_list_fork_session({}, { locale });
      },
      icon: GitFork,
    },
    "same-setup": {
      get label() {
        return m.session_list_new_session_with_same_setup({}, { locale });
      },
      icon: MessageSquarePlus,
    },
    pin: {
      get label() {
        return m.session_list_pin_to_top({}, { locale });
      },
      icon: Pin,
    },
    unpin: {
      get label() {
        return m.session_list_unpin({}, { locale });
      },
      icon: PinOff,
    },
    labels: {
      get label() {
        return m.session_list_labels_2({}, { locale });
      },
      get batchLabel() {
        return m.session_list_labels_2({}, { locale });
      },
      icon: Tag,
      eligible: isSessionLabelOwner,
    },
    "move-to-profile": {
      get label() {
        return m.session_list_move_to_profile({}, { locale });
      },
      icon: UserRound,
    },
    "move-to-computer": {
      get label() {
        return m.session_list_continue_on_another_computer({}, { locale });
      },
      icon: MonitorUp,
    },
    "move-under": {
      get label() {
        return m.session_list_move_under({}, { locale });
      },
      icon: CornerDownRight,
    },
    "make-top-level": {
      get label() {
        return m.session_list_make_top_level({}, { locale });
      },
      icon: CornerLeftUp,
      eligible: sessionCanMakeTopLevel,
    },
    "take-over": {
      get label() {
        return m.session_list_take_over_session({}, { locale });
      },
      icon: CornerLeftUp,
    },
    "mark-seen": {
      get label() {
        return m.session_list_mark_as_seen({}, { locale });
      },
      icon: CheckCheck,
      eligible: (session: SessionPayload) => canMarkSeen(session),
    },
    stop: {
      get label() {
        return m.session_list_stop_session({}, { locale });
      },
      get batchLabel() {
        return m.session_list_stop({}, { locale });
      },
      icon: Square,
      eligible: (session: SessionPayload) => batchSkipReason("stop", session, locale) === null,
    },
    later: {
      get label() {
        return m.session_list_move_to_later({}, { locale });
      },
      icon: Bookmark,
      eligible: (session: SessionPayload) => batchSkipReason("later", session, locale) === null,
    },
    "back-from-later": {
      get label() {
        return m.session_list_back_from_later({}, { locale });
      },
      icon: Undo2,
      eligible: (session: SessionPayload) =>
        batchSkipReason("back-from-later", session, locale) === null,
    },
    archive: {
      get label() {
        return m.session_list_archive_session({}, { locale });
      },
      get batchLabel() {
        return m.session_list_archive({}, { locale });
      },
      icon: Archive,
      eligible: (session: SessionPayload) => batchSkipReason("archive", session, locale) === null,
    },
    unarchive: {
      get label() {
        return m.session_list_unarchive_session({}, { locale });
      },
      get batchLabel() {
        return m.session_list_unarchive({}, { locale });
      },
      icon: RotateCcw,
      eligible: (session: SessionPayload) => batchSkipReason("unarchive", session, locale) === null,
    },
    clear: {
      get label() {
        return m.session_list_clear_conversation({}, { locale });
      },
      icon: Eraser,
    },
    delete: {
      get label() {
        return m.session_list_delete_session({}, { locale });
      },
      get batchLabel() {
        return m.session_list_delete({}, { locale });
      },
      icon: Trash2,
      eligible: () => true,
    },
  }) as const;

// The static design drafts use English labels.
export const SESSION_MENU_ACTIONS = sessionMenuActions("en");

export type SessionMenuActionId = keyof ReturnType<typeof sessionMenuActions>;
export type SessionBatchMenuActionId = {
  [Id in SessionMenuActionId]: ReturnType<typeof sessionMenuActions>[Id] extends {
    eligible: unknown;
  }
    ? Id
    : never;
}[SessionMenuActionId];

/** Row wording names the stop-first archive consequence for live sessions. */
export function sessionRowAction(id: SessionMenuActionId, session: SessionPayload, locale: Locale) {
  const definition = sessionMenuActions(locale)[id];
  return {
    id,
    label:
      id === "archive" && session.state !== "stopped"
        ? m.session_list_stop_and_archive_session({}, { locale })
        : definition.label,
    icon: definition.icon,
  };
}

/** Selection wording and eligibility come from the same definitions as row actions. */
export function sessionBatchAction(
  id: SessionBatchMenuActionId,
  liveArchive = false,
  locale: Locale = getLocale()
) {
  const definition = sessionMenuActions(locale)[id];
  return {
    id,
    label:
      id === "archive" && liveArchive
        ? m.session_list_stop_and_archive({}, { locale })
        : "batchLabel" in definition
          ? definition.batchLabel
          : definition.label,
    icon: definition.icon,
    eligible: definition.eligible,
  };
}
