import * as m from "@compozy/i18n/messages/session_list";
/**
 * The selection's menu: the session menu's tree minus the verbs that mean something for one
 * session only (Rename, New from this, linked work, Clear conversation, manual order). The
 * selection bar's More actions and a selected row's or card's right-click render it. Counts ride
 * as hints, and a verb no selected session can take is absent.
 */
import {
  Clipboard,
  CornerDownRight,
  Folder,
  FolderInput,
  FolderOutput,
  FolderPlus,
  GitBranch,
} from "@compozy/ui/icons";

import { tidyMenuTree, type MenuTreeHost, type MenuTreeNode } from "@compozy/ui";

import { sessionCountLabel } from "./session-folders";
import { sessionBatchAction, type SessionBatchMenuActionId } from "./session-menu-actions";
import {
  selectionMembersLabel,
  type SessionBulkFolderMenu,
  type SessionSelectionVerbs,
} from "./session-selection-verbs";

type ItemNode = Extract<MenuTreeNode, { kind: "item" }>;

const separator = (id: string): MenuTreeNode => ({ kind: "separator", id });

/** Test ids read `<testId>-<suffix>`; these verbs keep their established suffixes. */
const TEST_SUFFIX: Partial<Record<SessionBatchMenuActionId, string>> = {
  "copy-id": "copy-ids",
  "copy-title": "copy-titles",
  delete: "delete-item",
};

function folderGroup(menu: SessionBulkFolderMenu, testId: string): MenuTreeNode {
  const move = `${testId}-move`;
  if (menu.blockedReason !== null) {
    return {
      kind: "group",
      id: "folder",
      label: m.session_list_folder(),
      children: [
        // Focusable but inert, unlike a disabled item: keyboard and screen reader users land on
        // the reason instead of an empty submenu, and choosing it keeps the menu open.
        {
          kind: "item",
          id: "folder-blocked",
          label: menu.blockedReason,
          closeOnClick: false,
          testId: `${move}-blocked`,
        },
      ],
    };
  }
  return {
    kind: "group",
    id: "folder",
    label: m.session_list_folder(),
    children: [
      ...menu.folders.map<MenuTreeNode>(folder => {
        const current = folder.id === menu.sharedFolderId;
        return {
          kind: "item",
          id: `folder-${folder.id}`,
          label: folder.name,
          icon: Folder,
          checked: current,
          disabled: current,
          testId: `${move}-${folder.id}`,
          onSelect: () => menu.onMove(folder.id),
        };
      }),
      ...(menu.canUnfile
        ? [
            {
              kind: "item",
              id: "unfolder",
              label: m.session_list_remove_from_folder(),
              icon: FolderOutput,
              testId: `${move}-root`,
              onSelect: () => menu.onMove(null),
            } as const,
          ]
        : []),
      {
        kind: "item",
        id: "new-folder",
        label: m.session_list_new_folder(),
        icon: FolderPlus,
        testId: `${move}-new`,
        onSelect: menu.onNewFolder,
      },
    ],
  };
}

