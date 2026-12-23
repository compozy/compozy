import {
  isNeedsYouBadge,
  type MCPAuthGrantRejectedEventPayload,
  type OperatorNotificationEventPayload,
  type SessionAttentionEventPayload,
} from "@/systems/session";

import type { OsSessionAttentionRow, OsTerminalInputAttentionRow } from "./attention-model";

/**
 * The delivery engine: it decides *whether* an attention edge or operator
 * notification becomes a pop-up alert, and *how many* alerts a burst becomes.
 * Rendering (toast, sound, system) is the notifier's job — this module is pure
 * policy with injected timers, which is why every rule below is directly
 * testable.
 *
 * Finished sessions remain silent in the bell and session list rather than
 * firing pop-up alerts. Only actionable items (needs-you, explicit agent
 * notifications, and ended MCP sign-ins) trigger live alerts, micro-batched
 * and deduplicated so bursts collapse into one stacked update and one chime.
 */

/** Absorbs any needs-you flap from the same session. */
export const NEEDS_YOU_DEDUP_MS = 15_000;
/** Absorbs duplicate explicit agent notifications for the same session and copy. */
export const AGENT_NOTIFICATION_DEDUP_MS = 15_000;
/** Micro-batches near-simultaneous alerts into one stacked delivery and chime. */
export const DELIVERY_BATCH_MS = 350;
/**
 * How long an edge waits for the catalog refetch that names its session. An
 * edge that never resolves is dropped rather than rendered with invented copy.
 */
export const RESOLVE_GRACE_MS = 5_000;
/** Polling cadence for edges waiting on a catalog refetch to land. */
const RESOLVE_RETRY_MS = 250;
/** Upper bound on remembered operator notification ids for long-lived tabs. */
export const SEEN_NOTIFICATION_IDS_CAP = 512;
/** Stable Sonner toast id prefix for needs-you session alerts. */
export const NEEDS_YOU_TOAST_PREFIX = "needs-you:";

export function needsYouToastKey(sessionId: string): string {
  return `${NEEDS_YOU_TOAST_PREFIX}${sessionId}`;
}

/** Stable toast id prefix for terminal request alerts. */
export const TERMINAL_INPUT_TOAST_PREFIX = "terminal-input:";

export function terminalInputToastKey(requestId: string): string {
  return `${TERMINAL_INPUT_TOAST_PREFIX}${requestId}`;
}

export type AttentionDeliveryTarget = Pick<
  OsSessionAttentionRow,
  "id" | "title" | "agentName" | "workspaceId" | "workspaceLabel" | "badge" | "reason"
>;

export interface NeedsYouDelivery {
  kind: "needs-you";
  key: string;
  /** The session that waits. For a child's Browser sign-in, it is the child. */
  target: AttentionDeliveryTarget;
  /** The conversation that shows a child's request. Absent when the session waits for itself. */
  parentSessionId?: string;
}

export interface AgentDelivery {
  kind: "agent";
  key: string;
  notification: OperatorNotificationEventPayload;
  target: AttentionDeliveryTarget | null;
}

/** A provider ended an MCP sign-in. It names no session: it opens the server's Settings row. */
export interface MCPAuthDelivery {
  kind: "mcp-auth";
  key: string;
  notice: MCPAuthGrantRejectedEventPayload;
}

/** A program waits for the operator in a terminal. The bell row says who asks, and for what. */
export interface TerminalInputDelivery {
  kind: "terminal-input";
  key: string;
  row: OsTerminalInputAttentionRow;
}

export type AttentionDelivery =
  | NeedsYouDelivery
  | AgentDelivery
  | MCPAuthDelivery
  | TerminalInputDelivery;

/**
 * The live notice for one ended MCP sign-in, at most once per occurrence. The occurrence id is the
 * bell item's id, so a repeated event never notifies twice; the bell row itself never notifies.
 * A muted workspace counts the occurrence as told without a notice.
 */
