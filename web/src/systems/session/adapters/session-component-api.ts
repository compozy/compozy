import {
  apiClientFor,
  apiRequestFailed,
  requireResponseData,
  type ComputerId,
} from "@/lib/api-client";

import type { components } from "@compozy/client";
import { throwSessionRequestError } from "./session-api-errors";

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
  const fallback = `Failed to load the component library of session "${sessionId}"`;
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
  const fallback = `Failed to resolve a component of session "${sessionId}"`;
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(response, error, fallback, sessionId);
  }
  return requireResponseData(data, response, fallback).record;
}
