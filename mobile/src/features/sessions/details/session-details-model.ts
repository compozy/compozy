import { humanizeAgentSlug } from "@compozy/client-core/identity";
import type { Locale } from "@compozy/i18n";
import { mobile_composer_worktree_missing } from "@compozy/i18n/messages/mobile_composer";
import * as m from "@compozy/i18n/messages/mobile_details";

import { missingWorktreeError } from "@/data/api-error";
import { runtimeModelLabel, sessionRuntimeProjection } from "@/data/session-runtime";
import type { SessionRef, SessionSummary } from "@/data/sessions";
import { permissionTitle } from "@/features/needs-you/permission-request";
import { permissionToolName } from "@/features/needs-you/terminal-request";
import { numberFormat } from "@/lib/number-format";
import { pluralForm } from "@/lib/plural";
import { formatShortTime } from "@/lib/time";

import { agentSummary, rowSignal } from "../list/session-agent-rows";
import { agentSubtitle } from "../list/session-row-model";
import { listParentId } from "../list/session-threads";
import {
  projectName,
  sessionStatus,
  sessionTitle,
  staleStatus,
  type SessionSignal,
} from "../session-status";
import { pullRequestStatus, type PullRequestStatus } from "./pull-request-status";

export interface DetailLabel {
  id: string;
  name: string;
  color: string;
}

/** One short fact of the "Activity" group. */
export interface ActivityFact {
  id: "tool" | "quiet" | "waiting" | "queue" | "subagents" | "processes" | "monitors" | "later";
  label: string;
  value: string;
}

export interface ChildSession {
  ref: SessionRef;
  title: string;
  agentName: string;
  provider: string | null;
  signal: SessionSignal;
  /** The state in words when it needs the person, and the model otherwise. */
  detail: string;
  time: string;
}

export interface SessionDetails {
  ref: SessionRef;
  title: string;
  /** The title of the session of an always-on agent, when it says more than the agent. */
  subtitle: string | null;
  agentName: string;
  signal: SessionSignal;
  /** Start of the running turn. The sheet counts from it. */
  workingSince: string | null;
  failure: string | null;
  provider: string | null;
  model: string | null;
  /** What the next message runs, while it differs from `model`. */
  nextModel: string | null;
  project: string | null;
  branch: string | null;
  pullRequest: { number: number; url: string; status: PullRequestStatus } | null;
  /** Null for zero or one linked pull request, which `pullRequest` already shows. */
  linkedPullRequests: string | null;
  parent: { ref: SessionRef; title: string } | null;
  labels: DetailLabel[];
  activity: ActivityFact[];
  children: ChildSession[];
  /** Child sessions that the phone did not load. */
  moreChildren: number;
}

export interface SessionDetailsInput {
  computerId: string;
  summary: SessionSummary;
  /** Every loaded session of the same computer. */
  listed: readonly SessionSummary[];
  /** Status line of a computer that does not answer. The session is then its last known state. */
  staleLabel?: string | null;
  /** The name that the user gave the agent. */
  agentLabel?: string;
  now: Date;
  locale: Locale;
}

const text = (value: string | null | undefined) => value?.trim() || null;

const needYou = (count: number, locale: Locale) =>
  pluralForm(count, locale) === "one"
    ? m.mobile_details_need_you_one({ count }, { locale })
    : m.mobile_details_need_you_other({ count }, { locale });

function failedSubagents(count: number, locale: Locale): string {
  return pluralForm(count, locale) === "one"
    ? m.mobile_details_subagents_failed_one({ count }, { locale })
    : m.mobile_details_subagents_failed_other({ count }, { locale });
}

function subagentsText(summary: SessionSummary["subagent_summary"], locale: Locale): string | null {
  if (!summary || summary.total === 0) return null;
  const { total: count, live, attention, failed } = summary;
  const parts = [
    live > 0 && m.mobile_details_subagents_working({ count: live }, { locale }),
    attention > 0 && needYou(attention, locale),
    failed > 0 && failedSubagents(failed, locale),
  ].filter(Boolean);
  if (parts.length > 0) return parts.join(" · ");
  return pluralForm(count, locale) === "one"
    ? m.mobile_details_subagents_finished_one({ count }, { locale })
    : m.mobile_details_subagents_finished_other({ count }, { locale });
}

