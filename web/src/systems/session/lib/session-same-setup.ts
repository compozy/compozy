/**
 * "New session with same setup": a new, empty session that keeps the source session's setup. It
 * carries the project, worktree, agent, folder, profile and runtime, but no conversation. A fork
 * copies the conversation; this action does not.
 */
import type { CreateSessionParams, SessionPayload, SetSessionRuntimeRequest } from "../types";
import { sessionFolderId } from "./session-folders";
import { isUserControllableSession } from "./session-running";

/**
 * The create request for a source's setup, with the profile that owns the source. `folderId` is
 * the folder holding the source now; it defaults to the folder the payload carries.
 */
export function sessionSameSetupCreateRequest(
  source: SessionPayload,
  folderId: string | null = sessionFolderId(source)
): CreateSessionParams & { profile?: string } {
  const workspace = source.workspace_id?.trim() ?? "";
  const worktree = source.worktree_id?.trim() ?? "";
  const profile = source.profile_name?.trim() ?? "";
  return {
    agent_name: source.agent_name,
    // A User session has no project: it starts in User, where worktrees do not exist.
    ...(workspace ? { workspace } : { scope: "user" }),
    ...(workspace && worktree ? { worktree } : {}),
    ...(folderId ? { folder_id: folderId } : {}),
    ...(profile ? { profile } : {}),
  };
}

/**
 * The source's runtime as the next-prompt runtime of the new session: provider, model, reasoning
 * effort and speed. The saved selection wins (the composer shows it until the next prompt), then
 * the bound intent, then the effective runtime. `null` when the source has no runtime to copy; the
 * new session then uses its agent's default. ACP options stay with the source.
 */
export function sessionSameSetupRuntime(
  source: SessionPayload,
  expectedRevision: number
): SetSessionRuntimeRequest | null {
  const runtime =
    source.runtime?.selected ?? source.runtime?.requested ?? source.runtime?.effective ?? null;
  const provider = runtime?.provider?.trim() ?? "";
  if (!runtime || provider === "") return null;
  const model = runtime.model?.trim() ?? "";
  const effort = runtime.reasoning_effort?.trim() ?? "";
  return {
    expected_revision: expectedRevision,
    runtime: {
      provider,
      ...(model ? { model } : {}),
      ...(effort ? { reasoning_effort: effort } : {}),
      ...(runtime.speed ? { speed: runtime.speed } : {}),
    },
  };
}

/**
 * The verb is offered on live user sessions only, like Continue and Fork: never on an archived,
 * subagent, coordinator or system session.
 */
export function sessionSameSetupOffered(session: SessionPayload): boolean {
  return isUserControllableSession(session) && session.archived_at === null;
}
