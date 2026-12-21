import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_status";
/**
 * Reads over the sanitized pending-interaction projection the daemon embeds on
 * every session payload. These are the only source of a needs-you *reason* on
 * any surface — the bell row, the toast body, and the sidebar precedence note
 * all quote that projection. Terminal tool-id titles are rewritten to the
 * board's verb; every other title stays as published.
 *
 * A session can hold several pending questions and permissions at once, so the
 * badge derives from counts (`waiting-for-auth` outranks `waiting-for-input`)
 * and the masked side stays visible as a note rather than disappearing.
 */
// The pure copy module, not the `parts` entry: that entry also carries terminal hooks and the
// catalog stream, which a payload read (and every view that renders one) must not load.
import { terminalAttentionReason } from "@/systems/terminal/lib/terminal-permission-copy";

import type {
  PermissionRequest,
  SessionInteractionRecord,
  SessionPayload,
  SessionPendingInteraction,
} from "../types";

const PENDING_STATUSES: ReadonlySet<string> = new Set(["pending", "orphaned"]);

/** Daemon resolution written when boot reconciliation expires a pre-crash decision. */
export const RESTART_EXPIRED_RESOLUTION = "failed-by-restart";

export function pendingInteractions(session: SessionPayload): SessionPendingInteraction[] {
  return (session.pending_interactions ?? []).filter(interaction =>
    PENDING_STATUSES.has(interaction.status)
  );
}

/**
 * A pending permission row as the dock's request. Decisions go to the session and request that
 * asked, so any surface that shows another session's ask answers it in place.
 */
export function pendingInteractionPermission(ask: SessionPendingInteraction): PermissionRequest {
  return {
    requestId: ask.provider_request_id,
    ...(ask.tool_id ? { toolId: ask.tool_id } : {}),
    toolName: ask.tool_id || ask.title || "unknown",
    toolInput: {},
    action: "",
    resource: "",
    supportedDecisions: ask.decisions,
    turnId: ask.turn_id,
  };
}

/**
 * The ask stops the agent until the operator decides: every permission, and a question unless the
 * agent asked it as `nonblocking` and keeps working meanwhile.
 */
export function interactionBlocksAgent(interaction: SessionPendingInteraction): boolean {
  return interaction.kind !== "clarify" || interaction.mode !== "nonblocking";
}

/** A blocking question waits: the agent is stopped on it, so nothing reads as working. */
export function blockingQuestionPending(
  session: Pick<SessionPayload, "pending_interactions">
): boolean {
  return (session.pending_interactions ?? []).some(
    interaction =>
      PENDING_STATUSES.has(interaction.status) &&
      interaction.kind === "clarify" &&
      interactionBlocksAgent(interaction)
  );
}

function countOfKind(session: SessionPayload, kind: string): number {
  return pendingInteractions(session).filter(
    interaction => interaction.kind === kind && interactionBlocksAgent(interaction)
  ).length;
}

export function pendingClarifyCount(session: SessionPayload): number {
  return countOfKind(session, "clarify");
}

export function pendingPermissionCount(session: SessionPayload): number {
  return countOfKind(session, "permission");
}

/**
 * The reason line for a needs-you session: the newest pending interaction's
 * sanitized title. Returns null when the daemon reports no pending content, so
 * callers fall back to the state word instead of guessing.
 */
export function pendingInteractionReason(
  session: SessionPayload,
  locale: Locale = getLocale()
): string | null {
  const rows = pendingInteractions(session).filter(interactionBlocksAgent);
  if (rows.length === 0) return null;
  const preferred =
    rows.find(interaction => interaction.kind === "permission") ?? rows[rows.length - 1] ?? rows[0];
  const rewritten = terminalAttentionReason(preferred?.title, preferred?.tool_id, locale);
  if (rewritten) return rewritten;
  const title = preferred?.title?.trim();
  return title ? title : null;
}

/**
 * The masked half of a precedence collision (US-001.EC-1): a permission gate
 * hides a pending question on the row, so the row names how many are waiting
 * behind it. Null when nothing is masked.
 */
export function maskedAttentionNote(
  session: SessionPayload,
  badge: string,
  locale: Locale
): string | null {
  if (badge !== "waiting-for-auth") return null;
  const questions = pendingClarifyCount(session);
  if (questions === 0) return null;
  return questions === 1
    ? m.transcript_status_1_question({}, { locale })
    : m.transcript_status_questions_questions({ questions }, { locale });
}

const EMPTY_INTERACTIONS: ReadonlyMap<string, SessionInteractionRecord> = new Map();
const expiredByRows = new WeakMap<
  readonly SessionInteractionRecord[],
  ReadonlyMap<string, SessionInteractionRecord>
