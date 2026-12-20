import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import type { ComputerId } from "@/lib/computer-scope";
import { computerApiPath, daemonFetch } from "@/lib/api-client";

import type { SessionPayload } from "../types";
import {
  SessionApiError,
  SessionNotFoundError,
  throwSessionRequestError,
} from "./session-api-errors";
import {
  isRecoverResponse,
  isSessionRewindResult,
  parseCheckpointsResponse,
  parsePreviewResponse,
} from "./session-rewind-parsers";
import { sessionWorkspacePath } from "./session-workspace-path";

export type SessionRewindFileAction = "modified" | "deleted" | "created";
export type SessionCheckpointFileState = "ready" | "unavailable" | "failed" | "pruned";

export interface SessionRewindRestoredFile {
  path: string;
  action: SessionRewindFileAction;
  mode?: string;
  insertions?: number;
  deletions?: number;
}

export interface SessionRewindConflictingSession {
  session_id: string;
  title: string;
  state: string;
}

export interface SessionCheckpointPayload {
  message_id: string;
  turn_id: string;
  checkpoint_index: number;
  sequence: number;
  created_at: string;
  prompt_preview: string;
  attachment_count: number;
  file_state: SessionCheckpointFileState;
  unavailable_reason: string;
  files_changed: number;
  insertions: number;
  deletions: number;
  checkout_root?: string;
  head_sha?: string;
}

export interface ListSessionCheckpointsParams {
  q?: string;
  limit?: number;
  cursor?: string;
  profile?: string;
}

export interface SessionCheckpointsResponse {
  session_id: string;
  transcript_epoch: number;
  generation: number;
  max_sequence: number;
  rewind_eligible: boolean;
  rewind_ineligible_reason: string;
  file_restore_supported: boolean;
  file_restore_eligible: boolean;
  file_restore_ineligible_reason: string;
  has_hidden_conflicts: boolean;
  conflicting_sessions: SessionRewindConflictingSession[];
  checkpoints: SessionCheckpointPayload[];
  next_cursor: string;
}

export interface SessionRewindPreviewRequest {
  message_id: string;
  files_limit?: number;
  files_cursor?: string;
}

export interface SessionRewindPreviewResponse {
  target_message_id: string;
  target_prompt_preview: string;
  target_attachment_count: number;
  transcript_epoch: number;
  generation: number;
  max_sequence: number;
  discarded_turns: number;
  discarded_messages: number;
  active_turn_running: boolean;
  active_turn_id: string;
  has_open_decision: boolean;
  pending_inputs: number;
  file_restore_eligible: boolean;
  file_restore_ineligible_reason: string;
  has_hidden_conflicts: boolean;
  conflicting_sessions: SessionRewindConflictingSession[];
  head_moved: boolean;
  checkpoint_head_sha?: string;
  current_head_sha?: string;
  restore_plan_digest?: string;
  files_to_restore: SessionRewindRestoredFile[];
  files_next_cursor: string;
  files_truncated: boolean;
  total_files_to_restore: number;
  skipped_paths?: string[];
  checkout_root?: string;
  /** Exact, caller-authorized recovery target exposed by the daemon only for inspectable blocks (`CR-006`). */
  recovery_checkout_root?: string;
  /** Deterministic digest of the pending `recovery_incomplete` records inspected for this checkout (`ARCH-2`). */
  recovery_token?: string;
}

export interface SessionRewindRequest {
  expected_epoch: number;
  expected_generation: number;
  expected_max_sequence: number;
  idempotency_key: string;
  message_id: string;
  restore_files?: boolean;
  expected_restore_plan_digest?: string;
  stop_if_running?: boolean;
  expected_turn_id?: string;
}

export interface SessionRewindResult {
  rewind: {
    draft_text: string;
    transcript_epoch?: number;
    target_message_id?: string;
    archived_from_sequence?: number;
    archived_through_sequence?: number;
    archived_event_count?: number;
    discarded_turns?: number;
    discarded_messages?: number;
    generation?: number;
    max_sequence?: number;
    replayed?: boolean;
    stopped_active_turn?: boolean;
    files_restored?: boolean;
    restore_plan_digest?: string;
    restored_files?: SessionRewindRestoredFile[];
  };
  session: SessionPayload;
}

export interface RecoverCheckoutRewindRequest {
  checkout_root: string;
  acknowledge: true;
  recovery_token: string;
}

export interface RecoverCheckoutRewindResponse {
  recovered: boolean;
  checkout_root: string;
  unpinned_refs: number;
  acknowledged_records?: number;
  acknowledged_recovery_ids?: string[];
  pending_cleanup_refs?: number;
}