/** The selection's verbs in menu order, without the count heading its host may add. */
export function selectionMenuTree(
  verbs: SessionSelectionVerbs,
  testId: string,
  host: MenuTreeHost
): MenuTreeNode[] {
  const { disabled } = verbs;
  // Verbs that reach subagent rows name both kinds; session-only verbs keep "{N} sessions".
  const sub = verbs.subagents;
  const verb = (
    id: SessionBatchMenuActionId,
    count: number,
    onSelect: (() => void) | undefined,
    hint: string = sessionCountLabel(count)
  ): ItemNode[] => {
    // A verb no selected session can take is absent, not a disabled "0 sessions" row.
    if (count === 0 || !onSelect) return [];
    const action = sessionBatchAction(id, verbs.archivableLive > 0);
    return [
      {
        kind: "item",
        id,
        label: action.label,
        icon: action.icon,
        hint,
        disabled,
        testId: `${testId}-${TEST_SUFFIX[id] ?? id}`,
        onSelect,
      },
    ];
  };
  const copy = (id: "copy-id" | "copy-title", onSelect: () => void): ItemNode => {
    const action = sessionBatchAction(id);
    return {
      kind: "item",
      id,
      label: action.label,
      icon: action.icon,
      testId: `${testId}-${TEST_SUFFIX[id]}`,
      onSelect,
    };
  };
  const { moveUnder } = verbs;
  return tidyMenuTree([
    {
      kind: "sub",
      id: "copy",
      label: m.session_list_copy(),
      icon: Clipboard,
      testId: `${testId}-copy`,
      children: [
        copy("copy-id", verbs.onCopyIds),
        copy("copy-title", verbs.onCopyTitles),
        separator("copy-work"),
        ...(verbs.branches > 0
          ? [
              {
                kind: "item",
                id: "copy-branch",
                label: m.session_list_copy_branch_names(),
                icon: GitBranch,
                hint: selectionMembersLabel(verbs.branches, sub?.branches),
                testId: `${testId}-copy-branches`,
                onSelect: verbs.onCopyBranches,
              } as const,
            ]
          : []),
      ],
    },
    separator("organize"),
    ...verb("labels", verbs.labelable ?? 0, verbs.onLabels),
    {
      kind: "sub",
      id: "move",
      label: m.session_list_move(),
      icon: FolderInput,
      disabled,
      testId: `${testId}-move`,
      children: [
        ...(verbs.folders ? [folderGroup(verbs.folders, testId)] : []),
        separator("move-thread"),
        // A session's own Move under… opens the picker; a selection picks from the listed rows.
        ...(moveUnder && moveUnder.parents.length > 0 && moveUnder.movable > 0
          ? [
              {
                kind: "sub",
                id: "move-under",
                label: m.session_list_move_under_2(),
                icon: CornerDownRight,
                hint: sessionCountLabel(moveUnder.movable),
                testId: `${testId}-move-under`,
                children: moveUnder.parents.map<MenuTreeNode>(parent => ({
                  kind: "item",
                  id: `move-under-${parent.id}`,
                  label: moveUnder.titleOf(parent),
                  testId: `${testId}-move-under-${parent.id}`,
                  onSelect: () => moveUnder.onMoveUnder(parent),
                })),
              } as const,
            ]
          : []),
        ...verb("make-top-level", verbs.topLevelable, verbs.onMakeTopLevel),
      ],
    },
    ...verb(
      "mark-seen",
      verbs.markSeenable,
      verbs.onMarkSeen,
      selectionMembersLabel(verbs.markSeenable, sub?.markSeenable)
    ),
    separator("lifecycle"),
    ...verb(
      "stop",
      verbs.stoppable,
      verbs.onStop,
      m.session_list_stoppable_active({ stoppable: verbs.stoppable })
    ),
    ...verb("later", verbs.laterable, verbs.onMoveToLater),
    ...verb(
      "back-from-later",
      verbs.backFromLaterable,
      verbs.onBackFromLater,
      m.session_list_back_from_laterable_in_later({ back_from_laterable: verbs.backFromLaterable })
    ),
    ...verb(
      "archive",
      verbs.archivable,
      verbs.onArchive,
      verbs.archivableLive === 0
        ? m.session_list_value_stopped({ value: verbs.archivable })
        : selectionMembersLabel(verbs.archivable, sub?.archivable)
    ),
    ...verb(
      "unarchive",
      verbs.unarchivable,
      verbs.onUnarchive,
      m.session_list_unarchivable_archived({ unarchivable: verbs.unarchivable })
    ),
    separator("danger"),
    ...(verbs.onDelete
      ? [
          {
            kind: "item",
            id: "delete",
            label: m.session_list_delete_value({
              value: selectionMembersLabel(verbs.count, sub?.count),
            }),
            icon: sessionBatchAction("delete").icon,
            // The list's ⌘⌫ cannot reach a portaled context menu: only the bar names it.
            ...(host === "dropdown" ? { hint: "⌘⌫" } : {}),
            destructive: true,
            disabled,
            testId: `${testId}-${TEST_SUFFIX.delete}`,
            onSelect: verbs.onDelete,
          } as const,
        ]
      : []),
  ]);
}
