import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import type { ComputerId } from "@/lib/computer-scope";
import { apiClientFor, apiRequestFailed, requireResponseData } from "@/lib/api-client";
import type { OperationQuery, OperationResponse } from "@/lib/api-contract";

import {
  isSessionUnavailable,
  SessionApiError,
  throwSessionRequestError,
} from "./session-api-errors";
import type { SessionProcessPolicy } from "./session-processes-api";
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
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_fetch_subagents({}, { locale: getLocale() }),
      sessionId
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_fetch_subagents({}, { locale: getLocale() })
  );
}

/** The session delete answers the subagent route applies with the row, in one commit. */
export interface SubagentDeleteOptions {
  /** Also delete the descendants of the subagent's child session. */
  withChildren?: boolean;
  /** Keep (the daemon default) or terminate the processes the child session left running. */
  processes?: SessionProcessPolicy;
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
  computerId?: ComputerId,
  options: SubagentDeleteOptions = {}
): Promise<void> {
  const { error, response } = await apiClientFor(computerId).DELETE(
    "/api/workspaces/{workspace_id}/subagents/{subagent_id}",
    {
      params: {
        path: { workspace_id: sessionWorkspacePath(workspaceId), subagent_id: subagentId },
        query: {
          profile,
          ...(options.withChildren ? { with_children: true } : {}),
          ...(options.processes ? { processes: options.processes } : {}),
        },
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_delete_subagent_subagent_id(
        { subagent_id: subagentId },
        { locale: getLocale() }
      )
    );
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
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_stop_subagent_subagent_id(
        { subagent_id: subagentId },
        { locale: getLocale() }
      )
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_stop_subagent_subagent_id(
      { subagent_id: subagentId },
      { locale: getLocale() }
    )
  );
}

/**
 * Asks the other computer to send the commits and files that did not come back. The daemon answers
 * at once with the parts as pending, and refuses it after the last day (409 `return_expired`).
 */
export async function returnSubagent(
  workspaceId: string,
  subagentId: string,
  profile: string,
  computerId?: ComputerId
): Promise<SubagentPayload> {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/workspaces/{workspace_id}/subagents/{subagent_id}/return",
    {
      params: {
        path: { workspace_id: sessionWorkspacePath(workspaceId), subagent_id: subagentId },
        query: { profile },
      },
    }
  );
  const fallback = m.session_api_failed_to_return_subagent_subagent_id(
    { subagent_id: subagentId },
    { locale: getLocale() }
  );
  if (apiRequestFailed(response, error)) throwSessionRequestError(response, error, fallback);
  return requireResponseData(data, response, fallback);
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
  computerId?: ComputerId,
  signal?: AbortSignal
): Promise<SubagentActionResponse> {
  const { data, error, response } = await apiClientFor(computerId).POST(route, {
    params: {
      path: { workspace_id: sessionWorkspacePath(workspaceId), subagent_id: subagentId },
      query: { profile },
    },
    signal,
  });
  const fallback = m.session_api_failed_to_verb_subagent_subagent_id(
    {
      verb:
        verb === "archive"
          ? m.session_api_archive({}, { locale: getLocale() })
          : m.session_api_unarchive({}, { locale: getLocale() }),
      subagent_id: subagentId,
    },
    { locale: getLocale() }
  );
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
  computerId?: ComputerId,
  signal?: AbortSignal
): Promise<SubagentActionResponse> {
  return postSubagentLifecycle(
    "/api/workspaces/{workspace_id}/subagents/{subagent_id}/archive",
    "archive",
    workspaceId,
    subagentId,
    profile,
    computerId,
    signal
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
  computerId?: ComputerId,
  signal?: AbortSignal
): Promise<SubagentActionResponse> {
  return postSubagentLifecycle(
    "/api/workspaces/{workspace_id}/subagents/{subagent_id}/unarchive",
    "unarchive",
    workspaceId,
    subagentId,
    profile,
    computerId,
    signal
  );
}

/** Renames a delegated subagent: the roster title and the child session name change together. */
export async function renameSubagent(
  workspaceId: string,
  subagentId: string,
  profile: string,
  title: string,
  computerId?: ComputerId,
  signal?: AbortSignal
): Promise<SubagentActionResponse> {
  const { data, error, response } = await apiClientFor(computerId).PATCH(
    "/api/workspaces/{workspace_id}/subagents/{subagent_id}",
    {
      params: {
        path: { workspace_id: sessionWorkspacePath(workspaceId), subagent_id: subagentId },
        query: { profile },
      },
      body: { title },
      signal,
    }
  );
  const fallback = m.session_api_failed_to_rename_subagent_subagent_id(
    { subagent_id: subagentId },
    { locale: getLocale() }
  );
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
  computerId?: ComputerId,
  signal?: AbortSignal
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
      signal,
      computerId
    );
    const match = page.subagents.find(row => row.child_session_id === childSessionId);
    if (match) return match;
    cursor = page.next_cursor || undefined;
  } while (cursor);
  return null;
}

// The row a failed delete resolved, by child session, so a retry reuses it without a roster read.
const resolvedRows = new Map<string, string>();

/** The daemon no longer holds the roster row (`404 subagent_not_found`). */
export const isSubagentRowGone = (error: unknown) =>
  error instanceof SessionApiError && error.status === 404 && error.code === "subagent_not_found";

/** Deletes a resolved row and remembers it only while a retry can still delete it. */
async function deleteResolvedRow(
  key: string,
  subagentId: string,
  request: Parameters<typeof deleteSubagent>
): Promise<void> {
  try {
    await deleteSubagent(...request);
    resolvedRows.delete(key);
  } catch (error) {
    if (isSubagentRowGone(error)) resolvedRows.delete(key);
    else resolvedRows.set(key, subagentId);
    throw error;
  }
}

/**
 * Deletes a subagent's child session through its roster row, so the row leaves with it. The
 * confirmed tree and process answers ride the same request, and the daemon commits the child and
 * the row together. Resolves `false` when no delegated row names that child, or when the parent
 * is gone (its roster read answers 404); the caller then deletes the session itself.
 */
export async function deleteSubagentOfChildSession(
  workspaceId: string,
  parentSessionId: string,
  childSessionId: string,
  profile: string,
  computerId?: ComputerId,
  options: SubagentDeleteOptions = {},
  signal?: AbortSignal
): Promise<boolean> {
  const key = JSON.stringify([computerId ?? null, workspaceId, childSessionId]);
  const remembered = resolvedRows.get(key);
  if (remembered) {
    try {
      await deleteResolvedRow(key, remembered, [
        workspaceId,
        remembered,
        profile,
        signal,
        computerId,
        options,
      ]);
      return true;
    } catch (error) {
      // A row deleted elsewhere since the last try: resolve the child again below.
      if (!isSubagentRowGone(error)) throw error;
    }
  }
  const row = await findSubagentForChildSession(
    workspaceId,
    parentSessionId,
    childSessionId,
    computerId,
    signal
  ).catch((error: unknown) => {
    // A deleted parent took its roster with it: the child session has no row left.
    if (isSessionUnavailable(error)) return null;
    throw error;
  });
  if (!row) return false;
  await deleteResolvedRow(key, row.subagent_id, [
    workspaceId,
    row.subagent_id,
    profile,
    signal,
    computerId,
    options,
  ]);
  return true;
}
