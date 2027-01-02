import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_commands";
/**
 * Pure attention derivation for the shell: bell sections, badge counts, and the
 * row projections every attention surface renders.
 *
 * Two authority rules hold here and nowhere else:
 *
 * 1. **Counts come from the daemon's summary projection, never from row pages.**
 *    Rows are cursor-paginated, so counting them would drift the moment the
 *    operator passes a page boundary. `GET /api/sessions/attention-summary`
 *    returns exact cross-workspace totals and is the only session count source.
 * 2. **Staleness is first-class.** A stale source contributes zero to every
 *    count and fires no notification, but its already-listed rows stay
 *    renderable and clickable as a fallback jump (US-005.EC-2) — marked stale
 *    rather than silently dropped.
 *
 * `done` lives in its own Finished section and never inflates needs-you.
 */
import {
  getSessionDisplayTitle,
  isFinishedBadge,
  isNeedsYouBadge,
  pendingInteractionReason,
  sessionSignal,
  toSessionBadge,
  type SessionBadgeToken,
  type SessionPayload,
} from "@/systems/session";
import type { MCPAuthNoticeTarget } from "@/systems/settings";
import type { LoopRequestAttentionItem } from "@/systems/loops";

import { terminalInputAttentionTitle } from "@/systems/terminal";

import { compareAttentionRecency } from "./attention-order";

export interface OsAttentionBadges {
  sessions?: number;
  loops?: number;
  terminal?: number;
  browser?: number;
  browserLogins?: number;
  /** A page of any Browser plays sound that this app can hear. */
  browserAudible?: boolean;
}

export interface OsSessionAttentionRow {
  notificationId?: string;
  kind: "session";
  id: string;
  title: string;
  agentName: string;
  workspaceId: string;
  /** Human workspace name when known, else the id — never a fabricated label. */
  workspaceLabel: string;
  badge: SessionBadgeToken;
  /** Sanitized pending-interaction title, else the state word. */
  reason: string;
  changedAt: string;
  /** Muted workspaces keep their rows and counts; only delivery is silenced. */
  muted: boolean;
  /** Source disconnected: the row still jumps, but it counts for nothing. */
  stale: boolean;
}

export interface OsLoopNodeAttentionRow {
  kind: "loop-node";
  id: string;
  workspaceId?: string;
  workspaceLabel?: string;
  runId?: string;
  title: string;
  state: "waiting" | "quarantined" | "attention";
  /** Why it stopped, in plain words; without it the row names the state. */
  reason?: string;
  changedAt?: string;
}

export interface OsLoopRequestAttentionRow {
  kind: "loop-request";
  id: string;
  title: string;
  workspaceId: string;
  workspaceLabel: string;
  runId: string;
  loopName: string;
  nodeId: string;
  itemIndex: number;
  requestKind: "ask" | "review";
  /** What the Loop wants, in plain words; without it the row names the kind. */
  reason?: string;
  openedAt: string;
  expiresAt?: string;
  stale: boolean;
}

export interface OsTerminalInputAttentionSource {
  id: string;
  terminal_id: string;
  workspace_id?: string;
  reason: string;
  redacted: boolean;
  requested_at: string;
  requester_id: string;
}

export interface OsTerminalInputAttentionRow {
  kind: "terminal-input";
  id: string;
  notificationId?: string;
  /** The session that waits. Absent for a terminal that no session started. */
  sessionId?: string;
  /** `sessionId`, and the subagent session that asks when it is another one. */
  waitingSessionIds?: string[];
  /** The session is not known yet, so a notice cannot name it. */
  ownerPending?: boolean;
  title: string;
  agentName: string;
  terminalId: string;
  workspaceId: string;
  workspaceLabel: string;
  reason: string;
  requestedAt: string;
  redacted: boolean;
  stale: boolean;
}

/**
 * A workspace's layout moved to tabs: told once, in the bell. It has nowhere to open; reading it
 * acknowledges the move for every client.
 */
export interface OsLayoutUpgradeAttentionRow {
  kind: "layout-upgrade";
  id: string;
  /** The bell item's occurrence id: what reading it acknowledges and what its toast is once for. */
  notificationId?: string;
  title: string;
  workspaceId: string;
  workspaceLabel: string;
  /** What the upgrade did, in the counts it reported. */
  reason: string;
  occurredAt: string;
  stale: boolean;
}

export interface OsAutomationFailureAttentionRow {
  kind: "automation-failure";
  id: string;
  automationId: string;
  automationKind: "job" | "trigger";
  title: string;
  workspaceId: string;
  workspaceLabel: string;
  reason: string;
  occurredAt: string;
  stale: boolean;
}

