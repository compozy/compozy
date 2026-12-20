import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/workspace";
/**
 * The one project menu every project surface opens, right-click or `…`: New ▸, Open files,
 * Move ▸, then Archive stopped, Archive and Remove last. A surface passes the verbs it can reach; a verb it
 * cannot perform is absent, and the tidy pass drops the groups that leaves empty.
 */
import {
  Archive,
  ArchiveRestore,
  ArchiveX,
  ArrowDown,
  ArrowUp,
  Bot,
  Folder,
  FolderInput,
  FolderOpen,
  FolderOutput,
  FolderPlus,
  Plus,
  Trash2,
  type LucideIcon,
} from "@compozy/ui/icons";
import { tidyMenuTree, type MenuTreeNode } from "@compozy/ui";

import type { WorkspacePayload } from "../types";

export type ProjectMenuAction = "archive" | "remove";

/** Where a project sits among its profile's project folders, and how it moves. */
export interface ProjectMenuMove {
  /** Every folder of the layout; the one holding the project is drawn checked and disabled. */
  folders: readonly { id: string; name: string }[];
  /** The folder holding the project; `null` at the root. */
  folderId: string | null;
  onMove: (folderId: string | null) => void;
  /**
   * Present where the surface shows the project in manual order. A missing step is the end
   * of the project's container, drawn disabled.
   */
  order?: { up?: () => void; down?: () => void };
  /** Test id prefix of the move rows; defaults to the menu's. */
  testId?: string;
}

/** The verbs a surface reaches for one project; each absent verb is hidden. */
export interface ProjectMenuVerbs {
  newSession?: () => void;
  newFolder?: () => void;
  addAlwaysOn?: () => void;
  openFiles?: () => void;
  move?: ProjectMenuMove;
  /** Archive the project's stopped threads; `running` while a run for the project is in flight. */
  archiveStopped?: { run: () => void; running: boolean };
}

/** `over`'s verbs where it has them, `base`'s otherwise. */
export function mergeProjectMenuVerbs(
  base: ProjectMenuVerbs | undefined,
  over: ProjectMenuVerbs | undefined
): ProjectMenuVerbs {
  return {
    newSession: over?.newSession ?? base?.newSession,
    newFolder: over?.newFolder ?? base?.newFolder,
    addAlwaysOn: over?.addAlwaysOn ?? base?.addAlwaysOn,
    openFiles: over?.openFiles ?? base?.openFiles,
    move: over?.move ?? base?.move,
    archiveStopped: over?.archiveStopped ?? base?.archiveStopped,
  };
}

/** Whether any verb is reachable, so a surface without a project still has a menu. */
export function hasProjectMenuVerbs(verbs: ProjectMenuVerbs): boolean {
  return Object.values(verbs).some(verb => verb !== undefined);
}

/**
 * The project menu tree. `workspace` is the project behind the surface; without one (the User
 * group in project folders) only the surface's own verbs remain. An archived project offers
 * Unarchive and Remove only: it is out of navigation, so nothing starts or moves in it.
 */
export function projectMenuTree(
  {
    workspace,
    verbs,
    choose,
    testId = `project-menu-${workspace?.id ?? "none"}`,
  }: {
    workspace: Pick<WorkspacePayload, "id" | "archived_at"> | undefined;
    verbs: ProjectMenuVerbs;
    choose: (action: ProjectMenuAction) => void;
    testId?: string;
  },
  locale: Locale = getLocale()
): MenuTreeNode[] {
  const archived = Boolean(workspace?.archived_at);
  const live: ProjectMenuVerbs = archived ? {} : verbs;
  return tidyMenuTree([
    {
      kind: "sub",
      id: "new",
      label: m.workspace_new({}, { locale }),
      icon: Plus,
      testId: `${testId}-new`,
      children: [
        item(
          "new-session",
          m.workspace_new_session({}, { locale }),
          Plus,
          live.newSession,
          `${testId}-new-session`
        ),
        item(
          "new-folder",
          m.workspace_new_folder({}, { locale }),
          FolderPlus,
          live.newFolder,
          `${testId}-new-folder`
        ),
        item(
          "add-always-on",
          m.workspace_add_always_on_agent({}, { locale }),
          Bot,
          live.addAlwaysOn,
          `${testId}-add-always-on`
        ),
      ].filter(isNode),
    },
    ...[
      item(
        "open-files",
        m.workspace_open_files({}, { locale }),
        FolderOpen,
        live.openFiles,
        `${testId}-open-files`
      ),
    ].filter(isNode),
    { kind: "separator", id: "s-move" },
    ...(live.move ? [moveSubmenu(live.move, live.move.testId ?? testId, locale)] : []),
    { kind: "separator", id: "s-lifecycle" },
    ...(live.archiveStopped ? [archiveStoppedItem(live.archiveStopped, testId, locale)] : []),
    ...(workspace ? lifecycleItems(archived, choose, testId, locale) : []),
  ]);
}

