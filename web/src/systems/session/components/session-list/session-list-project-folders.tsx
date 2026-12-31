import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import { TreeBranchNode, cn } from "@compozy/ui";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";

import type { SessionFolderDialogState } from "../../hooks/use-session-list-folder-layout";
import {
  projectDropEdge,
  projectFolderDropEdge,
  useProjectFoldersDnd,
} from "../../hooks/use-project-folders-dnd";
import { useSessionSidebarState } from "../../hooks/use-session-sidebar-state";
import type { WorkspaceLayout } from "../../hooks/use-workspace-layout";
import { shiftId } from "../../lib/session-folders";
import type { SessionListGroupSpec } from "../../lib/session-list-groups";
import { folderComputerFoldKey } from "../../lib/session-sidebar-scope";
import {
  projectGroupContainerIds,
  projectGroupTreeGroups,
  projectGroupWorkspaceId,
  type ProjectGroupTree,
} from "../../lib/workspace-folders";
import type { WorkspaceFolderPayload } from "../../types";
import type { SessionListGroupArrange } from "./session-list-group-header";
import { SessionListFolder } from "./session-list-folder";

export interface SessionListProjectFoldersProps {
  projectFolders: { layout: WorkspaceLayout; tree: ProjectGroupTree };
  onFolderDialog: (state: SessionFolderDialogState<WorkspaceFolderPayload>) => void;
  /** Renders one project group at its on-screen rank with its part in the folders. */
  renderGroup: (
    group: SessionListGroupSpec,
    path: readonly number[],
    arrange: SessionListGroupArrange | undefined
  ) => ReactNode;
  /** `null` while the Pinned section above holds rows. */
  emptyMessage: ReactNode;
  /** A search shows what it matches: no folder stays folded over a result. */
  filtering: boolean;
  /** Owning daemon for remote project folders (`F11`). */
  computerId?: ComputerId;
  /** Offline or lacking `sessions:operate` (`F10`, `F11`). */
  readOnly?: boolean;
  testIdPrefix: string;
}

/**
 * Project groups of All projects arranged in one profile's project folders
 * (issue #1044): folders on top, in their order, each hanging its projects on
 * the tree rail; then the root. Folders and projects drag to reorder, projects
 * drag into a folder through its header and out through the root, and every
 * drag has a menu alternative on the header it starts from.
 */
export function SessionListProjectFolders({
  projectFolders: { layout, tree },
  onFolderDialog,
  renderGroup,
  emptyMessage,
  filtering,
  computerId,
  readOnly = false,
  testIdPrefix,
}: SessionListProjectFoldersProps) {
  const locale = useLocale();

  const dnd = useProjectFoldersDnd(readOnly ? undefined : layout, tree, computerId);
  const { folderFolds: collapsed, toggleFolder } = useSessionSidebarState();
  const foldKeyFor = (id: string) =>
    computerId && isRemoteComputerId(computerId) ? folderComputerFoldKey(computerId, id) : id;
  const ranks = new Map(projectGroupTreeGroups(tree).map((group, index) => [group.key, index]));
  const draggingFoldered = dnd.dragging?.kind === "project" && dnd.dragging.folderId !== null;
  // Every folder takes a project, including one hidden because its projects are empty (#1085).
  const moveTargets = [...layout.folders].sort((left, right) => left.position - right.position);

  const arrangeFor = (
    group: SessionListGroupSpec,
    folderId: string | null
  ): SessionListGroupArrange | undefined => {
    const workspaceId = projectGroupWorkspaceId(group);
    if (workspaceId === null) return undefined;
    const container = projectGroupContainerIds(tree, folderId);
    const shift = (delta: -1 | 1) => {
      const next = shiftId(container, workspaceId, delta);
      return next ? () => layout.reorderWorkspaces(folderId, next) : undefined;
    };
    return {
      drag: dnd.projectHeader(workspaceId, folderId),
      dropEdge: projectDropEdge(dnd.indicator, workspaceId),
      dragging: dnd.dragging?.kind === "project" && dnd.dragging.workspaceId === workspaceId,
      move: {
        folders: moveTargets,
        folderId,
        onMove: target => layout.moveWorkspace(workspaceId, target),
        order: { up: shift(-1), down: shift(1) },
        testId: `${testIdPrefix}-group-${group.key}-arrange`,
      },
    };
  };
  const render = (group: SessionListGroupSpec, folderId: string | null) =>
    renderGroup(group, [ranks.get(group.key) ?? 0], arrangeFor(group, folderId));
  const userRootGroups = tree.root.filter(group => group.scope.kind === "user");
  const projectRootGroups = tree.root.filter(group => group.scope.kind !== "user");

  return (
    <div className="flex flex-col gap-1">
      {userRootGroups.map(group => render(group, null))}
      {tree.folders.map(({ folder, groups }, index) => (
        <SessionListFolder
          key={folder.id}
          folder={folder}
          count={groups.length}
          running={groups.reduce((working, group) => working + group.working, 0)}
          needsYou={groups.reduce((needsYou, group) => needsYou + group.needsYou, 0)}
          holds="projects"
          expanded={filtering || !collapsed.has(foldKeyFor(folder.id))}
          onToggle={() => {
            if (!filtering) toggleFolder(foldKeyFor(folder.id));
          }}
          onRename={() => onFolderDialog({ kind: "rename", folder })}
          onDelete={() => onFolderDialog({ kind: "delete", folder })}
          onMoveUp={index > 0 ? () => layout.moveFolder(folder.id, -1) : undefined}
          onMoveDown={
            index < tree.folders.length - 1 ? () => layout.moveFolder(folder.id, 1) : undefined
          }
          drag={dnd.folderHeader(folder.id)}
          dropEdge={projectFolderDropEdge(dnd.indicator, folder.id)}
          dragging={dnd.dragging?.kind === "folder" && dnd.dragging.id === folder.id}
          readOnly={readOnly}
          testIdPrefix={`${testIdPrefix}-project`}
        >
          {groups.length === 0 ? (
            <p className="px-2 py-1 text-micro text-subtle">
              {m.session_sidebar_drag_a_project_here({}, { locale })}
            </p>
          ) : (
            groups.map(group => (
              <TreeBranchNode arm="header" key={group.key} data-slot="project-folder-member">
                {render(group, folder.id)}
              </TreeBranchNode>
            ))
          )}
        </SessionListFolder>
      ))}
      <div
        {...dnd.rootZone()}
        data-testid={`${testIdPrefix}-project-root`}
        data-drop={dnd.indicator?.kind === "root" ? "into" : undefined}
        className={cn(
          "flex flex-col gap-1 rounded-md transition-colors",
          dnd.indicator?.kind === "root" && "bg-brand-tint ring-1 ring-brand ring-inset"
        )}
      >
        {projectRootGroups.map(group => render(group, null))}
        {tree.root.length === 0 && draggingFoldered ? (
          <p className="px-2 py-2 text-micro text-subtle">
            {m.session_sidebar_drop_here_to_take_it_out_of_the({}, { locale })}
          </p>
        ) : null}
        {tree.root.length === 0 && tree.folders.length === 0 && emptyMessage !== null ? (
          typeof emptyMessage === "string" ? (
            <p className="px-3 py-8 text-center text-small-body text-muted-foreground">
              {emptyMessage}
            </p>
          ) : (
            emptyMessage
          )
        ) : null}
      </div>
    </div>
  );
}
