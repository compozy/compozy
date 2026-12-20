import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
/**
 * One subagent row's menu on the rail, in the session menu's order: Rename, Copy ▸, Mark as seen,
 * Stop, Archive or Unarchive, Delete. A delegated row takes the verbs its state allows; a
 * provider-native row follows its parent turn and offers Copy only. Later, Pin, Move, Move to
 * profile, Fork and Continue stay hidden: a subagent has no place of its own.
 */
import {
  Archive,
  CheckCheck,
  Clipboard,
  Copy,
  GitBranch,
  Hash,
  Link2,
  MessageSquare,
  Pencil,
  RotateCcw,
  Square,
  Trash2,
} from "@compozy/ui/icons";

import { tidyMenuTree, type MenuTreeNode } from "@compozy/ui";

import type { SubagentView } from "../components/subagents/types";
import {
  isSubagentArchived,
  isSubagentSelectable,
  subagentBranchName,
  subagentPullRequestUrl,
  subagentVerbAllowed,
} from "./subagent-selection";

export type SubagentCopyKind =
  | "Subagent ID"
  | "Session ID"
  | "Subagent title"
  | "Branch name"
  | "Pull request link";

export interface SubagentMenuHandlers {
  onCopy: (text: string, kind: SubagentCopyKind) => void;
  onRename?: () => void;
  onMarkSeen?: () => void;
  onStop?: () => void;
  onArchive?: () => void;
  onUnarchive?: () => void;
  onDelete?: () => void;
}

const separator = (id: string): MenuTreeNode => ({ kind: "separator", id });

function item(
  testId: string,
  id: string,
  label: string,
  icon: Extract<MenuTreeNode, { kind: "item" }>["icon"],
  onSelect: (() => void) | undefined,
  destructive = false
): MenuTreeNode[] {
  if (!onSelect) return [];
  return [
    {
      kind: "item",
      id,
      label,
      icon,
      testId: `${testId}-${id}`,
      onSelect,
      ...(destructive ? { destructive: true } : {}),
    },
  ];
}

function copyNode(
  subagent: SubagentView,
  testId: string,
  onCopy: SubagentMenuHandlers["onCopy"],
  locale: Locale = getLocale()
) {
  const branch = subagentBranchName(subagent);
  const pullRequest = subagentPullRequestUrl(subagent);
  const childSessionId = subagent.child_session_id;
  return {
    kind: "sub",
    id: "copy",
    label: m.session_list_copy({}, { locale }),
    icon: Clipboard,
    testId: `${testId}-copy`,
    children: [
      ...item(testId, "copy-id", m.session_list_copy_subagent_id({}, { locale }), Hash, () =>
        onCopy(subagent.id, "Subagent ID")
      ),
      ...item(
        testId,
        "copy-session-id",
        m.session_list_copy_session_id({}, { locale }),
        MessageSquare,
        childSessionId ? () => onCopy(childSessionId, "Session ID") : undefined
      ),
      ...item(testId, "copy-title", m.session_list_copy_title({}, { locale }), Copy, () =>
        onCopy(subagent.title, "Subagent title")
      ),
      separator("copy-work"),
      ...item(
        testId,
        "copy-branch",
        m.session_list_copy_branch_name({}, { locale }),
        GitBranch,
        branch ? () => onCopy(branch, "Branch name") : undefined
      ),
      ...item(
        testId,
        "copy-pr",
        m.session_list_copy_pull_request_link({}, { locale }),
        Link2,
        pullRequest ? () => onCopy(pullRequest, "Pull request link") : undefined
      ),
    ],
  } satisfies MenuTreeNode;
}

/** The row's menu; a verb whose handler is absent, or that the row's state refuses, is hidden. */
export function subagentMenuTree(
  subagent: SubagentView,
  testId: string,
  handlers: SubagentMenuHandlers,
  locale: Locale = getLocale()
): MenuTreeNode[] {
  const copy = copyNode(subagent, testId, handlers.onCopy, locale);
  if (!isSubagentSelectable(subagent)) return tidyMenuTree([copy]);
  const when = (allowed: boolean, handler: (() => void) | undefined) =>
    allowed ? handler : undefined;
  const archived = isSubagentArchived(subagent);
  return tidyMenuTree([
    ...item(
      testId,
      "rename",
      m.session_list_rename_subagent({}, { locale }),
      Pencil,
      handlers.onRename
    ),
    copy,
    separator("organize"),
    ...item(
      testId,
      "mark-seen",
      m.session_list_mark_as_seen({}, { locale }),
      CheckCheck,
      when(subagentVerbAllowed("mark-seen", subagent, undefined, locale), handlers.onMarkSeen)
    ),
    separator("lifecycle"),
    ...item(
      testId,
      "stop",
      m.session_list_side_stop_subagent({}, { locale }),
      Square,
      when(subagentVerbAllowed("stop", subagent, undefined, locale), handlers.onStop)
    ),
    ...(archived
      ? item(
          testId,
          "unarchive",
          m.session_list_unarchive_subagent({}, { locale }),
          RotateCcw,
          handlers.onUnarchive
        )
      : item(
          testId,
          "archive",
          m.session_list_archive_subagent({}, { locale }),
          Archive,
          when(subagentVerbAllowed("archive", subagent, undefined, locale), handlers.onArchive)
        )),
    separator("danger"),
    ...item(
      testId,
      "delete",
      m.session_list_delete_subagent({}, { locale }),
      Trash2,
      handlers.onDelete,
      true
    ),
  ]);
}
