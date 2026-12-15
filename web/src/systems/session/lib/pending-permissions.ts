// Pure derivation of the session's undecided permission requests from the
// transcript messages — the composer decision dock's data source. The runtime
// appends permission data parts per request; the latest part per `request_id`
// carries the current state, and a part without a terminal outcome is pending.

import type { PermissionDecision } from "../adapters/session-api";
import {
  normalizePermissionDecision,
  permissionCancellationStatus,
  toPermissionRequest,
} from "./message-parts";
import { primaryPermissionSubject } from "./permission-subject";
import type { CompozyPermissionData, PermissionRequest } from "../types";

const FALLBACK_PERMISSION_DECISIONS = [
  "allow-once",
  "allow-always",
  "reject-once",
  "reject-always",
] satisfies PermissionDecision[];

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isPermissionData(value: unknown): value is CompozyPermissionData {
  return isRecord(value) && typeof value.request_id === "string";
}

interface MessageLike {
  content?: unknown;
}

// Runtime and durable messages are immutable snapshots. Retain only their
// permission parts so an ordinary text chunk does not rescan every old tool.
const permissionPartsByContent = new WeakMap<
  readonly unknown[],
  readonly CompozyPermissionData[]
>();

function permissionParts(content: readonly unknown[]): readonly CompozyPermissionData[] {
  const cached = permissionPartsByContent.get(content);
  if (cached) return cached;
  const permissions: CompozyPermissionData[] = [];
  for (const part of content) {
    if (!isRecord(part)) continue;
    const isPermissionPart =
      part.type === "data-compozy-permission" ||
      (part.type === "data" && part.name === "compozy-permission");
    if (isPermissionPart && isPermissionData(part.data)) permissions.push(part.data);
  }
  permissionPartsByContent.set(content, permissions);
  return permissions;
}

const EMPTY_PERMISSION_MAP: ReadonlyMap<string, CompozyPermissionData> = new Map();
const EMPTY_PENDING_PERMISSIONS: PermissionRequest[] = [];
const EMPTY_DECIDED_IDS: ReadonlySet<string> = new Set();

const latestPermissionsByMessages = new WeakMap<
  readonly MessageLike[],
  ReadonlyMap<string, CompozyPermissionData>
>();
const pendingPermissionsByMessages = new WeakMap<readonly MessageLike[], PermissionRequest[]>();
const decidedIdsByMessages = new WeakMap<readonly MessageLike[], ReadonlySet<string>>();

/** The latest permission part per `request_id`, in first-seen order. */
function latestPermissionParts(
  messages: readonly MessageLike[]
): ReadonlyMap<string, CompozyPermissionData> {
  if (messages.length === 0) return EMPTY_PERMISSION_MAP;
  const cached = latestPermissionsByMessages.get(messages);
  if (cached) return cached;
  const byRequest = new Map<string, CompozyPermissionData>();
  for (const message of messages) {
    if (!Array.isArray(message.content)) continue;
    for (const data of permissionParts(message.content)) {
      byRequest.set(data.request_id, data);
    }
  }
  const result = byRequest.size === 0 ? EMPTY_PERMISSION_MAP : byRequest;
  latestPermissionsByMessages.set(messages, result);
  return result;
}

/**
 * All undecided permission requests, in first-seen order. A later part for the
 * same `request_id` supersedes the earlier one, so a decided request drops out.
 */
export function derivePendingPermissions(messages: readonly MessageLike[]): PermissionRequest[] {
  if (messages.length === 0) return EMPTY_PENDING_PERMISSIONS;
  const cached = pendingPermissionsByMessages.get(messages);
  if (cached) return cached;
  const latest = latestPermissionParts(messages);
  if (latest.size === 0) {
    pendingPermissionsByMessages.set(messages, EMPTY_PENDING_PERMISSIONS);
    return EMPTY_PENDING_PERMISSIONS;
  }
  const pending: PermissionRequest[] = [];
  for (const data of latest.values()) {
    if (
      normalizePermissionDecision(data.decision) !== null ||
      permissionCancellationStatus(data) !== null
    )
      continue;
    pending.push(toPermissionRequest(data));
  }
  const result = pending.length === 0 ? EMPTY_PENDING_PERMISSIONS : pending;
  pendingPermissionsByMessages.set(messages, result);
  return result;
}

/**
 * Request ids whose latest part carries a recorded decision — the receipts on screen.
 * Their attribution lives on the daemon's resolved interaction rows, not in the part.
 */
export function deriveDecidedPermissionRequestIds(
  messages: readonly MessageLike[]
): ReadonlySet<string> {
  if (messages.length === 0) return EMPTY_DECIDED_IDS;
  const cached = decidedIdsByMessages.get(messages);
  if (cached) return cached;
  const latest = latestPermissionParts(messages);
  if (latest.size === 0) {
    decidedIdsByMessages.set(messages, EMPTY_DECIDED_IDS);
    return EMPTY_DECIDED_IDS;
  }
  const decided = new Set<string>();
  for (const [requestId, data] of latest) {
    if (normalizePermissionDecision(data.decision) !== null) decided.add(requestId);
  }
  const result = decided.size === 0 ? EMPTY_DECIDED_IDS : decided;
  decidedIdsByMessages.set(messages, result);
  return result;
}

/**
 * The decisions the dock may offer, in canonical order. An absent or empty
 * advertisement falls back to all four ACP decisions; a non-empty advertisement
 * containing no canonical decisions intentionally renders no decision buttons.
 */
export function permissionDecisionOptions(permission: PermissionRequest): PermissionDecision[] {
  if (permission.supportedDecisions == null || permission.supportedDecisions.length === 0) {
    return FALLBACK_PERMISSION_DECISIONS;
  }
  const supported = new Set(permission.supportedDecisions);
  const filtered = FALLBACK_PERMISSION_DECISIONS.filter(decision => supported.has(decision));
  return filtered;
}

/** The mono subject the dock's pre shows — command, resource, or the raw input. */
export function permissionSubject(permission: PermissionRequest): string | null {
  const primary = primaryPermissionSubject(permission);
  if (primary) return primary;
  if (Object.keys(permission.toolInput).length > 0) {
    try {
      return JSON.stringify(permission.toolInput, null, 2);
    } catch {
      return null;
    }
  }
  return null;
}
