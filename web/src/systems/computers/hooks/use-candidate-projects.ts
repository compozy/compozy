import { useQuery } from "@tanstack/react-query";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import { projectIdentitiesOptions } from "@/systems/workspace";

import { canAddProjects } from "../lib/computer-projects";
import type { PlacementCandidateView } from "../lib/placement-candidates";
import type { ComputerPayload } from "../types";
import { useAddProject } from "./use-add-project";

/**
 * Lets Auto add the project to each candidate that does not have it, and try a failed action again.
 * `workspaceId` is the project on this computer, or null when this computer does not have it.
 */
export function useCandidateProjects(
  candidates: readonly PlacementCandidateView[],
  computers: readonly Pick<ComputerPayload, "id" | "enabled" | "status" | "scopes">[],
  workspaceId: string | null
) {
  const { addProject, stateOf } = useAddProject();

  const targets = new Set<string>();
  if (workspaceId) {
    const byId = new Map(computers.map(computer => [computer.id, computer]));
    for (const { id, state } of candidates) {
      const computer = byId.get(id);
      // A failed action can leave the project there, so its message and another try stay.
      const { status } = stateOf(id, workspaceId);
      const open = state === "project_not_found" || status === "failed" || status === "adding";
      if (open && computer && canAddProjects(computer)) targets.add(id);
    }
  }
  const projects = useQuery(projectIdentitiesOptions(LOCAL_COMPUTER_ID, targets.size > 0));
  const hasOrigin = projects.data?.some(item => item.id === workspaceId && item.repository_key);

  return {
    candidates:
      workspaceId && hasOrigin
        ? candidates.map(candidate =>
            targets.has(candidate.id)
              ? { ...candidate, addProject: stateOf(candidate.id, workspaceId) }
              : candidate
          )
        : candidates,
    onAddProject: (computerId: string) => {
      if (workspaceId) addProject(computerId, workspaceId);
    },
  };
}
