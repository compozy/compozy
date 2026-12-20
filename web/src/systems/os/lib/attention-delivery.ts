import {
  isNeedsYouBadge,
  type MCPAuthGrantRejectedEventPayload,
  type OperatorNotificationEventPayload,
  type SessionAttentionEventPayload,
} from "@/systems/session";

import type { OsSessionAttentionRow } from "./attention-model";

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

export type AttentionDeliveryTarget = Pick<
  OsSessionAttentionRow,
  "id" | "title" | "agentName" | "workspaceId" | "workspaceLabel" | "badge" | "reason"
>;

export interface NeedsYouDelivery {
  kind: "needs-you";
  key: string;
  target: AttentionDeliveryTarget;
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

export type AttentionDelivery = NeedsYouDelivery | AgentDelivery | MCPAuthDelivery;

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
}

export interface AttentionDeliveryEngine {
  /** Nudges a retry when a refetch may have named a waiting edge. */
  refresh: () => void;
  ingestEdge: (edge: SessionAttentionEventPayload) => void;
  ingestNotification: (notification: OperatorNotificationEventPayload) => void;
  dispose: () => void;
}

interface PendingEdge {
  sessionId: string;
  workspaceId: string;
  at: number;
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

function suppressed(edge: PendingEdge, context: AttentionDeliveryContext): boolean {
  return isFocusSuppressed(edge.sessionId, context) || isMuted(edge.workspaceId, context);
}

export function createAttentionDeliveryEngine(
  ports: AttentionDeliveryPorts
): AttentionDeliveryEngine {
  let disposed = false;
  let waitingOnResolve = false;
  const lastDelivered = new Map<string, number>();
  const seenNotificationIds = new Set<string>();
  const lastAgentSignature = new Map<string, number>();
  const pendingNeedsYou: PendingEdge[] = [];
  const pendingAgent: OperatorNotificationEventPayload[] = [];
  let flushHandle: ReturnType<typeof setTimeout> | null = null;
  let flushDelay = Number.POSITIVE_INFINITY;

  // A sooner flush always wins: an edge waiting to be named must deliver the
  // moment the refetch lands, not at the end of the retry poll it happens to
  // share a timer with.
  const scheduleFlush = (delay: number) => {
    if (disposed || delay >= flushDelay) return;
    if (flushHandle !== null) clearTimeout(flushHandle);
    flushDelay = delay;
    flushHandle = setTimeout(() => {
      flushHandle = null;
      flushDelay = Number.POSITIVE_INFINITY;
      flush();
    }, delay);
  };

  const drainNeedsYou = (
    batch: AttentionDelivery[],
    now: number,
    context: AttentionDeliveryContext
  ) => {
    for (let index = pendingNeedsYou.length - 1; index >= 0; index -= 1) {
      const edge = pendingNeedsYou[index];
      if (edge === undefined) continue;
      const target = context.resolve(edge.sessionId);
      if (target === null) {
        // Give the catalog refetch a moment to name the session, then give up
        // rather than render a toast we cannot describe.
        if (now - edge.at >= RESOLVE_GRACE_MS) pendingNeedsYou.splice(index, 1);
        continue;
      }
      pendingNeedsYou.splice(index, 1);
      // Drop stale edges whose session already resolved out of needs-you
      // before the toast could render.
      if (!isNeedsYouBadge(target.badge)) continue;
      if (suppressed(edge, context)) continue;
      batch.push({
        kind: "needs-you",
        key: `needs-you:${edge.sessionId}`,
        target,
      });
    }
  };

  const drainAgent = (batch: AttentionDelivery[], context: AttentionDeliveryContext) => {
    while (pendingAgent.length > 0) {
      const notification = pendingAgent.shift();
      if (notification === undefined) continue;
      if (
        isFocusSuppressed(notification.session_id, context) ||
        isMuted(notification.workspace_id, context)
      ) {
        continue;
      }
      batch.push({
        kind: "agent",
        key: `agent:${notification.notification_id}`,
        notification,
        target: context.resolve(notification.session_id),
      });
    }
  };

  const flush = () => {
    if (disposed) return;
    const now = ports.now();
    const context = ports.getContext();
    const batch: AttentionDelivery[] = [];
    drainNeedsYou(batch, now, context);
    drainAgent(batch, context);
    waitingOnResolve = pendingNeedsYou.length > 0;
    if (batch.length > 0) ports.deliver(batch);
    // Needs-you edges still waiting on a name keep the flush alive so they are
    // delivered as soon as the refetch lands.
    if (waitingOnResolve) scheduleFlush(250);
  };

  const ingestEdge = (edge: SessionAttentionEventPayload) => {
    if (disposed || edge.class !== "needs-you") return;
    const now = ports.now();
    const key = edge.session_id;
    const previous = lastDelivered.get(key);
    // A session owns one needs-you notification inside the window even when
    // the requested interaction changes from input to auth (or vice versa).
    if (previous !== undefined && now - previous < NEEDS_YOU_DEDUP_MS) return;
    lastDelivered.set(key, now);
    pendingNeedsYou.push({
      sessionId: edge.session_id,
      workspaceId: edge.workspace_id,
      at: now,
    });
    scheduleFlush(DELIVERY_BATCH_MS);
  };

  const ingestNotification = (notification: OperatorNotificationEventPayload) => {
    if (disposed) return;
    if (seenNotificationIds.has(notification.notification_id)) return;
    seenNotificationIds.add(notification.notification_id);
    const now = ports.now();
    const signature = `${notification.session_id}\0${notification.title}\0${notification.body}`;
    const previous = lastAgentSignature.get(signature);
    if (previous !== undefined && now - previous < AGENT_NOTIFICATION_DEDUP_MS) return;
    lastAgentSignature.set(signature, now);
    pendingAgent.push(notification);
    scheduleFlush(DELIVERY_BATCH_MS);
  };

  return {
    refresh: () => {
      if (waitingOnResolve && pendingNeedsYou.length > 0) scheduleFlush(0);
    },
    ingestEdge,
    ingestNotification,
    dispose: () => {
      disposed = true;
      waitingOnResolve = false;
      if (flushHandle !== null) clearTimeout(flushHandle);
      flushHandle = null;
      flushDelay = Number.POSITIVE_INFINITY;
      pendingNeedsYou.length = 0;
      pendingAgent.length = 0;
      lastDelivered.clear();
      seenNotificationIds.clear();
      lastAgentSignature.clear();
    },
  };
}
