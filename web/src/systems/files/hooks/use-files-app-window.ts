import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import type { ComputerId } from "@/lib/computer-scope";
import { useArchivedWorkspaces, useWorkspaces, useWorktrees } from "@/systems/workspace";

import {
  filesAppProjectStatus,
  filesAppRootOptions,
  filesSwitcherProjects,
} from "../lib/files-app-roots";
import {
  fileViewerTarget,
  type FileViewerTarget,
  type ViewerFindSeed,
} from "../lib/file-viewer-target";
import { useFilesAppPlace } from "./use-files-app-place";

/** The Files window's view model: its project's catalog standing, roots, and open file. */
export function useFilesAppWindow(workspaceId: string, explicitComputerId?: ComputerId) {
  const locale = useLocale();

  const computerId = useCurrentComputerId(explicitComputerId);
  const workspaces = useWorkspaces({ computerId });
  const archived = useArchivedWorkspaces({ computerId });
  const worktrees = useWorktrees(workspaceId, { computerId });
  const place = useFilesAppPlace(workspaceId, computerId);
  const placeTarget = () =>
    place.requestTarget ?? (place.path ? fileViewerTarget(place.path) : null);
  const [target, setTarget] = useState<FileViewerTarget | null>(placeTarget);
  // Another surface asked for a place (US-002.AC-6): show its path and line, as a fresh open would.
  const [seenRequest, setSeenRequest] = useState(place.request);
  if (seenRequest !== place.request) {
    setSeenRequest(place.request);
    setTarget(placeTarget());
  }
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
    target,
    // Go to file and Search open at a line, and Search seeds Find in file.
    openFile: (path: string, line?: number, find?: ViewerFindSeed) => {
      place.openPath(path);
      setTarget(fileViewerTarget(path, line, find));
    },
  };
}
