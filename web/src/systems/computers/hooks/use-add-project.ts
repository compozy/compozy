import { useMutation, useMutationState, useQueryClient } from "@tanstack/react-query";

import { workspaceKeys } from "@/systems/workspace";

import { addComputerProject } from "../adapters/computer-projects-api";
import type { AddProjectState } from "../lib/computer-projects";
import { computerRegistryKeys } from "../lib/query-keys";
import type { AddComputerProjectResponse } from "../types";

interface AddProjectInput {
  computerId: string;
  workspaceId: string;
}

interface AddProjectRecord {
  input: AddProjectInput | undefined;
  state: AddProjectState;
}

const IDLE: AddProjectState = { status: "idle" };

/**
 * Adds a project of this computer to another one. A clone can take minutes, so the mutation cache
 * keeps its state: New session and the computer details show the same progress, also after one of
 * them closes.
 */
export function useAddProject() {
  const queryClient = useQueryClient();
  const mutationKey = computerRegistryKeys.addProject();

  const { mutate } = useMutation({
    mutationKey,
    mutationFn: ({ computerId, workspaceId }: AddProjectInput) =>
      addComputerProject(computerId, workspaceId),
    // The action ends after the new reads, so a row never offers a project that was just added. A
    // failure reads again too, because the computer can have the project after a lost answer.
    onSettled: (_data, _error, { computerId }) =>
      Promise.all([
        queryClient.invalidateQueries({ queryKey: workspaceKeys.forComputer(computerId).all }),
        queryClient.invalidateQueries({ queryKey: computerRegistryKeys.placements() }),
      ]),
  });

  const records = useMutationState<AddProjectRecord>({
    filters: { mutationKey, exact: true },
    select: ({ state }) => ({
      input: state.variables as AddProjectInput | undefined,
      state: addProjectState(
        state.status,
        state.data as AddComputerProjectResponse | undefined,
        state.error
      ),
    }),
  });

  return {
    addProject: (computerId: string, workspaceId: string) => mutate({ computerId, workspaceId }),
    /** The state of the last action for this project on this computer. */
    stateOf: (computerId: string, workspaceId: string): AddProjectState =>
      records
        .filter(
          ({ input }) => input?.computerId === computerId && input.workspaceId === workspaceId
        )
        .at(-1)?.state ?? IDLE,
  };
}

function addProjectState(
  status: "idle" | "pending" | "success" | "error",
  data: AddComputerProjectResponse | undefined,
  error: Error | null
): AddProjectState {
  if (status === "pending") return { status: "adding" };
  if (status === "error") return { status: "failed", message: error?.message ?? "" };
  if (status === "success" && data) return { status: "added", project: data };
  return IDLE;
}