/**
 * Authoritative refusal codes that guarantee the daemon committed nothing, so a locked rewind
 * attempt may safely be released and retried with fresh options/key (`_uiux.md` S2).
 */
export const AUTHORITATIVE_REWIND_REFUSAL_CODES: ReadonlySet<string> = new Set([
  "rewind_target_not_found",
  "rewind_target_invalid",
  "rewind_plan_digest_required",
  "rewind_expected_turn_required",
  "remote_scope_required",
  "rewind_managed_session",
  "session_archived",
  "session_moved",
  "rewind_session_busy",
  "rewind_stop_timeout",
  "rewind_pending_inputs",
  "rewind_fence_conflict",
  "rewind_plan_changed",
  "rewind_skipped_path_conflict",
  "rewind_recovery_incomplete",
  "rewind_recovery_changed",
  "rewind_shared_workspace",
  "rewind_files_unavailable",
  "rewind_checkout_mismatch",
  "rewind_checkout_unavailable",
  "rewind_idempotency_conflict",
]);

const AUTHORITATIVE_REFUSAL_STATUSES: ReadonlySet<number> = new Set([400, 403, 404, 409, 422]);

export function isSessionNotFoundRewindError(error: unknown): boolean {
  if (error instanceof SessionNotFoundError) return true;
  return (
    error instanceof SessionApiError &&
    error.status === 404 &&
    (error.code === null || error.code === "session_not_found")
  );
}

/**
 * True only when the daemon authoritatively proved nothing committed:
 * - `rewind_file_restore_failed` with `details.rolled_back === "true"`, or
 * - `rewind_recovery_incomplete` / `rewind_recovery_changed` strictly with HTTP 409, or
 * - `404 session_not_found` (`SessionNotFoundError`) ONLY on a fresh submit (`!hasLockedAttempt`);
 *   when retrying an already-locked ambiguous attempt, 404 alone does not prove the earlier
 *   request never committed so the locked state is preserved conservatively, or
 * - another explicit refusal code paired with a client-refusal HTTP status (400/403/404/409/422).
 *
 * Ambiguous failures (408, 429, network disconnect, or ANY 5xx carrying a normally allowlisted
 * code without confirmed rollback) return false so the caller preserves the immutable attempt
 * and `idempotency_key` (`_uiux.md` S2, CR-003, CR-005).
 */
export function isAuthoritativeRewindRefusal(
  error: unknown,
  options: { hasLockedAttempt?: boolean } = {}
): boolean {
  if (isSessionNotFoundRewindError(error)) {
    return options.hasLockedAttempt !== true;
  }
  if (!(error instanceof SessionApiError)) return false;
  if (error.status === 408 || error.status === 429) return false;
  if (error.code === "rewind_file_restore_failed") {
    return error.details?.rolled_back === "true";
  }
  if (error.code === "rewind_recovery_incomplete" || error.code === "rewind_recovery_changed") {
    return error.status === 409;
  }
  if (!AUTHORITATIVE_REFUSAL_STATUSES.has(error.status)) return false;
  return error.code !== null && AUTHORITATIVE_REWIND_REFUSAL_CODES.has(error.code);
}

function apiUrl(computerId: ComputerId | undefined, path: string): URL {
  return new URL(
    computerApiPath(computerId, path),
    typeof window === "undefined" ? "http://localhost" : window.location.origin
  );
}

