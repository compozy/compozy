import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "@compozy/ui";

import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";

import {
  createWorkspaceFolder,
  deleteWorkspaceFolder,
  moveWorkspace,
  renameWorkspaceFolder,
  reorderWorkspaceFolders,
  reorderWorkspaces,
} from "../adapters/workspace-layout-api";
import { sessionKeys } from "../lib/query-keys";
import { workspaceLayoutOptions } from "../lib/session-catalog-options";
import { shiftId } from "../lib/session-folders";
import type { SessionListGroupSpec } from "../lib/session-list-groups";
import type { SessionListGroupBy } from "../lib/session-list-preferences";
import {
  buildProjectGroupTree,
  projectGroupsForView,
  projectGroupTreeGroups,
  withShownOrder,
  type ProjectGroupTree,
} from "../lib/workspace-folders";
import {
  applyWorkspaceFolderOrder,
  applyWorkspaceFolderRemoval,
  applyWorkspaceMove,
  applyWorkspaceOrder,
} from "../lib/workspace-layout-edits";
import type { WorkspaceFolderPayload, WorkspaceLayoutResponse } from "../types";

/** One profile's project folders and project order, plus the operator's layout verbs. */
export interface WorkspaceLayout {
  folders: readonly WorkspaceFolderPayload[];
  placements: WorkspaceLayoutResponse["placements"];
  createFolder: (name: string) => Promise<WorkspaceFolderPayload>;
  renameFolder: (folderId: string, name: string) => Promise<void>;
  deleteFolder: (folderId: string) => Promise<void>;
  /** Keyboard alternative to dragging a folder header. */
  moveFolder: (folderId: string, delta: -1 | 1) => void;
  reorderFolders: (folderIds: readonly string[]) => void;
  /** Moves a project (id or `@user`) to the end of a folder, or of the root when `folderId` is null. */
  moveWorkspace: (workspaceId: string, folderId: string | null) => void;
  /** Pins a container's visible project order; `folderId` null is the root. */
  reorderWorkspaces: (folderId: string | null, workspaceIds: readonly string[]) => void;
}

/** The layout once loaded, or the failed first read and its retry. */
export interface WorkspaceLayoutState {
  layout?: WorkspaceLayout;
  loadError?: { retry: () => void };
}

interface LayoutWrite {
  failure: string;
  request: () => Promise<unknown>;
  optimistic?: (layout: WorkspaceLayoutResponse) => WorkspaceLayoutResponse;
}

/**
 * Project folders of one acting profile (issue #1044). Writes patch the served
 * layout optimistically, restore it when the daemon refuses, and reread it
 * either way; one mutation scope per profile keeps rapid drags in order.
 */
