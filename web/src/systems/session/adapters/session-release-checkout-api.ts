import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import { apiClientFor, apiRequestFailed, type ComputerId } from "@/lib/api-client";
import type { OperationResponse } from "@/lib/api-contract";

import { SessionMoveApiError, throwSessionMoveError } from "./session-move-api";

/**
 * The removal preview of a worktree that a moved copy kept: the files that differ from the moved
 * state, the ignored items deleted with it, and the digest that guards the removal.
 */
export type SessionReleaseCheckoutPreview = OperationResponse<"previewReleaseCheckout", 200>;
export type SessionReleaseCheckoutResponse = OperationResponse<"releaseCheckout", 200>;

/**
 * The fresh preview that `409 release_preview_stale` carries, from the release route or from a
 * move start with `release_retained`. Null for any other failure.
 */
export function releaseCheckoutStalePreview(error: unknown): SessionReleaseCheckoutPreview | null {
  if (!(error instanceof SessionMoveApiError) || error.code !== "release_preview_stale") {
    return null;
  }
  const preview = error.detail?.preview;
  return preview && preview.preview_digest !== "" ? preview : null;
}

function requireReleaseData<T>(data: T | undefined, response: Response, fallback: string): T {
  if (data === undefined) {
    throw new SessionMoveApiError(
      m.session_api_fallback_empty_response({ fallback }, { locale: getLocale() }),
      response.status,
      null
    );
  }
  return data;
}

/**
 * Reads the removal preview on the computer that keeps the worktree. A remote computer answers
 * through the controller's `/c/{computer}` bridge.
 */
export async function fetchReleaseCheckoutPreview(
  sessionId: string,
  computerId?: ComputerId,
  signal?: AbortSignal
): Promise<SessionReleaseCheckoutPreview> {
  const fallback = m.session_api_couldnt_read_the_worktree({}, { locale: getLocale() });
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/sessions/{session_id}/release-checkout/preview",
    { params: { path: { session_id: sessionId } }, signal }
  );
  if (apiRequestFailed(response, error)) throwSessionMoveError(response, error, fallback);
  return requireReleaseData(data, response, fallback);
}

/**
 * Removes the kept worktree with the digest of the reviewed preview. A worktree that changed
 * after the review answers `409 release_preview_stale` with the fresh preview.
 */
export async function releaseCheckout(
  sessionId: string,
  previewDigest: string,
  computerId?: ComputerId,
  signal?: AbortSignal
): Promise<SessionReleaseCheckoutResponse> {
  const fallback = m.session_api_couldnt_remove_the_worktree({}, { locale: getLocale() });
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/sessions/{session_id}/release-checkout",
    { params: { path: { session_id: sessionId } }, body: { preview_digest: previewDigest }, signal }
  );
  if (apiRequestFailed(response, error)) throwSessionMoveError(response, error, fallback);
  return requireReleaseData(data, response, fallback);
}
