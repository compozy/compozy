import type { LoopRequest } from "@/systems/loops";
import type { AttentionNotification } from "@/systems/notifications";
import {
  getSessionDisplayTitle,
  pendingInteractionReason,
  sessionBadgeSignal,
  toSessionBadge,
  type SessionPayload,
} from "@/systems/session";
import {
  ownerDataScope,
  USER_SCOPE_SELECTOR,
  windowBindingValue,
  workspaceBadgeIdentity,
} from "@/systems/workspace";

import type {
  HomeLoopAttentionNode,
  HomeNeedsYouItem,
  HomeNeedsYouKind,
  HomeRunCardProject,
} from "../types";

const WATCH_AMEND_REASONS = new Set(["retired_watch_event", "retired_watch_field"]);

const ATTENTION_FLAG_SENTENCE: Record<string, string> = {
  silence: "no activity for a while",
  dependency_quarantined: "waiting on a step that needs a decision",
  expired_wait: "waited too long with no fallback",
};

function projectOf(
  allProjects: boolean,
  workspaceId: string | undefined,
  workspaceNames: ReadonlyMap<string, string>
): HomeRunCardProject | undefined {
  if (!allProjects) return undefined;
  return {
    badge: workspaceBadgeIdentity(workspaceId, workspaceNames),
    binding: windowBindingValue(ownerDataScope(workspaceId)),
  };
}

function humanizeNodeId(nodeId: string): string {
  return nodeId.replace(/[_-]+/g, " ").trim() || nodeId;
}

interface ParsedQuarantineMeta {
  reason: string;
  attemptCount: number;
  needsWatchAmend: boolean;
}

function parseQuarantineMeta(raw: unknown): ParsedQuarantineMeta {
  if (typeof raw !== "object" || raw === null || Array.isArray(raw)) {
    return { reason: "", attemptCount: 0, needsWatchAmend: false };
  }
  const record = raw as Record<string, unknown>;
  const reason = typeof record.reason === "string" ? record.reason.trim() : "";
  const episodes = Array.isArray(record.episodes) ? record.episodes : [];
  let attemptCount = 0;
  for (const episode of episodes) {
    if (
      typeof episode === "object" &&
      episode !== null &&
      Array.isArray((episode as { attempts?: unknown }).attempts)
    ) {
      attemptCount += (episode as { attempts: unknown[] }).attempts.length;
    }
  }
  const watchAmendment =
    typeof record.watch_amendment === "object" && record.watch_amendment !== null
      ? (record.watch_amendment as { events?: unknown })
      : null;
  const amendedEvents = Array.isArray(watchAmendment?.events) ? watchAmendment.events.length : 0;
  return {
    reason,
    attemptCount,
    needsWatchAmend: WATCH_AMEND_REASONS.has(reason) && amendedEvents === 0,
  };
}

function quarantineSentence(nodeLabel: string, meta: ParsedQuarantineMeta): string {
  switch (meta.reason) {
    case "upgrade_unclassified":
      return `${nodeLabel} needs a decision — couldn't be matched during upgrade`;
    case "retired_task_gate":
      return `${nodeLabel} needs a decision — retired Task gate`;
    case "retired_watch_event":
      return meta.needsWatchAmend
        ? `${nodeLabel} needs a decision — change its retired watch event first`
        : `${nodeLabel} needs a decision — watch event updated, ready to retry`;
    case "retired_watch_field":
      return meta.needsWatchAmend
        ? `${nodeLabel} needs a decision — change its retired watch filter first`
        : `${nodeLabel} needs a decision — watch filter updated, ready to retry`;
    default:
      if (meta.attemptCount > 0) {
        return `${nodeLabel} needs a decision after ${meta.attemptCount} failed ${meta.attemptCount === 1 ? "try" : "tries"}`;
      }
      return `${nodeLabel} needs a decision`;
  }
}

