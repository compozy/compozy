import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import {
  apiClientFor,
  apiRequestFailed,
  computerApiPath,
  requireResponseData,
  type ComputerId,
} from "@/lib/api-client";
import { createStreamEventSource, type StreamEventSource } from "@/lib/ticketed-event-source";

import type { components } from "@compozy/client";
import { throwSessionRequestError } from "./session-api-errors";

export type OpenSessionComponentLiveResponse =
  components["schemas"]["OpenSessionComponentLiveResponse"];
export type SessionComponentLiveFrame = components["schemas"]["SessionComponentLiveFrame"];
export type SessionComponentLiveEventRequest =
  components["schemas"]["SessionComponentLiveEventRequest"];
export type SessionComponentLiveClosedEvent =
  components["schemas"]["SessionComponentLiveClosedEvent"];

/** SSE event names of the live stream. */
export const COMPONENT_LIVE_FRAME_EVENT = "component.live.frame";
export const COMPONENT_LIVE_CLOSED_EVENT = "component.live.closed";

const LIVE_TOKEN_HEADER = "X-Compozy-Live-Token";

/**
 * One live block. A session on a linked computer sets `computerId`, and every live route then
 * runs through `/c/{computer_id}` under `sessions:operate`.
 */
export interface SessionComponentLiveTarget {
  sessionId: string;
  blockId: string;
  profile?: string;
  computerId?: ComputerId;
}

function livePath(target: SessionComponentLiveTarget) {
  return {
    path: { session_id: target.sessionId, block_id: target.blockId },
    ...(target.profile ? { query: { profile: target.profile } } : {}),
  };
}

function liveFailure(target: SessionComponentLiveTarget, verb: string): string {
  return m.session_api_failed_to_verb_the_live_component_block_id(
    {
      verb,
      block_id: target.blockId,
    },
    { locale: getLocale() }
  );
}

/** Opens a live session of a visible block: tokens plus the first frame at the current revision. */
export async function openSessionComponentLive(
  target: SessionComponentLiveTarget,
  signal?: AbortSignal
): Promise<OpenSessionComponentLiveResponse> {
  const { data, error, response } = await apiClientFor(target.computerId).POST(
    "/api/sessions/{session_id}/components/{block_id}/live",
    { params: livePath(target), signal }
  );
  const fallback = liveFailure(target, m.session_api_open({}, { locale: getLocale() }));
  if (apiRequestFailed(response, error)) throwSessionRequestError(response, error, fallback);
  return requireResponseData(data, response, fallback);
}

/** The stream URL: same-origin for a local session, under `/c/{computer_id}` for a remote one. */
export function sessionComponentLiveStreamURL(
  target: SessionComponentLiveTarget,
  viewSession: string,
  streamToken: string
): string {
  const query = new URLSearchParams({ token: streamToken });
  if (target.profile) query.set("profile", target.profile);
  const path =
    `/api/sessions/${encodeURIComponent(target.sessionId)}` +
    `/components/${encodeURIComponent(target.blockId)}` +
    `/live/${encodeURIComponent(viewSession)}/stream?${query.toString()}`;
  return computerApiPath(target.computerId, path);
}

/** Opens the frame stream through the ticketed event source, so a hosted browser adds a ticket. */
export function openSessionComponentLiveStream(
  target: SessionComponentLiveTarget,
  viewSession: string,
  streamToken: string
): StreamEventSource {
  return createStreamEventSource(sessionComponentLiveStreamURL(target, viewSession, streamToken), {
    transport: "websocket",
  });
}

/** Sends one handler event. The reply arrives as a stream frame with `in_reply_to = seq`. */
export async function admitSessionComponentLiveEvent(
  target: SessionComponentLiveTarget,
  viewSession: string,
  liveToken: string,
  body: SessionComponentLiveEventRequest
): Promise<void> {
  const { error, response } = await apiClientFor(target.computerId).POST(
    "/api/sessions/{session_id}/components/{block_id}/live/{view_session}/events",
    {
      params: {
        ...livePath(target),
        path: { session_id: target.sessionId, block_id: target.blockId, view_session: viewSession },
        header: { [LIVE_TOKEN_HEADER]: liveToken },
      },
      body,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      liveFailure(target, m.session_api_update({}, { locale: getLocale() }))
    );
  }
}

/** Closes a live session. A repeated close also succeeds. */
export async function closeSessionComponentLive(
  target: SessionComponentLiveTarget,
  viewSession: string,
  liveToken: string
): Promise<void> {
  const { error, response } = await apiClientFor(target.computerId).DELETE(
    "/api/sessions/{session_id}/components/{block_id}/live/{view_session}",
    {
      params: {
        ...livePath(target),
        path: { session_id: target.sessionId, block_id: target.blockId, view_session: viewSession },
        header: { [LIVE_TOKEN_HEADER]: liveToken },
      },
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      liveFailure(target, m.session_api_close({}, { locale: getLocale() }))
    );
  }
}