>();
const resolvedByRows = new WeakMap<
  readonly SessionInteractionRecord[],
  ReadonlyMap<string, SessionInteractionRecord>
>();

/**
 * Settled decisions keyed by permission occurrence or clarification request id. Canceled and timed-out
 * rows also settle asks whose prompt stream closed before the final event arrived.
 */
export function expiredInteractionsByRequest(
  rows: readonly SessionInteractionRecord[]
): ReadonlyMap<string, SessionInteractionRecord> {
  if (rows.length === 0) return EMPTY_INTERACTIONS;
  const cached = expiredByRows.get(rows);
  if (cached) return cached;
  const byRequest = new Map<string, SessionInteractionRecord>();
  for (const row of rows) {
    if (row.status !== "canceled" && row.status !== "timed_out") continue;
    const requestId = row.provider_request_id.trim();
    if (requestId)
      byRequest.set(
        row.kind === "permission"
          ? permissionOccurrenceKey({
              requestId,
              turnId: row.turn_id,
              timestamp: row.created_at,
            })
          : requestId,
        row
      );
  }
  const result = byRequest.size === 0 ? EMPTY_INTERACTIONS : byRequest;
  expiredByRows.set(rows, result);
  return result;
}

export function permissionOccurrenceKey(
  permission: Pick<PermissionRequest, "requestId" | "turnId" | "timestamp">
): string {
  const stamp = (permission.timestamp ?? "")
    .replace(/(\.\d*?[1-9])0+Z$/, "$1Z")
    .replace(/\.0+Z$/, "Z");
  return JSON.stringify([permission.requestId, permission.turnId ?? "", stamp]);
}

/** The daemon expired this decision because it restarted before anyone answered. */
export function interactionExpiredByRestart(
  row: Pick<SessionInteractionRecord, "status" | "resolution">
): boolean {
  return row.status === "canceled" && row.resolution === RESTART_EXPIRED_RESOLUTION;
}

/**
 * Permission decisions the daemon applied, keyed by the provider request id the
 * transcript's permission parts carry. The transcript part records the decision but
 * never who made it; the `resolved` row's `resolved_by` is the only attribution
 * evidence. The daemon's uniqueness is (session, kind, provider request id), so a
 * resolved clarification may share the id: only `permission` rows attribute a receipt.
 */
export function resolvedInteractionsByRequest(
  rows: readonly SessionInteractionRecord[]
): ReadonlyMap<string, SessionInteractionRecord> {
  if (rows.length === 0) return EMPTY_INTERACTIONS;
  const cached = resolvedByRows.get(rows);
  if (cached) return cached;
  const byRequest = new Map<string, SessionInteractionRecord>();
  for (const row of rows) {
    if (row.kind !== "permission" || row.status !== "resolved") continue;
    const requestId = row.provider_request_id.trim();
    if (requestId) byRequest.set(requestId, row);
  }
  const result = byRequest.size === 0 ? EMPTY_INTERACTIONS : byRequest;
  resolvedByRows.set(rows, result);
  return result;
}

/**
 * Who settled a permission ask, read from the daemon's `resolved_by` actor:
 * `you` for an operator surface (`operator`, `operator:control`), `agent` for another
 * session's native approval (`agent_session:<id>`), `timeout` when the ask expired
 * unanswered, `runtime` when the row names the runtime (`provider`, `system` — also the
 * daemon's fallback actor, so it never proves whether anyone was asked), and `unknown`
 * when no row or an unrecognized actor leaves no evidence — never a guessed person.
 */
export type PermissionDecisionActor =
  | "you"
  | "agent"
  | "timeout"
  | "runtime"
  | "repeat"
  | "rule"
  | "policy"
  | "unknown";

/**
 * `eventResolvedBy` is the decision's own actor from its transcript part. It wins over the row:
 * an identical repeat reuses the provider request id, so the row can belong to the earlier ask.
 */
export function permissionDecisionActor(
  row: SessionInteractionRecord | undefined,
  eventResolvedBy?: string,
  originalDenialActor?: string
): PermissionDecisionActor {
  const fromEvent = eventResolvedBy?.trim() ?? "";
  const resolvedBy =
    fromEvent || (row?.status === "resolved" ? (row.resolved_by?.trim() ?? "") : "");
  if (resolvedBy === "repeat_denied") {
    return originalDenialActor?.trim() === "timeout" ? "timeout" : "repeat";
  }
  if (resolvedBy === "rule") return "rule";
  if (resolvedBy === "policy") return "policy";
  if (resolvedBy === "operator" || resolvedBy.startsWith("operator:")) return "you";
  if (resolvedBy.startsWith("agent_session:")) return "agent";
  if (resolvedBy === "timeout") return "timeout";
  if (resolvedBy === "provider" || resolvedBy === "system") return "runtime";
  return "unknown";
}