export interface OsOperatorNoticeAttentionRow {
  kind: "operator-notice";
  id: string;
  /** Empty if the notice names no session. */
  sessionId: string;
  /** What the notice is about, if it is not its session. */
  resource?: string;
  /** What the notice asks for, in the words of the daemon. */
  action?: string;
  title: string;
  workspaceId: string;
  workspaceLabel: string;
  reason: string;
  occurredAt: string;
  stale: boolean;
}

/**
 * A retired `task.run.pre_claim` safety hook that no longer blocks claims.
 * Clear all skips it; only its own mark-as-read clears it.
 */
export interface OsRetiredHookAttentionRow {
  kind: "retired-hook";
  id: string;
  notificationId?: string;
  title: string;
  workspaceId: string;
  workspaceLabel: string;
  reason: string;
  occurredAt: string;
  stale: boolean;
}

/**
 * A remote MCP provider ended a server's sign-in. The row opens that server in Settings › MCP
 * servers, where Reauthorize signs in again; a new sign-in or a logout clears it.
 */
export interface OsMcpAuthAttentionRow {
  kind: "mcp-auth";
  /** The occurrence id: one ended grant, also what reading it acknowledges. */
  id: string;
  notificationId?: string;
  title: string;
  workspaceId: string;
  workspaceLabel: string;
  /** "Sign in again · HTTP 400 invalid_grant": never the provider's description. */
  reason: string;
  occurredAt: string;
  stale: boolean;
  target: MCPAuthNoticeTarget;
}

export type OsAttentionRow = (
  | OsSessionAttentionRow
  | OsLoopNodeAttentionRow
  | OsLoopRequestAttentionRow
  | OsTerminalInputAttentionRow
  | OsLayoutUpgradeAttentionRow
  | OsAutomationFailureAttentionRow
  | OsOperatorNoticeAttentionRow
  | OsRetiredHookAttentionRow
  | OsMcpAuthAttentionRow
) & { notificationId?: string };

export interface OsAttentionSections {
  /** Questions, permissions, failures, loop nodes, retired safety hooks. */
  needsYou: OsAttentionRow[];
  /** Finished-unseen sessions and news that asks nothing (a layout upgrade) — visible, never counted. */
  finished: (OsSessionAttentionRow | OsLayoutUpgradeAttentionRow)[];
}

/** Rows that Clear all leaves alone until acknowledged individually. */
export function isClearAllSkippedRow(row: OsAttentionRow): boolean {
  return row.kind === "retired-hook";
}

/** True when at least one listed notification can be cleared by Clear all. */
export function hasBulkClearableNotifications(sections: OsAttentionSections): boolean {
  return sections.finished.length > 0 || sections.needsYou.some(row => !isClearAllSkippedRow(row));
}

export interface OsAttentionSummary {
  needsYou: number;
  finished: number;
}

const LOOP_NODE_ATTENTION_ROWS = (locale: Locale): readonly OsLoopNodeAttentionRow[] => [
  {
    kind: "loop-node",
    id: "waiting",
    get title() {
      return m.shell_commands_loop_nodes_waiting_on_you({}, { locale });
    },
    state: "waiting",
  },
  {
    kind: "loop-node",
    id: "attention",
    get title() {
      return m.shell_commands_loop_nodes_needing_attention({}, { locale });
    },
    state: "attention",
  },
];

/** The needs-you class: a question, a permission gate, or a failure. */
export function isNeedsYouSession(session: SessionPayload, locale: Locale = getLocale()): boolean {
  return isNeedsYouBadge(session.badge, locale);
}

/** Finished-unseen work — the bell's second section. */
export function isFinishedSession(session: SessionPayload, locale: Locale = getLocale()): boolean {
  return isFinishedBadge(session.badge, locale);
}

function visibleCount(count: number, stale: boolean): number | undefined {
  return !stale && count > 0 ? count : undefined;
}

export interface DeriveAttentionBadgesInput {
  /** Exact cross-workspace counts from the daemon; null while unavailable. */
  summary: OsAttentionSummary | null;
  summaryStale: boolean;
  loopsPending?: number;
}

export function deriveAttentionBadges(input: DeriveAttentionBadgesInput): OsAttentionBadges {
  const loops = visibleCount(input.loopsPending ?? 0, false);
  return {
    sessions: visibleCount(input.summary?.needsYou ?? 0, input.summaryStale),
    ...(loops === undefined ? {} : { loops }),
  };
}

