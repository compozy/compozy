/**
 * Session move routes and fields that sibling slices of `session-machine-handoff` add after the
 * S4 base: S5 (release a kept worktree), S6 (add the project on the target), S7 (writer
 * re-confirm and card dismiss) and S9 (fork code source). Each call or field read sits behind
 * one small function, written against `_dx.md`, so the generated client can replace it in one
 * place when the route lands in the OpenAPI document.
 */
import { computerApiPath, daemonFetch, type ComputerId } from "@/lib/api-client";

import type { ComputerMoveWriterPayload } from "../types";
import {
  SessionMoveApiError,
  throwSessionMoveError,
  type SessionMovePreflightTarget,
  type SessionMoveStatusResponse,
} from "./session-move-api";

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function stringField(record: Record<string, unknown> | null | undefined, key: string): string {
  const value = record?.[key];
  return typeof value === "string" ? value.trim() : "";
}

function numberField(record: Record<string, unknown> | null | undefined, key: string): number {
  const value = record?.[key];
  return typeof value === "number" && Number.isFinite(value) ? value : 0;
}

async function moveJSON(
  path: string,
  init: RequestInit,
  fallback: string
): Promise<Record<string, unknown>> {
  const response = await daemonFetch(path, {
    ...init,
    headers: { "Content-Type": "application/json", ...init.headers },
  });
  const body: unknown = await response.json().catch(() => null);
  if (!response.ok) throwSessionMoveError(response, body, fallback);
  if (!isRecord(body)) {
    throw new SessionMoveApiError(`${fallback}: invalid response`, response.status, body);
  }
  return body;
}

/** S7. `POST /api/session-moves/{move_id}/confirm`: "Stop and move" with the reviewed list. */
export async function confirmSessionMoveWriters(
  moveId: string,
  body: { writers_revision: number; confirmed_writers: string[] },
  signal?: AbortSignal
): Promise<SessionMoveStatusResponse> {
  const path = `/api/session-moves/${encodeURIComponent(moveId)}/confirm`;
  const record = await moveJSON(
    path,
    { method: "POST", body: JSON.stringify(body), signal },
    "Couldn't confirm the move"
  );
  return record as unknown as SessionMoveStatusResponse;
}

/** S7. `POST /api/session-moves/requests/{request_id}/dismiss`, relayed to the session's computer. */
export async function dismissSessionMoveRequest(
  requestId: string,
  body: { computer: string; session_id: string },
  signal?: AbortSignal
): Promise<{ status: string }> {
  const path = `/api/session-moves/requests/${encodeURIComponent(requestId)}/dismiss`;
  const record = await moveJSON(
    path,
    { method: "POST", body: JSON.stringify(body), signal },
    "Couldn't dismiss the move request"
  );
  return { status: stringField(record, "status") || "dismissed" };
}

export interface SessionReleaseCheckoutPreview {
  worktreeId: string;
  path: string;
  bytes: number;
  differingFiles: readonly { path: string; change: string }[];
  differingCount: number;
  ignored: {
    entries: readonly { path: string; bytes: number }[];
    count: number;
    bytes: number;
    regenerablePresent: readonly string[];
  };
  previewDigest: string;
}

/** Reads the `_dx.md` release preview body. The stale refusal carries the same shape. */
export function readReleaseCheckoutPreview(value: unknown): SessionReleaseCheckoutPreview | null {
  const record = isRecord(value) && isRecord(value.preview) ? value.preview : value;
  if (!isRecord(record) || stringField(record, "preview_digest") === "") return null;
  const ignored = isRecord(record.ignored) ? record.ignored : null;
  const files = Array.isArray(record.differing_files) ? record.differing_files : [];
  const entries = Array.isArray(ignored?.entries) ? ignored.entries : [];
  const regenerable = Array.isArray(ignored?.regenerable_present)
    ? ignored.regenerable_present
    : [];
  return {
    worktreeId: stringField(record, "worktree_id"),
    path: stringField(record, "path"),
    bytes: numberField(record, "bytes"),
    differingFiles: files.filter(isRecord).map(file => ({
      path: stringField(file, "path"),
      change: stringField(file, "change"),
    })),
    differingCount: numberField(record, "differing_count") || files.length,
    ignored: {
      entries: entries.filter(isRecord).map(entry => ({
        path: stringField(entry, "path"),
        bytes: numberField(entry, "bytes"),
      })),
      count: numberField(ignored, "count"),
      bytes: numberField(ignored, "bytes"),
      regenerablePresent: regenerable.filter((name): name is string => typeof name === "string"),
    },
    previewDigest: stringField(record, "preview_digest"),
  };
}