export function takeMCPAuthDelivery(
  notice: MCPAuthGrantRejectedEventPayload,
  told: Set<string>,
  context: Pick<AttentionDeliveryContext, "mutedWorkspaceIds">
): MCPAuthDelivery | null {
  if (told.has(notice.occurrence_id)) return null;
  told.add(notice.occurrence_id);
  if (notice.workspace_id && context.mutedWorkspaceIds.has(notice.workspace_id)) return null;
  return { kind: "mcp-auth", key: `mcp-auth:${notice.occurrence_id}`, notice };
}

export interface AttentionDeliveryContext {
  /** Muted workspaces silence delivery — never counts, never bell rows. */
  mutedWorkspaceIds: ReadonlySet<string>;
  /** The session whose window holds focus, when the app is visible. */
  focusedSessionId: string | null;
  /** The terminal whose window holds focus. It already shows its own request. */
  focusedTerminalId?: string | null;
  appActive: boolean;
  /** Resolves a session id against the latest refetched rows. */
  resolve: (sessionId: string) => AttentionDeliveryTarget | null;
}

export interface AttentionDeliveryPorts {
  now: () => number;
  /**
   * Read at decision time, not at ingest time. Muting a workspace or focusing a
   * session while a batch window is open must change what that window delivers
   * (US-015.EC-1).
   */
  getContext: () => AttentionDeliveryContext;
  /** One call per batch — the notifier plays at most one sound per call. */
  deliver: (batch: AttentionDelivery[]) => void;
  /** Called immediately when a session leaves needs-you so active toasts dismiss promptly. */
  onResolveNeedsYou?: (sessionId: string) => void;
  /**
   * Optional client-lifetime set of delivered operator notification ids.
   * Preserved across stream reconnects so replay recovers missed notices
   * without re-toasting notices this client already presented.
   */
  seenNotificationIds?: Set<string>;
}

export interface AttentionDeliveryEngine {
  /** Nudges a retry when a refetch may have named a waiting edge. */
  refresh: () => void;
  ingestEdge: (edge: SessionAttentionEventPayload) => void;
  ingestNotification: (notification: OperatorNotificationEventPayload) => void;
  dispose: () => void;
}

interface PendingEdge {
  seq: number;
  /** The session that waits. It names the alert and owns its key. */
  sessionId: string;
  /** The session where the operator answers. It differs only for a child's request. */
  openSessionId: string;
  workspaceId: string;
  at: number;
  waitingOnResolve: boolean;
}

interface PendingAgentNotification {
  seq: number;
  notification: OperatorNotificationEventPayload;
}

interface OrderedDelivery {
  seq: number;
  delivery: AttentionDelivery;
}

function pruneExpired(entries: Map<string, number>, now: number, windowMs: number): void {
  for (const [key, timestamp] of entries) {
    if (now - timestamp >= windowMs) entries.delete(key);
  }
}

/**
 * Focus suppression (Business Rule 17): the operator is already looking at this
 * session, so a toast would tell them what is on their screen.
 */
export function isFocusSuppressed(sessionId: string, context: AttentionDeliveryContext): boolean {
  return context.appActive && context.focusedSessionId === sessionId;
}

/** A muted workspace delivers nothing, while its rows and counts remain. */
export function isMuted(workspaceId: string, context: AttentionDeliveryContext): boolean {
  return context.mutedWorkspaceIds.has(workspaceId);
}

/** The session that waits: the child of a relayed Browser sign-in, else the session itself. */
function waitingSessionId(edge: SessionAttentionEventPayload): string {
  return edge.source_session_id || edge.session_id;
}

function suppressed(edge: PendingEdge, context: AttentionDeliveryContext): boolean {
  // A child's request shows in its own conversation and in its parent's.
  return (
    isFocusSuppressed(edge.sessionId, context) ||
    isFocusSuppressed(edge.openSessionId, context) ||
    isMuted(edge.workspaceId, context)
  );
}

function agentNotificationSignature(notification: OperatorNotificationEventPayload): string {
  return [
    notification.session_id,
    notification.kind ?? "",
    notification.action ?? "",
    notification.resource ?? "",
    notification.title,
    notification.body,
  ].join("\0");
}

