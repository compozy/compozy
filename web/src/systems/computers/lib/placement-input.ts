import { isRemoteComputerId } from "@/lib/computer-scope";

import type { ComputerPlacementRequest } from "../types";

/** Each value of a session draft that can change the computer that Auto selects. */
export interface ComputerPlacementInput {
  workspace: string;
  /** The computer that owns `workspace`. This computer when absent. */
  projectComputerId?: string;
  /** The profile that the create uses. It scopes the agents and the accounts. */
  profile?: string | null;
  agentName?: string;
  runtime?: { provider: string; model: string } | null;
  /** An existing worktree. */
  worktree?: string;
  /** A worktree that the create makes on the selected computer. */
  newWorktree?: { name: string } | null;
  folderId?: string;
  parentSessionId?: string;
}

function trimmed(value: string | null | undefined): string | undefined {
  const text = value?.trim();
  return text ? text : undefined;
}

/**
 * Builds the placement fields of a session. The preview sends the result as its body, and the
 * create spreads the same result into its body, so both ask the same question.
 */
export function computerPlacementRequest(input: ComputerPlacementInput): ComputerPlacementRequest {
  const projectComputerId = trimmed(input.projectComputerId);
  const agentName = trimmed(input.agentName);
  const worktree = trimmed(input.worktree);
  const newWorktreeName = trimmed(input.newWorktree?.name);
  const folderId = trimmed(input.folderId);
  const parentSessionId = trimmed(input.parentSessionId);
  const provider = trimmed(input.runtime?.provider);
  const model = trimmed(input.runtime?.model);

  return {
    workspace: input.workspace.trim(),
    ...(projectComputerId && isRemoteComputerId(projectComputerId)
      ? { project_computer_id: projectComputerId }
      : {}),
    ...(agentName ? { agent_name: agentName } : {}),
    ...(provider && model ? { placement_runtime: { provider, model } } : {}),
    ...(worktree ? { worktree } : {}),
    ...(input.newWorktree
      ? { new_worktree: newWorktreeName ? { name: newWorktreeName } : {} }
      : {}),
    ...(folderId ? { folder_id: folderId } : {}),
    ...(parentSessionId ? { parent_session_id: parentSessionId } : {}),
  };
}
