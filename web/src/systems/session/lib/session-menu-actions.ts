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
export const SESSION_MENU_ACTIONS = {
  rename: {
    get label() {
      return m.session_list_rename_session();
    },
    icon: Pencil,
  },
  "copy-id": {
    get label() {
      return m.session_list_copy_session_id();
    },
    get batchLabel() {
      return m.session_list_copy_session_ids();
    },
    icon: Hash,
    eligible: () => true,
  },
  "copy-title": {
    get label() {
      return m.session_list_copy_title();
    },
    get batchLabel() {
      return m.session_list_copy_titles();
    },
    icon: Copy,
    eligible: () => true,
  },
  continue: {
    get label() {
      return m.session_list_continue_with_another_agent();
    },
    icon: ArrowRightLeft,
  },
  fork: {
    get label() {
      return m.session_list_fork_session();
    },
    icon: GitFork,
  },
  "same-setup": {
    get label() {
      return m.session_list_new_session_with_same_setup();
    },
    icon: MessageSquarePlus,
  },
  pin: {
    get label() {
      return m.session_list_pin_to_top();
    },
    icon: Pin,
  },
  unpin: {
    get label() {
      return m.session_list_unpin();
    },
    icon: PinOff,
  },
  labels: {
    get label() {
      return m.session_list_labels_2();
    },
    get batchLabel() {
      return m.session_list_labels_2();
    },
    icon: Tag,
    eligible: isSessionLabelOwner,
  },
  "move-to-profile": {
    get label() {
      return m.session_list_move_to_profile();
    },
    icon: UserRound,
  },
  "move-to-computer": {
    get label() {
      return m.session_list_continue_on_another_computer();
    },
    icon: MonitorUp,
  },
  "move-under": {
    get label() {
      return m.session_list_move_under();
    },
    icon: CornerDownRight,
  },
  "make-top-level": {
    get label() {
      return m.session_list_make_top_level();
    },
    icon: CornerLeftUp,
    eligible: sessionCanMakeTopLevel,
  },
  "take-over": {
    get label() {
      return m.session_list_take_over_session();
    },
    icon: CornerLeftUp,
  },
  "mark-seen": {
    get label() {
      return m.session_list_mark_as_seen();
    },
    icon: CheckCheck,
    eligible: (session: SessionPayload) => session.attention_dismissible === true,
  },
  stop: {
    get label() {
      return m.session_list_stop_session();
    },
    get batchLabel() {
      return m.session_list_stop();
    },
    icon: Square,
    eligible: (session: SessionPayload) => batchSkipReason("stop", session, getLocale()) === null,
  },
  later: {
    get label() {
      return m.session_list_move_to_later();
    },
    icon: Bookmark,
    eligible: (session: SessionPayload) => batchSkipReason("later", session, getLocale()) === null,
  },
  "back-from-later": {
    get label() {
      return m.session_list_back_from_later();
    },
    icon: Undo2,
    eligible: (session: SessionPayload) =>
      batchSkipReason("back-from-later", session, getLocale()) === null,
  },
  archive: {
    get label() {
      return m.session_list_archive_session();
    },
    get batchLabel() {
      return m.session_list_archive();
    },
    icon: Archive,
    eligible: (session: SessionPayload) =>
      batchSkipReason("archive", session, getLocale()) === null,
  },
  unarchive: {
    get label() {
      return m.session_list_unarchive_session();
    },
    get batchLabel() {
      return m.session_list_unarchive();
    },
    icon: RotateCcw,
    eligible: (session: SessionPayload) =>
      batchSkipReason("unarchive", session, getLocale()) === null,
  },
  clear: {
    get label() {
      return m.session_list_clear_conversation();
    },
    icon: Eraser,
  },
  delete: {
    get label() {
      return m.session_list_delete_session();
    },
    get batchLabel() {
      return m.session_list_delete();
    },
    icon: Trash2,
    eligible: () => true,
  },
} as const;

export type SessionMenuActionId = keyof typeof SESSION_MENU_ACTIONS;
export type SessionBatchMenuActionId = {
  [Id in SessionMenuActionId]: (typeof SESSION_MENU_ACTIONS)[Id] extends { eligible: unknown }
    ? Id
    : never;
}[SessionMenuActionId];

/** Row wording names the stop-first archive consequence for live sessions. */
export function sessionRowAction(
  id: SessionMenuActionId,
  session: SessionPayload,
  locale: Locale = getLocale()
) {
  const definition = SESSION_MENU_ACTIONS[id];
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
  const definition = SESSION_MENU_ACTIONS[id];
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
