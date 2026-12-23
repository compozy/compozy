import { useLocale } from "@compozy/i18n/react";
import { useQuery } from "@tanstack/react-query";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { useArchivedWorkspaces, useWorkspaces, useWorktrees } from "@/systems/workspace";

import {
  filesAppProjectStatus,
  filesAppRootOptions,
  filesSwitcherProjects,
} from "../lib/files-app-roots";
import { fileEntriesOptions } from "../lib/query-options";
import { useFilesAppPlace } from "./use-files-app-place";
import { useFilesTreePrefs } from "./use-files-tree-prefs";

/** The branch of the project checkout, from the listing that its tree loads. It asks for nothing. */
function useCheckoutBranch(workspaceId: string, computerId: ComputerId): string | null {
  const root = {
    kind: "workspace" as const,
    workspaceId,
    ...(isRemoteComputerId(computerId) ? { computerId } : {}),
  };
  const { showIgnored } = useFilesTreePrefs(root);
  const { data } = useQuery({ ...fileEntriesOptions(root, "", showIgnored), enabled: false });
  return data?.root.branch || null;
}

/** The Files window's view model: its project's catalog standing, roots, open file and tabs. */
export function useFilesAppWindow(workspaceId: string, explicitComputerId?: ComputerId) {
  const locale = useLocale();

  const computerId = useCurrentComputerId(explicitComputerId);
  const workspaces = useWorkspaces({ computerId });
  const archived = useArchivedWorkspaces({ computerId });
  const worktrees = useWorktrees(workspaceId, { computerId });
  const checkoutBranch = useCheckoutBranch(workspaceId, computerId);
  const place = useFilesAppPlace(workspaceId, computerId);
  const workspace = [...(workspaces.data ?? []), ...(archived.data ?? [])].find(
    candidate => candidate.id === workspaceId
  );
  return {
    status: filesAppProjectStatus(workspaceId, {
      active: workspaces.data,
      archived: archived.data,
    }),
    projects: filesSwitcherProjects(workspaces.data),
    workspaceName: workspace?.name ?? workspaceId,
    rootOptions: filesAppRootOptions(worktrees.data?.worktrees, checkoutBranch, locale),
    place,
  };
}