export interface DeriveAttentionSectionsInput {
  /** Cross-workspace needs-you and finished sessions, already fetched. */
  sessions: readonly SessionPayload[];
  sessionRowsStale: boolean;
  /** Workspace id → display name. A missing entry falls back to the id. */
  workspaceLabels: ReadonlyMap<string, string>;
  mutedWorkspaceIds: ReadonlySet<string>;
  /** Daemon presence probes — the row renders only when that state has an item. */
  loopWaitingPresent: boolean;
  loopAttentionPresent: boolean;
  loopRequests?: readonly LoopRequestAttentionItem[];
  terminalRequests?: readonly OsTerminalInputAttentionSource[];
  terminalRowsStale?: boolean;
  terminalWorkspaceId?: string;
}

/**
 * Why this row is here, in plain words. The daemon's sanitized pending-interaction
 * title wins; `done` carries the one phrase that explains the marker; anything
 * else uses the localized state label.
 */
function rowReason(
  session: SessionPayload,
  badge: SessionBadgeToken,
  locale: Locale = getLocale()
): string {
  const pending = pendingInteractionReason(session);
  if (pending !== null) return pending;
  if (badge === "done") return m.shell_commands_finished_while_you_were_away_2({}, { locale });
  return sessionSignal(session, locale).displayLabel;
}

function toSessionRow(
  session: SessionPayload,
  input: DeriveAttentionSectionsInput,
  locale: Locale = getLocale()
): OsSessionAttentionRow {
  const workspaceId = session.workspace_id ?? "";
  const badge = toSessionBadge(session.badge);
  return {
    kind: "session",
    id: session.id,
    title: getSessionDisplayTitle(session, undefined, locale),
    agentName: session.agent_name,
    workspaceId,
    workspaceLabel: input.workspaceLabels.get(workspaceId) ?? workspaceId,
    badge,
    reason: rowReason(session, badge, locale),
    changedAt: session.attention_changed_at ?? session.updated_at,
    muted: input.mutedWorkspaceIds.has(workspaceId),
    stale: input.sessionRowsStale,
  };
}

/**
 * Needs you first, Finished second; inside each, the newest transition first.
 * Sections render only when populated — no empty headers.
 */
export function deriveAttentionSections(
  input: DeriveAttentionSectionsInput,
  locale: Locale = getLocale()
): OsAttentionSections {
  const needsYouSessions = input.sessions
    .filter(item => isNeedsYouSession(item, locale))
    .sort(compareAttentionRecency);
  const finishedSessions = input.sessions
    .filter(item => isFinishedSession(item, locale))
    .sort(compareAttentionRecency);

  const loopRows: OsLoopNodeAttentionRow[] = [];
  if (input.loopWaitingPresent) loopRows.push(LOOP_NODE_ATTENTION_ROWS(locale)[0]);
  if (input.loopAttentionPresent) loopRows.push(LOOP_NODE_ATTENTION_ROWS(locale)[1]);

  const requestRows: OsLoopRequestAttentionRow[] = (input.loopRequests ?? []).map(
    ({ request, workspaceId, workspaceLabel, stale }) => ({
      kind: "loop-request",
      id: `${workspaceId}:${request.loop_run_id}:${request.node_id}:${request.item_index}`,
      title: request.node_id,
      workspaceId,
      workspaceLabel,
      runId: request.loop_run_id,
      loopName: request.loop_name?.trim() || request.loop_run_id,
      nodeId: request.node_id,
      itemIndex: request.item_index,
      requestKind: request.kind === "review" ? "review" : "ask",
      openedAt: request.opened_at,
      ...(request.expires_at ? { expiresAt: request.expires_at } : {}),
      stale,
    })
  );

  const terminalRows: OsTerminalInputAttentionRow[] = [];
  for (const request of input.terminalRequests ?? []) {
    const workspaceId = request.workspace_id?.trim() || input.terminalWorkspaceId || "";
    terminalRows.push({
      kind: "terminal-input",
      id: request.id,
      title: terminalInputAttentionTitle(request.redacted, locale),
      agentName: request.requester_id,
      terminalId: request.terminal_id,
      workspaceId,
      workspaceLabel: input.workspaceLabels.get(workspaceId) ?? workspaceId,
      reason: request.reason,
      requestedAt: request.requested_at,
      redacted: request.redacted,
      stale: input.terminalRowsStale === true,
    });
  }

  return {
    needsYou: [
      ...needsYouSessions.map(session => toSessionRow(session, input, locale)),
      ...requestRows,
      ...loopRows,
      ...terminalRows,
    ],
    finished: finishedSessions.map(session => toSessionRow(session, input, locale)),
  };
}

export function attentionCount(badges: OsAttentionBadges): number {
  return (badges.sessions ?? 0) + (badges.loops ?? 0) + (badges.terminal ?? 0);
}
