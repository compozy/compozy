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

export interface SessionStreamCursor {
  afterSequence?: number;
  epoch?: number;
  generation?: number;
  limit?: number;
}

export function buildSessionStreamUrl(
  workspaceId: string,
  id: string,
  cursor: SessionStreamCursor = {},
  computerId?: ComputerId
): string {
  const path = `/api/workspaces/${encodeURIComponent(workspaceId)}/sessions/${encodeURIComponent(id)}/stream`;
  const params = new URLSearchParams({ frames: "transcript" });
  if (cursor.afterSequence !== undefined && cursor.afterSequence > 0) {
    params.set("after_sequence", String(cursor.afterSequence));
  }
  if (cursor.epoch !== undefined) {
    params.set("epoch", String(cursor.epoch));
  }
  if (cursor.generation !== undefined) {
    params.set("generation", String(cursor.generation));
  }
  if (cursor.limit !== undefined) {
    params.set("limit", String(cursor.limit));
  }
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
  const { data, error, response } =
    workspaceId === ""
      ? await client.GET("/api/sessions/{session_id}/transcript", {
          params: { path: { session_id: id }, query: { ...query, all_profiles: true } },
          signal,
        })
      : await client.GET("/api/workspaces/{workspace_id}/sessions/{session_id}/transcript", {
          params: {
            path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id },
            query: Object.keys(query).length > 0 ? query : undefined,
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
  query: SessionTranscriptQuery = {},
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<NormalizedSessionTranscriptResponse> {
  const fallback = m.session_api_failed_to_fetch_the_inherited_transcript_of_session(
    { id },
    { locale: getLocale() }
  );
  const { data, error, response } =
    workspaceId === ""
      ? await apiClientFor(computerId).GET("/api/sessions/{session_id}/transcript/inherited", {
          params: { path: { session_id: id }, query: { ...query, all_profiles: true } },
          signal,
        })
      : await apiClientFor(computerId).GET(
          "/api/workspaces/{workspace_id}/sessions/{session_id}/transcript/inherited",
          {
            params: {
              path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id },
              query: Object.keys(query).length > 0 ? query : undefined,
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