export function useWorkspaceLayout(options: {
  profile: string;
  enabled: boolean;
  computerId?: ComputerId;
}): WorkspaceLayoutState {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const computerId = normalizeComputerId(options.computerId);
  const remote = isRemoteComputerId(computerId);
  const targetComputer = remote ? computerId : undefined;
  const profile = options.profile.trim();
  const query = useQuery({
    ...workspaceLayoutOptions(profile, computerId),
    enabled: options.enabled,
  });
  const key = sessionKeys.forComputer(computerId).workspaceLayout(profile);
  const requestProfile = profile || undefined;

  const mutation = useMutation({
    scope: {
      id: remote ? `workspace-layout:${computerId}:${profile}` : `workspace-layout:${profile}`,
    },
    mutationFn: (run: LayoutWrite) => run.request(),
    onMutate: async (run: LayoutWrite) => {
      await queryClient.cancelQueries({ queryKey: key });
      const previous = queryClient.getQueryData<WorkspaceLayoutResponse>(key);
      if (previous && run.optimistic) queryClient.setQueryData(key, run.optimistic(previous));
      return { previous };
    },
    onError: (error, run, context) => {
      queryClient.setQueryData(key, context?.previous);
      toast.error(run.failure, { description: error instanceof Error ? error.message : undefined });
    },
    onSettled: () => queryClient.invalidateQueries({ queryKey: key }),
  });
  const write = (run: LayoutWrite) => mutation.mutateAsync(run).then(() => undefined);
  const fireAndForget = (run: LayoutWrite) => void write(run).catch(() => undefined);

  if (!options.enabled) return {};
  if (query.data === undefined) {
    return query.isError ? { loadError: { retry: () => void query.refetch() } } : {};
  }
  const { folders, placements } = query.data;
  const folderOrderWrite = (folderIds: readonly string[]): LayoutWrite => ({
    failure: m.session_actions_couldnt_reorder_the_folders({}, { locale }),
    request: () =>
      targetComputer
        ? reorderWorkspaceFolders(requestProfile, folderIds, undefined, targetComputer)
        : reorderWorkspaceFolders(requestProfile, folderIds),
    optimistic: current => applyWorkspaceFolderOrder(current, folderIds),
  });

  return {
    layout: {
      folders,
      placements,
      createFolder: async name => {
        const created = targetComputer
          ? createWorkspaceFolder(requestProfile, name, undefined, targetComputer)
          : createWorkspaceFolder(requestProfile, name);
        try {
          const folder = await created;
          queryClient.setQueryData<WorkspaceLayoutResponse>(key, current =>
            current ? { ...current, folders: [folder, ...current.folders] } : current
          );
          await queryClient.invalidateQueries({ queryKey: key });
          return folder;
        } catch (error) {
          // Re-read this computer's workspace layout after a conflict or limit error (`F12`).
          void queryClient.invalidateQueries({ queryKey: key });
          throw error;
        }
      },
      renameFolder: (folderId, name) =>
        write({
          failure: m.session_actions_couldnt_rename_the_folder({}, { locale }),
          request: () =>
            targetComputer
              ? renameWorkspaceFolder(requestProfile, folderId, name, undefined, targetComputer)
              : renameWorkspaceFolder(requestProfile, folderId, name),
          optimistic: current => ({
            ...current,
            folders: current.folders.map(folder =>
              folder.id === folderId ? { ...folder, name } : folder
            ),
          }),
        }),
      deleteFolder: folderId =>
        write({
          failure: m.session_actions_couldnt_delete_the_folder({}, { locale }),
          request: () =>
            targetComputer
              ? deleteWorkspaceFolder(requestProfile, folderId, undefined, targetComputer)
              : deleteWorkspaceFolder(requestProfile, folderId),
          optimistic: current => applyWorkspaceFolderRemoval(current, folderId),
        }),
      moveFolder: (folderId, delta) => {
        const ordered = [...folders].sort((left, right) => left.position - right.position);
        const next = shiftId(
          ordered.map(folder => folder.id),
          folderId,
          delta
        );
        if (next) fireAndForget(folderOrderWrite(next));
      },
      reorderFolders: folderIds => fireAndForget(folderOrderWrite(folderIds)),
      moveWorkspace: (workspaceId, folderId) =>
        fireAndForget({
          failure: m.session_actions_couldnt_move_the_project({}, { locale }),
          request: () =>
            targetComputer
              ? moveWorkspace(requestProfile, workspaceId, folderId, undefined, targetComputer)
              : moveWorkspace(requestProfile, workspaceId, folderId),
          optimistic: current => applyWorkspaceMove(current, workspaceId, folderId),
        }),
      reorderWorkspaces: (folderId, workspaceIds) =>
        fireAndForget({
          failure: m.session_actions_couldnt_reorder_the_projects({}, { locale }),
          request: () =>
            targetComputer
              ? reorderWorkspaces(requestProfile, folderId, workspaceIds, undefined, targetComputer)
              : reorderWorkspaces(requestProfile, folderId, workspaceIds),
          optimistic: current => applyWorkspaceOrder(current, folderId, workspaceIds),
        }),
    },
  };
}

/**
 * Project groups arranged by the profile's project folders where they apply:
 * the groups in on-screen order, the folders model, and a failed layout read.
 * Until the layout loads, groups keep the order they were served in. Projects
 * with no sessions in view, and folders holding only those, show only while the
 * operator shows empty projects (#1085).
 */
export function useProjectFolderGroups(options: {
  groups: SessionListGroupSpec[];
  groupBy: SessionListGroupBy;
  breadth: { allProjects: boolean; allProfiles: boolean };
  lens: ProfileScopeParams;
  workspaces: ReadonlyArray<{ id: string; name: string }>;
  showEmptyProjects: boolean;
  enabled: boolean;
  computerId?: ComputerId;
}): {
  groups: SessionListGroupSpec[];
  projectFolders?: { layout: WorkspaceLayout; tree: ProjectGroupTree };
  loadError?: { retry: () => void };
} {
  const locale = useLocale();
  const { groupBy, breadth, lens, showEmptyProjects: showEmpty } = options;
  const projectGrouping = groupBy === "project" && breadth.allProjects;
  // Project folders belong to one profile and arrange the project groups of All projects.
  // The remote default profile owns project folder layout under its aggregate lens.
  const applies = projectGrouping && ("profile" in lens || isRemoteComputerId(options.computerId));
  const { layout, loadError } = useWorkspaceLayout({
    profile: "profile" in lens ? lens.profile : "default",
    enabled: options.enabled && applies,
    computerId: options.computerId,
  });
  const visible = (placements?: WorkspaceLayout["placements"]) =>
    projectGrouping
      ? projectGroupsForView(
          options.groups,
          {
            showEmpty,
            workspaces: options.workspaces,
            computerId: options.computerId,
            lens,
            placements,
          },
          locale
        )
      : options.groups;
  if (!layout) return { groups: visible(), loadError };
  const tree = buildProjectGroupTree(visible(layout.placements), layout, {
    hideEmptyFolders: !showEmpty,
  });
  return {
    groups: projectGroupTreeGroups(tree),
    projectFolders: {
      layout: showEmpty
        ? layout
        : withShownOrder(layout, tree, new Set(options.workspaces.map(row => row.id))),
      tree,
    },
    loadError,
  };
}
