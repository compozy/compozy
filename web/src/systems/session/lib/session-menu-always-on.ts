import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import {
  Archive,
  ArchiveRestore,
  CheckCheck,
  ArrowDown,
  ArrowUp,
  Eye,
  Folder,
  FolderInput,
  FolderOutput,
  MessageSquarePlus,
  Pause,
  Play,
  RefreshCw,
  Settings,
} from "@compozy/ui/icons";

import { tidyMenuTree, type MenuTreeNode } from "@compozy/ui";

import { canMarkSeen, hasSessionFamily } from "./session-seen";
import { isArchivedAlwaysOnSession } from "./always-on-session-view";
import { isSessionLabelOwner } from "./session-labels-model";
import type { SessionMenuInput, SessionRowLayoutMenu } from "./session-menu-tree";
import { sessionRowBusy } from "./session-row-busy";

/** Always-on instance verbs supplied by the host for an always-on main session row or card. */
export interface SessionMenuAlwaysOn {
  paused: boolean;
  archived: boolean;
  resumeBlocked?: boolean;
  onCheckNow?: () => void;
  onPreviewRead?: () => void;
  onTogglePause?: () => void;
  onNewSideChat?: () => void;
  onOpenSettings?: () => void;
  onArchiveAgent?: () => void;
  onRestoreAgent?: () => void;
}

const sep = (id: string): MenuTreeNode => ({ kind: "separator", id });

/** The Folder group: the current folder is checked, not hidden. */
export function sessionMenuFolderNodes(
  input: Pick<SessionMenuInput, "session" | "testIdPrefix">,
  layout: SessionRowLayoutMenu,
  locale: Locale
): MenuTreeNode[] {
  const { id } = input.session;
  const prefix = input.testIdPrefix;
  return [
    {
      kind: "group",
      id: "folder",
      label: m.session_list_folder({}, { locale }),
      children: [
        ...layout.folders.map<MenuTreeNode>(folder => {
          const current = folder.id === layout.folderId;
          return {
            kind: "item",
            id: `folder-${folder.id}`,
            label: folder.name,
            icon: Folder,
            checked: current,
            disabled: current,
            testId: `${prefix}-move-${id}-${folder.id}`,
            onSelect: () => layout.onMove(folder.id),
          };
        }),
        ...(layout.folderId !== null
          ? [
              {
                kind: "item",
                id: "unfolder",
                label: m.session_list_remove_from_folder({}, { locale }),
                icon: FolderOutput,
                testId: `${prefix}-unfolder-${id}`,
                onSelect: () => layout.onMove(null),
              } as const,
            ]
          : []),
      ],
    },
  ];
}

export function sessionMenuOrderNodes(
  input: Pick<SessionMenuInput, "session" | "testIdPrefix">,
  layout: SessionRowLayoutMenu,
  locale: Locale
): MenuTreeNode[] {
  const { onMoveUp, onMoveDown } = layout;
  if (onMoveUp === undefined && onMoveDown === undefined) return [];
  const { id } = input.session;
  const prefix = input.testIdPrefix;
  return [
    {
      kind: "item",
      id: "move-up",
      label: m.session_list_move_up({}, { locale }),
      icon: ArrowUp,
      disabled: onMoveUp === undefined,
      testId: `${prefix}-up-${id}`,
      ...(onMoveUp ? { onSelect: onMoveUp } : {}),
    },
    {
      kind: "item",
      id: "move-down",
      label: m.session_list_move_down({}, { locale }),
      icon: ArrowDown,
      disabled: onMoveDown === undefined,
      testId: `${prefix}-down-${id}`,
      ...(onMoveDown ? { onSelect: onMoveDown } : {}),
    },
  ];
}

export function sessionSeenNodes(
  { session, actions, testIdPrefix }: SessionMenuInput,
  locale: Locale
): MenuTreeNode[] {
  const nodes: MenuTreeNode[] = [];
  const { onMarkSeen, onMarkFamilySeen } = actions;
  const disabled = sessionRowBusy(actions, session);
  if (onMarkSeen && canMarkSeen(session))
    nodes.push({
      kind: "item",
      id: "mark-seen",
      testId: `${testIdPrefix}-mark-seen-${session.id}`,
      label: m.session_list_mark_as_seen({}, { locale }),
      icon: CheckCheck,
      disabled,
      onSelect: () => onMarkSeen(session),
    });
  if (onMarkFamilySeen && hasSessionFamily(session))
    nodes.push({
      kind: "item",
      id: "mark-family-seen",
      testId: `${testIdPrefix}-mark-family-seen-${session.id}`,
      label: m.session_list_mark_family_seen({}, { locale }),
      icon: CheckCheck,
      disabled,
      onSelect: () => onMarkFamilySeen(session),
    });
  return nodes;
}