function sessionNeedsKindAndAction(session: SessionPayload): {
  kind: HomeNeedsYouKind;
  actionLabel: string;
} {
  const badge = toSessionBadge(session.badge);
  switch (badge) {
    case "waiting-for-input":
      return { kind: "session_question", actionLabel: "Answer" };
    case "waiting-for-auth":
      return { kind: "session_permission", actionLabel: "Review" };
    case "failed":
    case "hung":
    case "unhealthy":
      return { kind: "session_failed", actionLabel: "Open" };
    default:
      return { kind: "session_attention", actionLabel: "Open" };
  }
}

export function loopAttentionKey(
  workspaceId: string | undefined,
  runId: string,
  nodeId: string,
  itemIndex: number
): string {
  return `${workspaceId ?? ""}:${runId}:${nodeId}:${itemIndex}`;
}

export interface ProjectHomeNeedsYouInput {
  sessions: readonly SessionPayload[];
  loopRequests: readonly LoopRequest[];
  loopNodes: readonly HomeLoopAttentionNode[];
  bellItems: readonly AttentionNotification[];
  allProjects: boolean;
  fallbackWorkspaceId: string;
  workspaceNames: ReadonlyMap<string, string>;
}

/**
 * Projects sessions, Loop requests, deduplicated Loop attention/quarantined nodes,
 * and retired `task.run.pre_claim` safety hooks into one newest-first Needs you list.
 */