function moveSubmenu(
  move: ProjectMenuMove,
  testId: string,
  locale: Locale = getLocale()
): MenuTreeNode {
  // The current folder is checked, not hidden, as in the session row's Move ▸.
  const folderRows: MenuTreeNode[] = move.folders.map(folder => {
    const current = folder.id === move.folderId;
    return {
      kind: "item",
      id: `folder-${folder.id}`,
      label: folder.name,
      icon: Folder,
      checked: current,
      disabled: current,
      testId: `${testId}-move-to-${folder.id}`,
      onSelect: () => move.onMove(folder.id),
    };
  });
  if (move.folderId !== null) {
    folderRows.push({
      kind: "item",
      id: "move-out",
      label: m.workspace_move_out_of_folder({}, { locale }),
      icon: FolderOutput,
      testId: `${testId}-move-out`,
      onSelect: () => move.onMove(null),
    });
  }
  const order: MenuTreeNode[] = move.order
    ? [
        orderItem(
          "up",
          m.workspace_move_project_up({}, { locale }),
          ArrowUp,
          move.order.up,
          `${testId}-up`
        ),
        orderItem(
          "down",
          m.workspace_move_project_down({}, { locale }),
          ArrowDown,
          move.order.down,
          `${testId}-down`
        ),
      ]
    : [];
  return {
    kind: "sub",
    id: "move",
    label: m.workspace_move({}, { locale }),
    icon: FolderInput,
    testId: `${testId}-move-to`,
    children: [
      {
        kind: "group",
        id: "folder",
        label: m.workspace_folder({}, { locale }),
        children: folderRows,
      },
      { kind: "separator", id: "s-order" },
      ...order,
    ],
  };
}

function archiveStoppedItem(
  archiveStopped: NonNullable<ProjectMenuVerbs["archiveStopped"]>,
  testId: string,
  locale: Locale = getLocale()
): MenuTreeNode {
  return {
    kind: "item",
    id: "archive-stopped",
    label: m.workspace_archive_stopped({}, { locale }),
    icon: ArchiveX,
    disabled: archiveStopped.running,
    testId: `${testId}-archive-stopped`,
    onSelect: archiveStopped.run,
  };
}

function lifecycleItems(
  archived: boolean,
  choose: (action: ProjectMenuAction) => void,
  testId: string,
  locale: Locale = getLocale()
): MenuTreeNode[] {
  return [
    {
      kind: "item",
      id: "archive",
      label: archived
        ? m.workspace_unarchive_project({}, { locale })
        : m.workspace_archive_project({}, { locale }),
      icon: archived ? ArchiveRestore : Archive,
      testId: `${testId}-archive`,
      onSelect: () => choose("archive"),
    },
    {
      kind: "item",
      id: "remove",
      label: m.workspace_remove_project({}, { locale }),
      icon: Trash2,
      destructive: true,
      testId: `${testId}-remove`,
      onSelect: () => choose("remove"),
    },
  ];
}

function item(
  id: string,
  label: string,
  icon: LucideIcon,
  onSelect: (() => void) | undefined,
  testId: string
): MenuTreeNode | null {
  return onSelect ? { kind: "item", id, label, icon, testId, onSelect } : null;
}

function orderItem(
  id: string,
  label: string,
  icon: LucideIcon,
  onSelect: (() => void) | undefined,
  testId: string
): MenuTreeNode {
  return { kind: "item", id, label, icon, testId, disabled: onSelect === undefined, onSelect };
}

function isNode(node: MenuTreeNode | null): node is MenuTreeNode {
  return node !== null;
}