function processesText(summary: SessionSummary["process_summary"], locale: Locale): string | null {
  if (!summary?.supported) return null;
  const count = summary.trees ?? summary.background + summary.terminals;
  if (count === 0) return null;
  const running = m.mobile_details_processes_running({ count }, { locale });
  if (summary.ports.length === 0) return running;
  const ports = summary.ports.join(", ");
  const named =
    pluralForm(summary.ports.length, locale) === "one"
      ? m.mobile_details_ports_one({ ports }, { locale })
      : m.mobile_details_ports_other({ ports }, { locale });
  return `${running} · ${named}`;
}

function monitorsText(count: number, locale: Locale): string | null {
  if (count === 0) return null;
  return pluralForm(count, locale) === "one"
    ? m.mobile_details_monitors_active_one({ count }, { locale })
    : m.mobile_details_monitors_active_other({ count }, { locale });
}

function laterText(later: SessionSummary["later"], locale: Locale): string | null {
  if (!later) return null;
  const returns = later.return_at
    ? new Date(later.return_at).toLocaleString(locale, {
        month: "short",
        day: "numeric",
        hour: "numeric",
        minute: "2-digit",
      })
    : m.mobile_details_no_return_date({}, { locale });
  return [returns, text(later.reason)].filter(Boolean).join(" · ");
}

function toolText(summary: SessionSummary, locale: Locale): string | null {
  const tool = summary.turn_running ? text(summary.activity?.current_tool) : null;
  return tool && permissionTitle(permissionToolName(null, tool), null, locale);
}

function waitingText({ badge, waiting_on }: SessionSummary, locale: Locale): string | null {
  if (badge !== "waiting" || !waiting_on) return null;
  switch (waiting_on) {
    case "monitor":
      return m.mobile_details_a_monitor({}, { locale });
    case "provider_quota":
      return m.mobile_details_provider_quota({}, { locale });
    default:
      return m.mobile_details_sessions({}, { locale });
  }
}

function activityFacts(summary: SessionSummary, now: Date, locale: Locale): ActivityFact[] {
  const quietSince = summary.supervision?.quiet_warning?.quiet_since;
  const queued = summary.queue?.entries ?? 0;
  const facts: [ActivityFact["id"], string, string | null | false][] = [
    ["tool", m.mobile_details_current_tool({}, { locale }), toolText(summary, locale)],
    [
      "quiet",
      m.mobile_details_quiet_for({}, { locale }),
      quietSince ? formatShortTime(new Date(quietSince), now, locale) : null,
    ],
    ["waiting", m.mobile_details_waiting_on({}, { locale }), waitingText(summary, locale)],
    ["queue", m.mobile_details_queued_messages({}, { locale }), queued > 0 && String(queued)],
    [
      "subagents",
      m.mobile_details_subagents({}, { locale }),
      subagentsText(summary.subagent_summary, locale),
    ],
    [
      "processes",
      m.mobile_details_processes({}, { locale }),
      processesText(summary.process_summary, locale),
    ],
    [
      "monitors",
      m.mobile_details_monitors({}, { locale }),
      monitorsText(summary.monitor_summary?.active ?? 0, locale),
    ],
    ["later", m.mobile_details_later({}, { locale }), laterText(summary.later, locale)],
  ];
  return facts.flatMap(([id, label, value]) => (value ? [{ id, label, value }] : []));
}

function childSession(
  { computerId, staleLabel, now, locale }: SessionDetailsInput,
  session: SessionSummary
): ChildSession {
  const signal = staleLabel ? staleStatus(staleLabel) : sessionStatus(session, locale);
  const model = runtimeModelLabel(sessionRuntimeProjection(session.runtime).current);
  const loud = signal.needsYou || signal.glyph === "failed";
  return {
    ref: { computerId, workspaceId: session.workspace_id, sessionId: session.id },
    title: sessionTitle(session, locale),
    agentName: session.agent_name,
    provider: session.provider,
    signal,
    detail: loud || staleLabel ? signal.label : model || signal.label,
    time: formatShortTime(new Date(session.updated_at), now, locale),
  };
}