export function projectHomeNeedsYouItems(input: ProjectHomeNeedsYouInput): {
  items: HomeNeedsYouItem[];
  uniqueLoopNodeCount: number;
  safetyHookCount: number;
} {
  const sessionNotificationById = new Map<string, string>();
  const safetyHooks: HomeNeedsYouItem[] = [];

  for (const notification of input.bellItems) {
    if (notification.kind === "session" && !notification.finished) {
      sessionNotificationById.set(notification.source_id, notification.id);
    } else if (notification.kind === "retired-hook") {
      safetyHooks.push({
        id: `safety-hook:${notification.id}`,
        kind: "safety_hook",
        title: notification.title,
        sentence:
          notification.detail?.trim() ||
          "This safety hook stopped blocking. Add a new one to keep the check.",
        occurredAt: notification.occurred_at,
        workspaceId: notification.workspace_id || undefined,
        project: projectOf(input.allProjects, notification.workspace_id, input.workspaceNames),
        actionLabel: "Review hook",
        link: { kind: "hooks" },
        notificationId: notification.id,
        canMarkRead: true,
        skipsClearAll: true,
      });
    }
  }

  const sessionItems: HomeNeedsYouItem[] = input.sessions.map(session => {
    const { kind, actionLabel } = sessionNeedsKindAndAction(session);
    const badge = toSessionBadge(session.badge);
    const reason =
      pendingInteractionReason(session) ??
      sessionBadgeSignal(badge, session.waiting_on).displayLabel;
    const notificationId = sessionNotificationById.get(session.id);
    return {
      id: `session:${session.id}`,
      kind,
      title: getSessionDisplayTitle(session),
      sentence: reason,
      occurredAt: session.attention_changed_at ?? session.updated_at,
      workspaceId: session.workspace_id || undefined,
      project: projectOf(input.allProjects, session.workspace_id, input.workspaceNames),
      actionLabel,
      link: {
        kind: "session",
        agentName: session.agent_name,
        sessionId: session.id,
        workspaceId: session.workspace_id || undefined,
      },
      notificationId,
      canMarkRead: Boolean(notificationId),
    };
  });

  const requestKeys = new Set<string>();
  const requestItems: HomeNeedsYouItem[] = input.loopRequests.map(request => {
    const workspaceId = request.workspace_id?.trim() || input.fallbackWorkspaceId;
    const key = loopAttentionKey(
      workspaceId,
      request.loop_run_id,
      request.node_id,
      request.item_index
    );
    requestKeys.add(key);
    const isReview = request.kind === "review";
    const prompt = request.prompt?.trim();
    return {
      id: `loop-request:${key}`,
      kind: isReview ? "loop_review" : "loop_question",
      title: request.loop_name?.trim() || request.loop_run_id,
      sentence: prompt || (isReview ? "waiting for your review" : "waiting for your answer"),
      occurredAt: request.opened_at,
      expiresAt: request.expires_at ?? undefined,
      workspaceId: workspaceId || undefined,
      project: projectOf(input.allProjects, workspaceId, input.workspaceNames),
      actionLabel: isReview ? "Review" : "Answer",
      link: {
        kind: "loop_run",
        runId: request.loop_run_id,
        workspaceId: workspaceId || undefined,
      },
      canMarkRead: false,
    };
  });

  const seenNodeKeys = new Set<string>();
  const nodeItems: HomeNeedsYouItem[] = [];
  for (const node of input.loopNodes) {
    const workspaceId = node.workspace_id?.trim() || input.fallbackWorkspaceId;
    const key = loopAttentionKey(workspaceId, node.loop_run_id, node.node_id, node.item_index);
    if (requestKeys.has(key) || seenNodeKeys.has(key)) continue;
    seenNodeKeys.add(key);

    const nodeLabel = humanizeNodeId(node.node_id);
    const quarantined = node.control?.quarantined === true || node.state === "quarantined";
    if (quarantined) {
      const meta = parseQuarantineMeta(node.control?.quarantine_entry);
      const mutationWorkspaceId = workspaceId || USER_SCOPE_SELECTOR;
      const canRetry = !meta.needsWatchAmend;
      nodeItems.push({
        id: `loop-node:${key}`,
        kind: "loop_quarantined",
        title: node.loop_name?.trim() || node.loop_run_id,
        sentence: quarantineSentence(nodeLabel, meta),
        occurredAt: node.control?.quarantined_at ?? node.state_at,
        workspaceId: workspaceId || undefined,
        project: projectOf(input.allProjects, workspaceId, input.workspaceNames),
        actionLabel: canRetry ? "Retry" : "Open",
        link: {
          kind: "loop_run",
          runId: node.loop_run_id,
          workspaceId: workspaceId || undefined,
        },
        canMarkRead: false,
        ...(canRetry
          ? {
              retryTarget: {
                workspaceId: mutationWorkspaceId,
                runId: node.loop_run_id,
                nodeId: node.node_id,
                itemIndex: node.item_index,
              },
            }
          : {}),
      });
      continue;
    }

    const flag = node.control?.attention_flag ?? "";
    const reason =
      ATTENTION_FLAG_SENTENCE[flag] ??
      node.control?.attention_reason?.trim() ??
      "needs your attention";
    nodeItems.push({
      id: `loop-node:${key}`,
      kind: "loop_attention",
      title: node.loop_name?.trim() || node.loop_run_id,
      sentence: `${nodeLabel} — ${reason}`,
      occurredAt: node.state_at,
      workspaceId: workspaceId || undefined,
      project: projectOf(input.allProjects, workspaceId, input.workspaceNames),
      actionLabel: "Open",
      link: {
        kind: "loop_run",
        runId: node.loop_run_id,
        workspaceId: workspaceId || undefined,
      },
      canMarkRead: false,
    });
  }

  const items = [...sessionItems, ...requestItems, ...nodeItems, ...safetyHooks].sort(
    (left, right) => {
      const leftAt = Date.parse(left.occurredAt);
      const rightAt = Date.parse(right.occurredAt);
      const leftMs = Number.isNaN(leftAt) ? 0 : leftAt;
      const rightMs = Number.isNaN(rightAt) ? 0 : rightAt;
      if (rightMs !== leftMs) return rightMs - leftMs;
      return left.id.localeCompare(right.id);
    }
  );

  return {
    items,
    uniqueLoopNodeCount: nodeItems.length,
    safetyHookCount: safetyHooks.length,
  };
}

/** True when at least one row can be dismissed by Clear all (safety hooks and Loop rows skip it). */
export function hasClearableNeedsYouItems(items: readonly HomeNeedsYouItem[]): boolean {
  return items.some(item => item.canMarkRead && !item.skipsClearAll);
}