/** Lists active durable user checkpoints in reverse chronological order with server-side search. */
export async function listSessionCheckpoints(
  workspaceId: string,
  id: string,
  params: ListSessionCheckpointsParams = {},
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionCheckpointsResponse> {
  const query = new URLSearchParams();
  if (params.q && params.q.trim() !== "") query.set("q", params.q.trim());
  if (params.limit !== undefined) query.set("limit", String(params.limit));
  if (params.cursor && params.cursor.trim() !== "") query.set("cursor", params.cursor.trim());
  if (params.profile && params.profile.trim() !== "") query.set("profile", params.profile.trim());
  const suffix = query.toString() ? `?${query.toString()}` : "";
  const request = new Request(
    apiUrl(
      computerId,
      `/api/workspaces/${encodeURIComponent(sessionWorkspacePath(workspaceId))}/sessions/${encodeURIComponent(id)}/checkpoints${suffix}`
    ),
    { method: "GET", signal }
  );
  const response = await daemonFetch(request);
  if (!response.ok) {
    const error: unknown = await response.json().catch(() => null);
    throwSessionRequestError(
      response,
      error,
      m.session_api_couldnt_load_checkpoints_for_this_session({}, { locale: getLocale() }),
      id
    );
  }
  const payload = parseCheckpointsResponse(await response.json());
  if (!payload) {
    throw new SessionApiError(
      m.session_api_failed_to_list_checkpoints_for_session_id_invalid(
        { id },
        { locale: getLocale() }
      ),
      response.status,
      id
    );
  }
  return payload;
}

/** Previews exact conversation and file impact for rewinding to before `message_id`. */
export async function previewSessionRewind(
  workspaceId: string,
  id: string,
  params: SessionRewindPreviewRequest,
  signal?: AbortSignal,
  computerId?: ComputerId,
  profile?: string
): Promise<SessionRewindPreviewResponse> {
  const suffix = profile?.trim() ? `?${new URLSearchParams({ profile: profile.trim() })}` : "";
  const request = new Request(
    apiUrl(
      computerId,
      `/api/workspaces/${encodeURIComponent(sessionWorkspacePath(workspaceId))}/sessions/${encodeURIComponent(id)}/rewind/preview${suffix}`
    ),
    {
      body: JSON.stringify(params),
      headers: { "Content-Type": "application/json" },
      method: "POST",
      signal,
    }
  );
  const response = await daemonFetch(request);
  if (!response.ok) {
    const error: unknown = await response.json().catch(() => null);
    throwSessionRequestError(
      response,
      error,
      m.session_api_couldnt_preview_rewind_for_this_session({}, { locale: getLocale() }),
      id
    );
  }
  const payload = parsePreviewResponse(await response.json(), {
    paged: Boolean(params.files_cursor?.trim()),
  });
  if (!payload) {
    throw new SessionApiError(
      m.session_api_failed_to_preview_rewind_for_session_id_invalid(
        { id },
        { locale: getLocale() }
      ),
      response.status,
      id
    );
  }
  return payload;
}

/** Rewinds an owner-scoped session using a daemon-issued transcript fence. */
export async function rewindSession(
  workspaceId: string,
  id: string,
  profile: string,
  params: SessionRewindRequest,
  signal: AbortSignal,
  computerId?: ComputerId
): Promise<SessionRewindResult> {
  const request = new Request(
    apiUrl(
      computerId,
      `/api/workspaces/${encodeURIComponent(sessionWorkspacePath(workspaceId))}/sessions/${encodeURIComponent(id)}/rewind?${new URLSearchParams({ profile })}`
    ),
    {
      body: JSON.stringify(params),
      headers: { "Content-Type": "application/json" },
      method: "POST",
      signal,
    }
  );
  const response = await daemonFetch(request);
  if (!response.ok) {
    const error: unknown = await response.json().catch(() => null);
    throwSessionRequestError(
      response,
      error,
      m.session_api_couldnt_rewind_this_session({}, { locale: getLocale() }),
      id
    );
  }

  const payload: unknown = await response.json();
  if (!isSessionRewindResult(payload)) {
    throw new SessionApiError(
      m.session_api_failed_to_rewind_session_id_invalid_response_payload(
        { id },
        { locale: getLocale() }
      ),
      response.status,
      id
    );
  }

  return payload;
}

/** Acknowledges and clears an incomplete checkout rewind recovery block (`_dx.md` §4). */
export async function recoverCheckoutRewind(
  workspaceId: string,
  params: RecoverCheckoutRewindRequest,
  signal?: AbortSignal,
  computerId?: ComputerId,
  profile?: string
): Promise<RecoverCheckoutRewindResponse> {
  const suffix = profile?.trim() ? `?${new URLSearchParams({ profile: profile.trim() })}` : "";
  const request = new Request(
    apiUrl(
      computerId,
      `/api/workspaces/${encodeURIComponent(sessionWorkspacePath(workspaceId))}/checkpoints/recover${suffix}`
    ),
    {
      body: JSON.stringify(params),
      headers: { "Content-Type": "application/json" },
      method: "POST",
      signal,
    }
  );
  const response = await daemonFetch(request);
  if (!response.ok) {
    const error: unknown = await response.json().catch(() => null);
    throwSessionRequestError(
      response,
      error,
      m.session_api_couldnt_recover_this_checkout({}, { locale: getLocale() })
    );
  }

  const payload: unknown = await response.json();
  if (!isRecoverResponse(payload)) {
    throw new SessionApiError(
      m.session_api_failed_to_recover_checkout_rewind_invalid_response_payload(
        {},
        { locale: getLocale() }
      ),
      response.status
    );
  }
  return payload;
}
