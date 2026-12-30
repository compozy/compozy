import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import {
  apiClient,
  apiClientFor,
  apiErrorCode,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
  type ComputerId,
} from "@/lib/api-client";

import type { components } from "@compozy/client";
import { SessionApiError, throwSessionRequestError } from "./session-api-errors";

export type SessionComponentLibraryResponse =
  components["schemas"]["SessionComponentLibraryResponse"];
export type SessionComponentRecord = components["schemas"]["SessionComponentRecord"];
export type ResolveSessionComponentRequest =
  components["schemas"]["ResolveSessionComponentRequest"];

/**
 * The agent-callable component library of a session: the OpenUI JSON Schema and one descriptor
 * per extension component. A remote session reads it through its computer route.
 */
export async function fetchSessionComponentLibrary(
  sessionId: string,
  profile: string | undefined,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionComponentLibraryResponse> {
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/sessions/{session_id}/components/library",
    {
      params: {
        path: { session_id: sessionId },
        ...(profile ? { query: { profile } } : {}),
      },
      signal,
    }
  );
  const fallback = m.session_api_failed_to_load_the_component_library_of_session(
    {
      session_id: sessionId,
    },
    { locale: getLocale() }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(response, error, fallback, sessionId);
  }
  return requireResponseData(data, response, fallback);
}

/**
 * Resolves one extension node of an `openui` fence. The daemon renders it at most once per
 * `(entry_key, fence_index, node_path)` and persists the result. A refusal throws a
 * `SessionApiError` with the daemon code (`component_extension_inactive`,
 * `component_unknown`, `component_props_invalid`, `component_resolve_limit`).
 */
export async function resolveSessionComponent(
  sessionId: string,
  profile: string | undefined,
  body: ResolveSessionComponentRequest,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionComponentRecord> {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/sessions/{session_id}/components/resolve",
    {
      params: {
        path: { session_id: sessionId },
        ...(profile ? { query: { profile } } : {}),
      },
      body,
      signal,
    }
  );
  const fallback = m.session_api_failed_to_resolve_a_component_of_session_session(
    {
      session_id: sessionId,
    },
    { locale: getLocale() }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(response, error, fallback, sessionId);
  }
  return requireResponseData(data, response, fallback).record;
}

export type SessionComponentActionResult = components["schemas"]["SessionComponentActionResult"];
export type RunSessionComponentActionRequest =
  components["schemas"]["RunSessionComponentActionRequest"];
export type ComponentToolApprovalStatus = components["schemas"]["ToolApprovalStatusResponse"];
export type ComponentToolApprovalDecision =
  components["schemas"]["ResolveToolApprovalRequest"]["decision"];

/**
 * A refused action call. `code` is the daemon code (`component_action_forbidden`,
 * `component_extension_inactive`, …). A 404 keeps its component code instead of reading as a
 * missing session.
 */
function throwComponentActionError(response: Response, error: unknown, fallback: string): never {
  throw new SessionApiError(
    defaultApiErrorMessage(fallback, response, error),
    response.status,
    undefined,
    {
      code: apiErrorCode(error),
    }
  );
}

/** The snapshot action ids the operator can run now on one persisted component block. */
export async function fetchSessionComponentActions(
  sessionId: string,
  blockId: string,
  profile: string | undefined,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<string[]> {
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/sessions/{session_id}/components/{block_id}/actions",
    {
      params: {
        path: { session_id: sessionId, block_id: blockId },
        ...(profile ? { query: { profile } } : {}),
      },
      signal,
    }
  );
  const fallback = m.session_api_failed_to_load_the_actions_of_component_block(
    {
      block_id: blockId,
    },
    { locale: getLocale() }
  );
  if (apiRequestFailed(response, error)) throwComponentActionError(response, error, fallback);
  return requireResponseData(data, response, fallback).available_action_ids;
}

/**
 * Runs one snapshot action through the daemon. The daemon reads the action definition from its
 * stored block; the body only selects the `$active_draft` variant. A `tool` action that needs
 * approval answers `202` with an `approval_id`.
 */
export async function runSessionComponentAction(
  sessionId: string,
  blockId: string,
  actionId: string,
  profile: string | undefined,
  body: RunSessionComponentActionRequest,
  computerId?: ComputerId
): Promise<SessionComponentActionResult> {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/sessions/{session_id}/components/{block_id}/actions/{action_id}",
    {
      params: {
        path: { session_id: sessionId, block_id: blockId, action_id: actionId },
        ...(profile ? { query: { profile } } : {}),
      },
      body,
    }
  );
  const fallback = m.session_api_failed_to_run_the_action_action_id(
    { action_id: actionId },
    { locale: getLocale() }
  );
  if (apiRequestFailed(response, error)) throwComponentActionError(response, error, fallback);
  return requireResponseData(data, response, fallback).result;
}

/** The status of a component tool approval, read on the session's computer. */
export async function fetchComponentToolApproval(
  approvalId: string,
  profile: string | undefined,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<ComponentToolApprovalStatus> {
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/tools/approvals/{id}",
    {
      params: { path: { id: approvalId }, ...(profile ? { query: { profile } } : {}) },
      signal,
    }
  );
  if (response.status === 409 && error?.error === "approval_no_longer_valid") {
    return {
      approval_id: approvalId,
      approval_status:
        "approval_status" in error ? (error.approval_status ?? "approved") : "approved",
      execution_status: "failed",
      error: { code: error.error },
      edited: "edited" in error ? error.edited : undefined,
      decided_by: "decided_by" in error ? error.decided_by : undefined,
    };
  }
  const fallback = m.session_api_failed_to_load_approval({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throwComponentActionError(response, error, fallback);
  return requireResponseData(data, response, fallback);
}

/** Approves or denies a component tool approval on the session's computer. */
export async function resolveComponentToolApproval(
  approvalId: string,
  profile: string | undefined,
  decision: ComponentToolApprovalDecision,
  computerId?: ComputerId
): Promise<ComponentToolApprovalStatus> {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/tools/approvals/{id}/resolve",
    {
      params: { path: { id: approvalId }, ...(profile ? { query: { profile } } : {}) },
      body: { decision },
    }
  );
  const fallback = m.session_api_failed_to_record_approval_decision({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throwComponentActionError(response, error, fallback);
  return requireResponseData(data, response, fallback);
}

/** Render public media through the local daemon, including for a transcript from a peer. */
export async function loadComponentImage(url: string, signal: AbortSignal): Promise<Blob> {
  const { data, response } = await apiClient.POST("/api/session-components/image", {
    body: { url },
    signal,
    parseAs: "blob",
  });
  if (!response.ok || !data)
    throw new Error(m.session_api_cannot_load_the_image({}, { locale: getLocale() }));
  return data;
}