type RelatedInput = Omit<SessionDetailsInput, "now" | "staleLabel">;

/** The parent or the source of the session. Null without a title, because nothing names it. */
function relatedSession({ computerId, summary, listed, locale }: RelatedInput, id: string | null) {
  if (!id) return null;
  const loaded = listed.find(session => session.id === id);
  const title = loaded ? sessionTitle(loaded, locale) : text(summary.parent_title);
  if (!title) return null;
  const workspaceId = loaded?.workspace_id ?? summary.workspace_id;
  return { ref: { computerId, workspaceId, sessionId: id }, title };
}

/** The session that this one was forked from. */
export function forkSource(input: RelatedInput) {
  const { lineage } = input.summary;
  return lineage?.kind === "fork" ? relatedSession(input, text(lineage.parent_session_id)) : null;
}

/** Null for zero or one linked pull request, which the pull request row already shows. */
function linkedText(linked: SessionSummary["linked_work"], locale: Locale): string | null {
  if (!linked || linked.pull_requests <= 1) return null;
  const count = m.mobile_details_linked_pull_requests({ count: linked.pull_requests }, { locale });
  return linked.needs_you > 0 ? `${count} · ${needYou(linked.needs_you, locale)}` : count;
}

/** Everything that the details sheet shows. A fact that the phone did not receive is absent. */
export function sessionDetails(input: SessionDetailsInput): SessionDetails {
  const { computerId, summary, listed, staleLabel, now, locale } = input;
  const { agentLabel = humanizeAgentSlug(summary.agent_name) } = input;
  const alwaysOn = Boolean(summary.instance_id);
  const { current, next } = sessionRuntimeProjection(summary.runtime);
  // The labels belong to the top session of a tree. Only the list read carries them, so an open
  // session takes them from its row.
  const labels =
    (listParentId(summary) === null &&
      (summary.session_labels ?? listed.find(({ id }) => id === summary.id)?.session_labels)) ||
    [];
  const children = listed.filter(
    session => session.id !== summary.id && listParentId(session) === summary.id
  );
  const pr = summary.pull_request;
  return {
    ref: { computerId, workspaceId: summary.workspace_id, sessionId: summary.id },
    title: alwaysOn ? agentLabel : sessionTitle(summary, locale),
    subtitle: alwaysOn ? agentSubtitle(summary, agentLabel) : null,
    agentName: summary.agent_name,
    signal: staleLabel
      ? staleStatus(staleLabel)
      : rowSignal(summary, agentSummary(summary, now, locale), locale),
    workingSince: summary.turn_running ? (summary.activity?.turn_started_at ?? null) : null,
    failure: missingWorktreeError(summary.failure?.summary)
      ? mobile_composer_worktree_missing({}, { locale })
      : text(summary.failure?.summary),
    provider: summary.provider,
    model: runtimeModelLabel(current) || null,
    nextModel: runtimeModelLabel(next) || null,
    project: projectName(summary, locale),
    branch: text(summary.branch),
    pullRequest: pr && {
      number: pr.number,
      url: pr.url,
      status: pullRequestStatus(pr, summary.pull_request_lookup, locale),
    },
    linkedPullRequests: linkedText(summary.linked_work, locale),
    parent: relatedSession(input, listParentId(summary)),
    labels: labels
      .filter(label => !label.archived)
      .map(({ id, name, color }) => ({ id, name, color })),
    activity: activityFacts(summary, now, locale),
    children: children.map(session => childSession(input, session)),
    moreChildren: Math.max(0, (summary.children?.total ?? 0) - children.length),
  };
}

/** "76k", "1.2M", or the exact number below one thousand. iOS ignores the compact notation. */
export function formatTokens(value: number, locale: Locale): string {
  const number = numberFormat(locale, { maximumFractionDigits: 1 });
  if (value < 1_000) return number.format(Math.round(value));
  // From 999,500 the thousands round up to a million.
  if (value < 999_500) {
    const count = number.format(Math.round(value / 1_000));
    return m.mobile_details_tokens_thousands({ count }, { locale });
  }
  const count = number.format(Math.round(value / 100_000) / 10);
  return m.mobile_details_tokens_millions({ count }, { locale });
}