export interface AlwaysOnMenuSharedNodes {
  testIdOf: (id: string) => string;
  labelsNode: () => MenuTreeNode[];
  pinNodes: () => MenuTreeNode[];
  clearNode: () => MenuTreeNode[];
}

/**
 * Instance-safe menu for always-on main sessions (`US-001` AC-1.7, `_uiux.md` S1).
 * Exposes Check now, Preview read, Pause/Resume, Labels, Pin, Move (folders + order), New side
 * chat, Open agent settings, Clear conversation (when open), and Archive agent… (or Restore agent
 * when archived) — never raw Stop, Fork, Move to Later, Archive session, or Delete session.
 */
export function alwaysOnSessionMenuTree(
  input: SessionMenuInput,
  shared: AlwaysOnMenuSharedNodes,
  locale: Locale
): MenuTreeNode[] {
  const { session, actions, layout, alwaysOn } = input;
  const busy = sessionRowBusy(actions, session);
  const archived = alwaysOn?.archived ?? isArchivedAlwaysOnSession(session);
  const paused = alwaysOn?.paused ?? session.instance_summary?.state === "paused";
  const item = (
    id: string,
    label: string,
    icon: typeof RefreshCw,
    onSelect: () => void,
    extra: Partial<Extract<MenuTreeNode, { kind: "item" }>> = {}
  ): MenuTreeNode => ({
    kind: "item",
    id,
    label,
    icon,
    testId: shared.testIdOf(id),
    disabled: busy,
    onSelect,
    ...extra,
  });

  if (archived) {
    return tidyMenuTree([
      ...(alwaysOn?.onRestoreAgent
        ? [
            item(
              "restore-agent",
              m.session_list_restore_agent({}, { locale }),
              ArchiveRestore,
              alwaysOn.onRestoreAgent
            ),
          ]
        : []),
      ...(alwaysOn?.onOpenSettings
        ? [
            item(
              "open-agent-settings",
              m.session_list_open_agent_settings({}, { locale }),
              Settings,
              alwaysOn.onOpenSettings,
              {
                disabled: false,
              }
            ),
          ]
        : []),
    ]);
  }

  const moveChildren = layout
    ? [
        ...sessionMenuFolderNodes(input, layout, locale),
        sep("move-order"),
        ...sessionMenuOrderNodes(input, layout, locale),
      ]
    : [];
  return tidyMenuTree([
    ...(alwaysOn?.onCheckNow
      ? [
          item(
            "check-now",
            m.session_list_check_now({}, { locale }),
            RefreshCw,
            alwaysOn.onCheckNow
          ),
        ]
      : []),
    ...(alwaysOn?.onPreviewRead
      ? [
          item(
            "preview-read",
            m.session_list_preview_read({}, { locale }),
            Eye,
            alwaysOn.onPreviewRead,
            {
              disabled: false,
            }
          ),
        ]
      : []),
    ...(alwaysOn?.onTogglePause
      ? [
          item(
            paused ? "resume-agent" : "pause-agent",
            paused ? m.session_list_resume({}, { locale }) : m.session_list_pause({}, { locale }),
            paused ? Play : Pause,
            alwaysOn.onTogglePause,
            { disabled: busy || (paused && alwaysOn.resumeBlocked === true) }
          ),
        ]
      : []),
    sep("organize"),
    ...(input.onLabels && isSessionLabelOwner(session) ? shared.labelsNode() : []),
    ...shared.pinNodes(),
    ...(moveChildren.length > 0
      ? [
          {
            kind: "sub" as const,
            id: "move",
            label: m.session_list_move({}, { locale }),
            icon: FolderInput,
            disabled: busy,
            testId: shared.testIdOf("move"),
            children: moveChildren,
          },
        ]
      : []),
    ...sessionSeenNodes(input, locale),
    sep("agent"),
    ...(alwaysOn?.onNewSideChat
      ? [
          item(
            "new-side-chat",
            m.session_list_new_side_chat({}, { locale }),
            MessageSquarePlus,
            alwaysOn.onNewSideChat
          ),
        ]
      : []),
    ...(alwaysOn?.onOpenSettings
      ? [
          item(
            "open-agent-settings",
            m.session_list_open_agent_settings({}, { locale }),
            Settings,
            alwaysOn.onOpenSettings,
            {
              disabled: false,
            }
          ),
        ]
      : []),
    sep("danger"),
    ...shared.clearNode(),
    ...(alwaysOn?.onArchiveAgent
      ? [
          item(
            "archive-agent",
            m.session_list_archive_agent({}, { locale }),
            Archive,
            alwaysOn.onArchiveAgent,
            {
              destructive: true,
            }
          ),
        ]
      : []),
  ]);
}
