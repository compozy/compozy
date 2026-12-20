import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
/**
 * What a selection of sessions can do, as the selection menu (`selectionMenuTree`) reads it. The
 * list's bulk selection hooks build these; the selection bar, a selected row's or card's
 * right-click and the Kanban selection hand them on.
 */
import type { SessionFolderPayload, SessionPayload } from "../types";

/** The selection menu's Folder group under Move ▸. */
export interface SessionBulkFolderMenu {
  folders: readonly SessionFolderPayload[];
  /** Why the selection cannot move, shown inside the submenu instead of targets. */
  blockedReason: string | null;
  /** The folder every movable session already sits in; moving there changes nothing. */
  sharedFolderId: string | null | undefined;
  /** At least one movable session sits in a folder, so No folder applies. */
  canUnfile: boolean;
  onMove: (folderId: string | null) => void;
  onNewFolder: () => void;
}

/** What the selection can do, shared by the selection bar's menu and a selected row's context menu. */
export interface SessionSelectionVerbs {
  count: number;
  markSeenable: number;
  topLevelable: number;
  stoppable: number;
  archivable: number;
  /** Archivable sessions that archiving stops first. */
  archivableLive: number;
  unarchivable: number;
  /** Top-level sessions not yet in Later. */
  laterable: number;
  /** Top-level sessions in Later. */
  backFromLaterable: number;
  /** Eligible root sessions that can receive bulk label edits (`_uiux.md` §C). */
  labelable?: number;
  disabled: boolean;
  onLabels?: () => void;
  onDelete?: () => void;
  onStop?: () => void;
  onArchive?: () => void;
  onUnarchive?: () => void;
  onMoveToLater?: () => void;
  onBackFromLater?: () => void;
  onCopyIds: () => void;
  onCopyTitles: () => void;
  onMarkSeen?: () => void;
  onMakeTopLevel?: () => void;
  /** Selected sessions with a branch, for Copy branch names. */
  branches: number;
  onCopyBranches: () => void;
  /** Move under: the listed sessions some selected session can go under; absent without a host verb. */
  moveUnder?: SessionSelectionMoveUnder;
  /** Move to folder; absent while the list has no folders to move into. */
  folders?: SessionBulkFolderMenu;
  /** The subagent members' share of each count; absent while the selection holds sessions only. */
  subagents?: SessionSelectionSubagentCounts;
}

/** How many selected subagent rows each count includes, so labels name the right noun. */
export interface SessionSelectionSubagentCounts {
  count: number;
  stoppable: number;
  archivable: number;
  unarchivable: number;
  markSeenable: number;
  branches: number;
}

const counted = (count: number, one: string, many: string) =>
  `${count} ${count === 1 ? one : many}`;

/** The members a count names: "3 sessions", "2 subagents", or "1 session and 2 subagents". */
export function selectionMembersLabel(
  total: number,
  subagents = 0,
  locale: Locale = getLocale()
): string {
  const sessions = total - subagents;
  if (subagents === 0)
    return counted(
      sessions,
      m.session_list_session({}, { locale }),
      m.session_list_sessions({}, { locale })
    );
  if (sessions === 0)
    return counted(
      subagents,
      m.session_list_subagent({}, { locale }),
      m.session_list_subagents({}, { locale })
    );
  return m.session_list_value_and_detail1(
    {
      value: counted(
        sessions,
        m.session_list_session({}, { locale }),
        m.session_list_sessions({}, { locale })
      ),
      detail1: counted(
        subagents,
        m.session_list_subagent({}, { locale }),
        m.session_list_subagents({}, { locale })
      ),
    },
    { locale }
  );
}

/** The selection's heading: its noun when it holds one kind, "{N} selected" when it mixes both. */
export function selectionHeading(
  verbs: Pick<SessionSelectionVerbs, "count" | "subagents">,
  locale: Locale = getLocale()
) {
  const subagents = verbs.subagents?.count ?? 0;
  return subagents > 0 && subagents < verbs.count
    ? m.session_list_selection({ count: verbs.count }, { locale })
    : selectionMembersLabel(verbs.count, subagents, locale);
}

export interface SessionSelectionMoveUnder {
  parents: readonly SessionPayload[];
  /** Selected sessions that can move under at least one of the parents. */
  movable: number;
  onMoveUnder: (parent: SessionPayload) => void;
  /** A parent's title as its row shows it, with the agent catalog's display label. */
  titleOf: (parent: SessionPayload) => string;
}
