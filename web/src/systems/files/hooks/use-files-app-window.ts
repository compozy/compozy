import { useLocale } from "@compozy/i18n/react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import type { ComputerId } from "@/lib/computer-scope";
import { useArchivedWorkspaces, useWorkspaces, useWorktrees } from "@/systems/workspace";

import {
  filesAppProjectStatus,
  filesAppRootOptions,
  filesSwitcherProjects,
} from "../lib/files-app-roots";
import { useFilesAppPlace } from "./use-files-app-place";

/** The Files window's view model: its project's catalog standing, roots, open file and tabs. */
export function useFilesAppWindow(workspaceId: string, explicitComputerId?: ComputerId) {
  const locale = useLocale();

  const computerId = useCurrentComputerId(explicitComputerId);
  const workspaces = useWorkspaces({ computerId });
  const archived = useArchivedWorkspaces({ computerId });
  const worktrees = useWorktrees(workspaceId, { computerId });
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
    rootOptions: filesAppRootOptions(worktrees.data?.worktrees, locale),
    place,
  };
}