function releasePath(computerId: ComputerId | undefined, sessionId: string, suffix: string) {
  return computerApiPath(
    computerId,
    `/api/sessions/${encodeURIComponent(sessionId)}/release-checkout${suffix}`
  );
}

/**
 * S5. `GET /api/sessions/{id}/release-checkout/preview` on the computer that keeps the worktree,
 * through the per-computer client: a remote one answers through `/c/{id}`.
 */
export async function fetchReleaseCheckoutPreview(
  sessionId: string,
  computerId?: ComputerId,
  signal?: AbortSignal
): Promise<SessionReleaseCheckoutPreview> {
  const fallback = "Couldn't read the worktree";
  const record = await moveJSON(
    releasePath(computerId, sessionId, "/preview"),
    { method: "GET", signal },
    fallback
  );
  const preview = readReleaseCheckoutPreview(record);
  if (!preview) throw new SessionMoveApiError(`${fallback}: invalid preview`, 200, record);
  return preview;
}

/**
 * S5. `POST /api/sessions/{id}/release-checkout` with the digest of the reviewed preview.
 * `409 release_preview_stale` carries the fresh preview: read it with
 * `readReleaseCheckoutPreview(error.detail)`.
 */
export async function releaseCheckout(
  sessionId: string,
  previewDigest: string,
  computerId?: ComputerId,
  signal?: AbortSignal
): Promise<{ removed: boolean; path: string }> {
  const record = await moveJSON(
    releasePath(computerId, sessionId, ""),
    { method: "POST", body: JSON.stringify({ preview_digest: previewDigest }), signal },
    "Couldn't remove the worktree"
  );
  return { removed: record.removed === true, path: stringField(record, "path") };
}

/** S6. A target without the project that can clone it: `refusal.can_add_project` + `origin_url`. */
export function preflightAddProject(
  target: SessionMovePreflightTarget
): { originUrl: string; path: string } | null {
  const refusal = target.refusal as Record<string, unknown> | null | undefined;
  if (refusal?.code !== "move_project_not_found" || refusal.can_add_project !== true) return null;
  const originUrl = stringField(refusal, "origin_url");
  if (originUrl === "") return null;
  return { originUrl, path: stringField(refusal, "path") || stringField(refusal, "clone_path") };
}

/**
 * S5. A branch held by this session's kept worktree on the target: `branch.state =
 * held_by_retained_worktree` with `branch.release_preview`.
 */
export function preflightReleasePreview(
  target: SessionMovePreflightTarget
): SessionReleaseCheckoutPreview | null {
  if (target.branch?.state !== "held_by_retained_worktree") return null;
  const branch = target.branch as unknown as Record<string, unknown>;
  return readReleaseCheckoutPreview(branch.release_preview);
}

/**
 * Where the fork of a moved copy takes its code (S9, `_uiux.md` S9): the saved changes as of the
 * move, a kept worktree that matches them, a kept worktree that changed after the move, or only
 * the branch tip once the saved changes expired.
 */
export type SessionForkCodeSource =
  | "bundle"
  | "retained_matching"
  | "retained_changed"
  | "branch_tip";

const CODE_SOURCES: ReadonlySet<string> = new Set([
  "bundle",
  "retained_matching",
  "retained_changed",
  "branch_tip",
]);

/** S9. The `code_source` a fork of a sealed source returns, or null for an ordinary fork. */
export function forkCodeSourceOf(response: unknown): SessionForkCodeSource | null {
  const value = isRecord(response) ? response.code_source : undefined;
  return typeof value === "string" && CODE_SOURCES.has(value)
    ? (value as SessionForkCodeSource)
    : null;
}

/**
 * S9. What the fork preview of a sealed source says about the fork: its code source and the new
 * branch it checks out. Null for an ordinary fork, and until S9 adds the fields.
 */
export function forkMovedPreviewOf(
  preview: unknown
): { codeSource: SessionForkCodeSource; branch: string } | null {
  const codeSource = forkCodeSourceOf(preview);
  if (!codeSource || !isRecord(preview)) return null;
  const branch = typeof preview.branch === "string" ? preview.branch : "";
  return { codeSource, branch };
}

/** The fresh writer list of a `409 move_writers_changed`, from either route. */
export function sessionMoveChangedWriters(error: unknown): readonly ComputerMoveWriterPayload[] {
  return error instanceof SessionMoveApiError && error.code === "move_writers_changed"
    ? (error.writers ?? [])
    : [];
}

/** The current revision a stale confirm returns with its list (`writers_revision`). */
export function sessionMoveChangedRevision(error: unknown): number | null {
  if (!(error instanceof SessionMoveApiError)) return null;
  const revision = error.detail?.writers_revision ?? error.detail?.revision;
  return typeof revision === "number" ? revision : null;
}
