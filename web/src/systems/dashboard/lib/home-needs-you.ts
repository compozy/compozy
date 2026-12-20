import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/dashboard";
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

const ATTENTION_FLAG_SENTENCE = (locale: Locale): Record<string, string> => ({
  get silence() {
    return m.dashboard_no_activity_for_a_while({}, { locale });
  },
  get dependency_quarantined() {
    return m.dashboard_waiting_on_a_step_that_needs_a_decision({}, { locale });
  },
  get expired_wait() {
    return m.dashboard_waited_too_long_with_no_fallback({}, { locale });
  },
});

function projectOf(
  allProjects: boolean,
  workspaceId: string | undefined,
  workspaceNames: ReadonlyMap<string, string>,
  locale: Locale
): HomeRunCardProject | undefined {
  if (!allProjects) return undefined;
  return {
    badge: workspaceBadgeIdentity(workspaceId, workspaceNames, locale),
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

function quarantineSentence(
  nodeLabel: string,
  meta: ParsedQuarantineMeta,
  locale: Locale = getLocale()
): string {
  switch (meta.reason) {
    case "upgrade_unclassified":
      return m.dashboard_node_label_needs_a_decision_couldnt_be_matched(
        { node_label: nodeLabel },
        { locale }
      );
    case "retired_task_gate":
      return m.dashboard_node_label_needs_a_decision_retired_task_gate(
        { node_label: nodeLabel },
        { locale }
      );
    case "retired_watch_event":
      return meta.needsWatchAmend
        ? m.dashboard_node_label_needs_a_decision_change_its_retired(
            { node_label: nodeLabel },
            { locale }
          )
        : m.dashboard_node_label_needs_a_decision_watch_event_updated(
            { node_label: nodeLabel },
            { locale }
          );
    case "retired_watch_field":
      return meta.needsWatchAmend
        ? m.dashboard_node_label_needs_a_decision_change_its_retired_watch_filter_first(
            {
              node_label: nodeLabel,
            },
            { locale }
          )
        : m.dashboard_node_label_needs_a_decision_watch_filter_updated(
            { node_label: nodeLabel },
            { locale }
          );
    default:
      if (meta.attemptCount > 0) {
        return meta.attemptCount === 1
          ? m.dashboard_one_attempt({ node: nodeLabel }, { locale })
          : m.dashboard_many_attempts({ node: nodeLabel, count: meta.attemptCount }, { locale });
      }
      return m.dashboard_node_label_needs_a_decision({ node_label: nodeLabel }, { locale });
  }
}

function sessionNeedsKindAndAction(
  session: SessionPayload,
  locale: Locale = getLocale()
): {
  kind: HomeNeedsYouKind;
  actionLabel: string;
} {
  const badge = toSessionBadge(session.badge);
  switch (badge) {
    case "waiting-for-input":
      return { kind: "session_question", actionLabel: m.dashboard_answer({}, { locale }) };
    case "waiting-for-auth":
      return { kind: "session_permission", actionLabel: m.dashboard_review({}, { locale }) };
    case "failed":
    case "hung":
    case "unhealthy":
      return { kind: "session_failed", actionLabel: m.dashboard_open({}, { locale }) };
    default:
      return { kind: "session_attention", actionLabel: m.dashboard_open({}, { locale }) };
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
export function projectHomeNeedsYouItems(
  input: ProjectHomeNeedsYouInput,
  locale: Locale = getLocale()
): {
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
          m.dashboard_this_safety_hook_stopped_blocking_add_a_new({}, { locale }),
        occurredAt: notification.occurred_at,
        workspaceId: notification.workspace_id || undefined,
        project: projectOf(
          input.allProjects,
          notification.workspace_id,
          input.workspaceNames,
          locale
        ),
        actionLabel: m.dashboard_review_hook({}, { locale }),
        link: { kind: "hooks" },
        notificationId: notification.id,
        canMarkRead: true,
        skipsClearAll: true,
      });
    }
  }

  const sessionItems: HomeNeedsYouItem[] = input.sessions.map(session => {
    const { kind, actionLabel } = sessionNeedsKindAndAction(session, locale);
    const badge = toSessionBadge(session.badge);
    const reason =
      pendingInteractionReason(session) ??
      sessionBadgeSignal(badge, session.waiting_on, locale).displayLabel;
    const notificationId = sessionNotificationById.get(session.id);
    return {
      id: `session:${session.id}`,
      kind,
      title: getSessionDisplayTitle(session),
      sentence: reason,
      occurredAt: session.attention_changed_at ?? session.updated_at,
      workspaceId: session.workspace_id || undefined,
      project: projectOf(input.allProjects, session.workspace_id, input.workspaceNames, locale),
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
      sentence:
        prompt ||
        (isReview
          ? m.dashboard_waiting_for_your_review_9({}, { locale })
          : m.dashboard_waiting_for_your_answer_9({}, { locale })),
      occurredAt: request.opened_at,
      expiresAt: request.expires_at ?? undefined,
      workspaceId: workspaceId || undefined,
      project: projectOf(input.allProjects, workspaceId, input.workspaceNames, locale),
      actionLabel: isReview
        ? m.dashboard_review({}, { locale })
        : m.dashboard_answer({}, { locale }),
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
        sentence: quarantineSentence(nodeLabel, meta, locale),
        occurredAt: node.control?.quarantined_at ?? node.state_at,
        workspaceId: workspaceId || undefined,
        project: projectOf(input.allProjects, workspaceId, input.workspaceNames, locale),
        actionLabel: canRetry
          ? m.dashboard_retry({}, { locale })
          : m.dashboard_open({}, { locale }),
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
      ATTENTION_FLAG_SENTENCE(locale)[flag] ??
      node.control?.attention_reason?.trim() ??
      m.dashboard_needs_your_attention({}, { locale });
    nodeItems.push({
      id: `loop-node:${key}`,
      kind: "loop_attention",
      title: node.loop_name?.trim() || node.loop_run_id,
      sentence: `${nodeLabel} — ${reason}`,
      occurredAt: node.state_at,
      workspaceId: workspaceId || undefined,
      project: projectOf(input.allProjects, workspaceId, input.workspaceNames, locale),
      actionLabel: m.dashboard_open({}, { locale }),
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
