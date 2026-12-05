import type { ComputerId } from "@/lib/computer-scope";
import { apiClientFor, apiRequestFailed, requireResponseData } from "@/lib/api-client";
import type { OperationQuery, OperationResponse } from "@/lib/api-contract";

import { isSessionUnavailable, throwSessionRequestError } from "./session-api-errors";
import { sessionWorkspacePath } from "./session-workspace-path";

export type SubagentListQuery = Omit<
  OperationQuery<"listSessionSubagents">,
  "profile" | "all_profiles"
>;
export type SubagentListResponse = OperationResponse<"listSessionSubagents", 200>;
export type SubagentPayload = SubagentListResponse["subagents"][number];

export type SubagentWorktreePayload = NonNullable<SubagentPayload["worktree"]>;
export type SubagentCancelResponse = OperationResponse<"cancelSubagent", 202>;

/** Reads one page of direct subagents across authorized profiles, newest first. */
export async function fetchSessionSubagents(
  workspaceId: string,
  sessionId: string,
  query: SubagentListQuery = {},
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SubagentListResponse> {
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/subagents",
    {
      params: {
        path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: sessionId },
        query: { all_profiles: true, ...query },
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(response, error, "Failed to fetch subagents", sessionId);
  }
  return requireResponseData(data, response, "Failed to fetch subagents");
}

/**
 * Permanently removes a delegated subagent and its child session in the parent's
 * profile. A provider-native row is refused (409 `subagent_not_deletable`).
 */
export async function deleteSubagent(
  workspaceId: string,
  subagentId: string,
  profile: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<void> {
  const { error, response } = await apiClientFor(computerId).DELETE(
    "/api/workspaces/{workspace_id}/subagents/{subagent_id}",
    {
      params: {
        path: { workspace_id: sessionWorkspacePath(workspaceId), subagent_id: subagentId },
        query: { profile },
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(response, error, `Failed to delete subagent "${subagentId}"`);
  }
}

/** Cancels a delegated subagent in its parent's profile; the daemon settles it asynchronously. */
export async function cancelSubagent(
  workspaceId: string,
  subagentId: string,
  profile: string,
  reason = "",
  computerId?: ComputerId
): Promise<SubagentCancelResponse> {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/workspaces/{workspace_id}/subagents/{subagent_id}/cancel",
    {
      params: {
        path: { workspace_id: sessionWorkspacePath(workspaceId), subagent_id: subagentId },
        query: { profile },
      },
      body: { reason },
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(response, error, `Failed to stop subagent "${subagentId}"`);
  }
  return requireResponseData(data, response, `Failed to stop subagent "${subagentId}"`);
}

export type SubagentActionResponse = OperationResponse<"archiveSubagent", 200>;

type SubagentLifecycleRoute =
  | "/api/workspaces/{workspace_id}/subagents/{subagent_id}/archive"
  | "/api/workspaces/{workspace_id}/subagents/{subagent_id}/unarchive";

async function postSubagentLifecycle(
  route: SubagentLifecycleRoute,
  verb: "archive" | "unarchive",
  workspaceId: string,
  subagentId: string,
  profile: string,
  computerId?: ComputerId
): Promise<SubagentActionResponse> {
  const { data, error, response } = await apiClientFor(computerId).POST(route, {
    params: {
      path: { workspace_id: sessionWorkspacePath(workspaceId), subagent_id: subagentId },
      query: { profile },
    },
  });
  const fallback = `Failed to ${verb} subagent "${subagentId}"`;
  if (apiRequestFailed(response, error)) throwSessionRequestError(response, error, fallback);
  return requireResponseData(data, response, fallback);
}

/**
 * Archives a settled delegated subagent and its child session in the parent's profile.
 * A live row is refused (409 `subagent_archive_requires_settled`).
 */
export function archiveSubagent(
  workspaceId: string,
  subagentId: string,
  profile: string,
  computerId?: ComputerId
): Promise<SubagentActionResponse> {
  return postSubagentLifecycle(
    "/api/workspaces/{workspace_id}/subagents/{subagent_id}/archive",
    "archive",
    workspaceId,
    subagentId,
    profile,
    computerId
  );
}

/**
 * Restores an archived subagent. The daemon refuses it while the parent stays archived
 * (409 `subagent_unarchive_parent_archived`).
 */
export function unarchiveSubagent(
  workspaceId: string,
  subagentId: string,
  profile: string,
  computerId?: ComputerId
): Promise<SubagentActionResponse> {
  return postSubagentLifecycle(
    "/api/workspaces/{workspace_id}/subagents/{subagent_id}/unarchive",
    "unarchive",
    workspaceId,
    subagentId,
    profile,
    computerId
  );
}

/** Renames a delegated subagent: the roster title and the child session name change together. */
export async function renameSubagent(
  workspaceId: string,
  subagentId: string,
  profile: string,
  title: string,
  computerId?: ComputerId
): Promise<SubagentActionResponse> {
  const { data, error, response } = await apiClientFor(computerId).PATCH(
    "/api/workspaces/{workspace_id}/subagents/{subagent_id}",
    {
      params: {
        path: { workspace_id: sessionWorkspacePath(workspaceId), subagent_id: subagentId },
        query: { profile },
      },
      body: { title },
    }
  );
  const fallback = `Failed to rename subagent "${subagentId}"`;
  if (apiRequestFailed(response, error)) throwSessionRequestError(response, error, fallback);
  return requireResponseData(data, response, fallback);
}

/**
 * Finds the delegated roster row whose child session is `childSessionId`, paging the
 * parent's roster across profiles (archived rows included). `null` when no row names that child.
 */
export async function findSubagentForChildSession(
  workspaceId: string,
  parentSessionId: string,
  childSessionId: string,
  computerId?: ComputerId
): Promise<SubagentPayload | null> {
  let cursor: string | undefined;
  do {
    const page = await fetchSessionSubagents(
      workspaceId,
      parentSessionId,
      {
        origin: "delegated",
        archived: "include",
        limit: 200,
        ...(cursor ? { cursor } : {}),
      },
      undefined,
      computerId
    );
    const match = page.subagents.find(row => row.child_session_id === childSessionId);
    if (match) return match;
    cursor = page.next_cursor || undefined;
  } while (cursor);
  return null;
}

/**
 * Deletes a subagent's child session through its roster row, so the row leaves with it.
 * Resolves `false` when no delegated row names that child, or when the parent is gone (its
 * roster read answers 404); the caller then deletes the session itself. `deleteChildFirst`
 * removes the child on another route before the row goes (the row route takes no tree or
 * process answer).
 */
export async function deleteSubagentOfChildSession(
  workspaceId: string,
  parentSessionId: string,
  childSessionId: string,
  profile: string,
  computerId?: ComputerId,
  deleteChildFirst?: () => Promise<unknown>
): Promise<boolean> {
  const row = await findSubagentForChildSession(
    workspaceId,
    parentSessionId,
    childSessionId,
    computerId
  ).catch((error: unknown) => {
    // A deleted parent took its roster with it: the child session has no row left.
    if (isSessionUnavailable(error)) return null;
    throw error;
  });
  if (!row) return false;
  await deleteChildFirst?.();
  await deleteSubagent(workspaceId, row.subagent_id, profile, undefined, computerId);
  return true;
}
