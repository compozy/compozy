import { useQuery } from "@tanstack/react-query";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import { projectIdentitiesOptions } from "@/systems/workspace";

import {
  canAddProjects,
  computerProjectViews,
  type ComputerProjectView,
} from "../lib/computer-projects";
import type { ComputerFixture } from "../lib/remote-computers-types";
import { useAddProject } from "./use-add-project";

export interface ComputerProjectsController {
  /** False for a computer that is offline or that this device cannot change. */
  available: boolean;
  isLoading: boolean;
  error: string | null;
  projects: readonly ComputerProjectView[];
  onAdd: (workspaceId: string) => void;
  onRetryRead: () => void;
}

/** Reads the projects of this computer that another one does not have, and adds them there. */
export function useComputerProjects(
  computer: Pick<ComputerFixture, "id" | "enabled" | "status" | "scopes">
): ComputerProjectsController {
  const connected = canAddProjects(computer);
  const local = useQuery(projectIdentitiesOptions(LOCAL_COMPUTER_ID, connected));
  const remote = useQuery(projectIdentitiesOptions(computer.id, connected));
  const { addProject, stateOf } = useAddProject();

  const failure = local.error ?? remote.error;
  const ready = local.data !== undefined && remote.data !== undefined;
  return {
    // Without a project here, there is nothing to add.
    available: connected && local.data?.length !== 0,
    isLoading: !failure && !ready,
    error: failure?.message ?? null,
    projects:
      !failure && ready
        ? computerProjectViews(local.data, remote.data, id => stateOf(computer.id, id))
        : [],
    onAdd: workspaceId => addProject(computer.id, workspaceId),
    onRetryRead: () => {
      void local.refetch();
      void remote.refetch();
    },
  };
}
