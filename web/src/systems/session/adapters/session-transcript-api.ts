import { sessionStreamQuery, type SessionStreamCursor } from "@compozy/client-core";
import * as cards from "@compozy/i18n/messages/transcript_cards";
import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import {
  apiClientFor,
  apiRequestFailed,
  computerApiPath,
  requireResponseData,
  type ComputerId,
} from "@/lib/api-client";

import { normalizeTranscriptEntries } from "../lib/message-schemas";
import type { NormalizedSessionTranscriptResponse, SessionTranscriptQuery } from "../types";
import { throwSessionRequestError } from "./session-api-errors";
import { sessionWorkspacePath } from "./session-workspace-path";

/** The pages and the live frames hold a reference to each tool image, not its bytes. */
const TOOL_IMAGES = "reference";

export function buildSessionStreamUrl(
  workspaceId: string,
  id: string,
  cursor: SessionStreamCursor = {},
  computerId?: ComputerId,
  mode: { tool_details?: "reference" } = {}
): string {
  const path = `/api/workspaces/${encodeURIComponent(workspaceId)}/sessions/${encodeURIComponent(id)}/stream`;
  const params = new URLSearchParams({
    tool_images: TOOL_IMAGES,
    parts_patch: "true",
    ...mode,
    ...sessionStreamQuery(cursor),
  });
  return computerApiPath(computerId, `${path}?${params.toString()}`);
}

export async function fetchSessionTranscript(
  workspaceId: string,
  id: string,
  query: SessionTranscriptQuery = {},
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<NormalizedSessionTranscriptResponse> {
  const client = apiClientFor(computerId);
  const pageQuery: SessionTranscriptQuery = { ...query, tool_images: TOOL_IMAGES };
  const { data, error, response } =
    workspaceId === ""
      ? await client.GET("/api/sessions/{session_id}/transcript", {
          params: { path: { session_id: id }, query: { ...pageQuery, all_profiles: true } },
          signal,
        })
      : await client.GET("/api/workspaces/{workspace_id}/sessions/{session_id}/transcript", {
          params: {
            path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id },
            query: pageQuery,
          },
          signal,
        });
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_fetch_session_transcript_id({ id }, { locale: getLocale() }),
      id
    );
  }

  const payload = requireResponseData(
    data,
    response,
    m.session_api_failed_to_fetch_session_transcript_id({ id }, { locale: getLocale() })
  );
  return { ...payload, entries: await normalizeTranscriptEntries(payload.entries) };
}

/**
 * A bounded page of a derived child's source transcript through the derive cut,
 * tail first (#1885). `id` is the child; the daemon resolves the source, its
 * scope and the cut, and answers 404 `inherited_transcript_unavailable` once the
 * source is gone, archived, moved, rewound or cleared.
 */
export async function fetchSessionInheritedTranscript(
  workspaceId: string,
  id: string,
  query: Omit<SessionTranscriptQuery, "tool_details"> = {},
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<NormalizedSessionTranscriptResponse> {
  const fallback = m.session_api_failed_to_fetch_the_inherited_transcript_of_session(
    { id },
    { locale: getLocale() }
  );
  const pageQuery = { ...query, tool_images: TOOL_IMAGES } as const;
  const { data, error, response } =
    workspaceId === ""
      ? await apiClientFor(computerId).GET("/api/sessions/{session_id}/transcript/inherited", {
          params: { path: { session_id: id }, query: { ...pageQuery, all_profiles: true } },
          signal,
        })
      : await apiClientFor(computerId).GET(
          "/api/workspaces/{workspace_id}/sessions/{session_id}/transcript/inherited",
          {
            params: {
              path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id },
              query: pageQuery,
            },
            signal,
          }
        );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(response, error, fallback, id);
  }

  const payload = requireResponseData(data, response, fallback);
  return { ...payload, entries: await normalizeTranscriptEntries(payload.entries) };
}

/** An entry and a tool call together identify one result. A call ID can occur in several entries. */
export async function fetchSessionToolDetail(
  workspaceId: string,
  sessionId: string,
  entryId: string,
  toolCallId: string,
  profile: string,
  signal: AbortSignal,
  computerId: ComputerId
) {
  const client = apiClientFor(computerId);
  const path = { session_id: sessionId, tool_call_id: toolCallId };
  const query = {
    entry_id: entryId,
    tool_images: TOOL_IMAGES,
    ...(profile ? { profile } : workspaceId === "" ? { all_profiles: true } : {}),
  } as const;
  const fallback = cards.transcript_cards_couldnt_load_tool_details({}, { locale: getLocale() });
  const { data, error, response } =
    workspaceId === ""
      ? await client.GET("/api/sessions/{session_id}/transcript/tools/{tool_call_id}", {
          params: { path, query },
          signal,
        })
      : await client.GET(
          "/api/workspaces/{workspace_id}/sessions/{session_id}/transcript/tools/{tool_call_id}",
          {
            params: { path: { ...path, workspace_id: sessionWorkspacePath(workspaceId) }, query },
            signal,
          }
        );
  if (apiRequestFailed(response, error))
    throwSessionRequestError(response, error, fallback, sessionId);
  return requireResponseData(data, response, fallback);
}