export function createAttentionDeliveryEngine(
  ports: AttentionDeliveryPorts
): AttentionDeliveryEngine {
  let disposed = false;
  let nextSeq = 0;
  let batchClosesAt = Number.POSITIVE_INFINITY;
  const lastDelivered = new Map<string, number>();
  const ownsSeenNotificationIds = ports.seenNotificationIds === undefined;
  const seenNotificationIds = ports.seenNotificationIds ?? new Set<string>();
  const lastAgentSignature = new Map<string, number>();
  const pendingNeedsYou: PendingEdge[] = [];
  const pendingAgent: PendingAgentNotification[] = [];
  let flushHandle: ReturnType<typeof setTimeout> | null = null;
  let flushAt = Number.POSITIVE_INFINITY;

  // A sooner flush always wins: an edge waiting to be named must deliver the
  // moment the refetch lands, without cutting short a separate micro-batch
  // window for newly arrived alerts.
  const scheduleFlushAt = (targetAt: number) => {
    if (disposed || targetAt >= flushAt) return;
    if (flushHandle !== null) clearTimeout(flushHandle);
    flushAt = targetAt;
    const delay = Math.max(0, targetAt - ports.now());
    flushHandle = setTimeout(() => {
      flushHandle = null;
      flushAt = Number.POSITIVE_INFINITY;
      flush();
    }, delay);
  };

  const openBatchWindow = (now: number) => {
    if (batchClosesAt === Number.POSITIVE_INFINITY) {
      batchClosesAt = now + DELIVERY_BATCH_MS;
    }
    scheduleFlushAt(batchClosesAt);
  };

  const drainNeedsYou = (
    ordered: OrderedDelivery[],
    now: number,
    context: AttentionDeliveryContext,
    batchClosed: boolean
  ) => {
    const remaining: PendingEdge[] = [];
    for (const edge of pendingNeedsYou) {
      if (!batchClosed && !edge.waitingOnResolve) {
        remaining.push(edge);
        continue;
      }
      const target = context.resolve(edge.sessionId);
      if (target === null || !isNeedsYouBadge(target.badge)) {
        // Give the catalog refetch a moment to name the session (or refresh a
        // previously finished row), then drop it rather than render stale copy.
        if (now - edge.at < RESOLVE_GRACE_MS) {
          edge.waitingOnResolve = true;
          remaining.push(edge);
        }
        continue;
      }
      const previous = lastDelivered.get(edge.sessionId);
      if (previous !== undefined && now - previous < NEEDS_YOU_DEDUP_MS) continue;
      if (suppressed(edge, context)) continue;
      lastDelivered.set(edge.sessionId, now);
      ordered.push({
        seq: edge.seq,
        delivery: {
          kind: "needs-you",
          key: needsYouToastKey(edge.sessionId),
          target,
          ...(edge.openSessionId === edge.sessionId ? {} : { parentSessionId: edge.openSessionId }),
        },
      });
    }
    pendingNeedsYou.length = 0;
    pendingNeedsYou.push(...remaining);
  };

  const drainAgent = (
    ordered: OrderedDelivery[],
    now: number,
    context: AttentionDeliveryContext
  ) => {
    for (const item of pendingAgent) {
      const { notification } = item;
      if (
        isFocusSuppressed(notification.session_id, context) ||
        isMuted(notification.workspace_id, context)
      ) {
        continue;
      }
      const signature = agentNotificationSignature(notification);
      const previous = lastAgentSignature.get(signature);
      if (previous !== undefined && now - previous < AGENT_NOTIFICATION_DEDUP_MS) continue;
      lastAgentSignature.set(signature, now);
      ordered.push({
        seq: item.seq,
        delivery: {
          kind: "agent",
          key: `agent:${notification.notification_id}`,
          notification,
          target: context.resolve(notification.session_id),
        },
      });
    }
    pendingAgent.length = 0;
  };

  const flush = () => {
    if (disposed) return;
    const now = ports.now();
    pruneExpired(lastDelivered, now, NEEDS_YOU_DEDUP_MS);
    pruneExpired(lastAgentSignature, now, AGENT_NOTIFICATION_DEDUP_MS);
    const batchClosed = batchClosesAt <= now;
    if (batchClosed) batchClosesAt = Number.POSITIVE_INFINITY;
    const context = ports.getContext();
    const ordered: OrderedDelivery[] = [];
    drainNeedsYou(ordered, now, context, batchClosed);
    if (batchClosed) drainAgent(ordered, now, context);
    if (ordered.length > 0) {
      ordered.sort((a, b) => a.seq - b.seq);
      ports.deliver(ordered.map(entry => entry.delivery));
    }
    // Needs-you edges still waiting on a name keep the flush alive so they are
    // delivered as soon as the refetch lands.
    const hasWaitingResolve = pendingNeedsYou.some(edge => edge.waitingOnResolve);
    let nextFlushAt = batchClosesAt;
    if (hasWaitingResolve) {
      nextFlushAt = Math.min(nextFlushAt, now + RESOLVE_RETRY_MS);
    }
    if (nextFlushAt < Number.POSITIVE_INFINITY) scheduleFlushAt(nextFlushAt);
  };

  const ingestEdge = (edge: SessionAttentionEventPayload) => {
    if (disposed) return;
    const key = waitingSessionId(edge);
    if (edge.class !== "needs-you") {
      for (let index = pendingNeedsYou.length - 1; index >= 0; index -= 1) {
        if (pendingNeedsYou[index]?.sessionId === key) {
          pendingNeedsYou.splice(index, 1);
        }
      }
      if (pendingAgent.length === 0 && !pendingNeedsYou.some(item => !item.waitingOnResolve)) {
        batchClosesAt = Number.POSITIVE_INFINITY;
      }
      ports.onResolveNeedsYou?.(key);
      return;
    }
    const now = ports.now();
    const previous = lastDelivered.get(key);
    // A session owns one needs-you notification inside the window even when
    // the requested interaction changes from input to auth (or vice versa).
    // Only short-circuit at ingest when the window will still hold at flush
    // time; drainNeedsYou enforces the exact delivery-time boundary.
    if (previous !== undefined && now + DELIVERY_BATCH_MS - previous < NEEDS_YOU_DEDUP_MS) return;
    const existing = pendingNeedsYou.find(item => item.sessionId === key);
    if (existing !== undefined) {
      existing.workspaceId = edge.workspace_id;
      return;
    }
    nextSeq += 1;
    pendingNeedsYou.push({
      seq: nextSeq,
      sessionId: key,
      openSessionId: edge.session_id,
      workspaceId: edge.workspace_id,
      at: now,
      waitingOnResolve: false,
    });
    openBatchWindow(now);
  };

  const ingestNotification = (notification: OperatorNotificationEventPayload) => {
    if (disposed) return;
    if (seenNotificationIds.has(notification.notification_id)) return;
    seenNotificationIds.add(notification.notification_id);
    if (seenNotificationIds.size > SEEN_NOTIFICATION_IDS_CAP) {
      const oldest = seenNotificationIds.values().next().value;
      if (oldest !== undefined) seenNotificationIds.delete(oldest);
    }
    const now = ports.now();
    const signature = agentNotificationSignature(notification);
    const previous = lastAgentSignature.get(signature);
    if (
      previous !== undefined &&
      now + DELIVERY_BATCH_MS - previous < AGENT_NOTIFICATION_DEDUP_MS
    ) {
      return;
    }
    nextSeq += 1;
    pendingAgent.push({ seq: nextSeq, notification });
    openBatchWindow(now);
  };

  return {
    refresh: () => {
      if (pendingNeedsYou.some(edge => edge.waitingOnResolve)) {
        scheduleFlushAt(ports.now());
      }
    },
    ingestEdge,
    ingestNotification,
    dispose: () => {
      disposed = true;
      batchClosesAt = Number.POSITIVE_INFINITY;
      if (flushHandle !== null) clearTimeout(flushHandle);
      flushHandle = null;
      flushAt = Number.POSITIVE_INFINITY;
      if (ownsSeenNotificationIds) {
        seenNotificationIds.clear();
      } else {
        for (const item of pendingAgent) {
          seenNotificationIds.delete(item.notification.notification_id);
        }
      }
      pendingNeedsYou.length = 0;
      pendingAgent.length = 0;
      lastDelivered.clear();
      lastAgentSignature.clear();
    },
  };
}
