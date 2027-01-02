import {
  interactionBlocksAgent,
  pendingInteractions,
  resolveSessionTitle,
  restartReason,
  type PendingInteraction,
  type RestartReason,
} from "@compozy/client-core";
import type { AlwaysOnLineTone } from "@compozy/client-core/always-on";
import { humanizeAgentSlug, type AgentAvatarState } from "@compozy/client-core/identity";
import * as status from "@compozy/i18n/messages/session_status";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_list";

import { runtimeModelLabel, sessionRuntimeProjection } from "@/data/session-runtime";
import type { SessionSummary } from "@/data/sessions";
import { pluralForm } from "@/lib/plural";
import { formatShortTime } from "@/lib/time";

import { sessionPlace, sessionTitle, type SessionGlyph } from "../session-status";
import type { ChildBranch } from "./session-list-items";
import type { ListedSession } from "./session-threads";

/** Label chips on a row. The session sheet shows all of them. */
export const ROW_LABEL_LIMIT = 2;

/** What the second line says after the agent: the state in words, or what the session runs. */
export interface RowDetail {
  text: string;
  tone: "attention" | "failed" | "warning" | "working" | "model" | "quiet";
}

export interface RowView {
  title: string;
  /** The title of the session of an always-on agent, when it says more than the agent. */
  subtitle: string | null;
  /** The project, with the profile when it is not the default one. Null under a parent, which
   * already names it. */
  project: string | null;
  glyph: SessionGlyph;
  needsYou: boolean;
  detail: RowDetail;
  notes: string[];
  time: string;
  /** What waits for the user on an always-on agent. It takes the place of the time. 0 shows the time. */
  attentionCount: number;
  labels: { id: string; name: string; color: string }[];
  /** Labels that do not fit on the row. */
  moreLabels: number;
  pullRequest: { number: number; state: string } | null;
  accessibilityLabel: string;
}

/** What the computer watches in a session. A kind that this build does not know keeps its name. */
function sourceName(kind: string, locale: Locale): string {
  switch (kind) {
    case "agent_progress":
      return m.mobile_list_source_agent_progress({}, { locale });
    case "tool_running":
      return m.mobile_list_source_tool_running({}, { locale });
    case "active_child":
      return m.mobile_list_source_active_child({}, { locale });
    case "loop_run":
      return m.mobile_list_source_loop_run({}, { locale });
    case "task_lease":
      return m.mobile_list_source_task_lease({}, { locale });
    case "scheduled_wait":
      return m.mobile_list_source_scheduled_wait({}, { locale });
    case "active_monitor":
      return m.mobile_list_source_active_monitor({}, { locale });
    case "awaiting_reply":
      return m.mobile_list_source_awaiting_reply({}, { locale });
    case "held_permission":
      return m.mobile_list_source_held_permission({}, { locale });
    case "held_input":
      return m.mobile_list_source_held_input({}, { locale });
    case "provider_quota":
      return m.mobile_list_source_quota_wait({}, { locale });
    default:
      return kind.replaceAll("_", " ");
  }
}

const SOURCE_RANK: Record<string, number> = { attention: 0, stale: 1, unknown: 2 };

/** A sentence can start with the name of a source. */
const capitalize = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);

const RESTART_REASONS: Record<
  RestartReason,
  (inputs: Record<string, never>, options: { locale: Locale }) => string
> = {
  interruption_too_old: status.session_status_restart_interruption_too_old,
  operator_stop: status.session_status_restart_operator_stop,
  crash_loop: status.session_status_restart_crash_loop,
  attempt_limit: status.session_status_restart_attempt_limit,
  disabled: status.session_status_restart_disabled,
  archived: status.session_status_restart_archived,
  permissions_changed: status.session_status_restart_permissions_changed,
  directory_missing: status.session_status_restart_directory_missing,
  worktree_missing: status.session_status_restart_worktree_missing,
  provider_unavailable: status.session_status_restart_provider_unavailable,
  question_expired: status.session_status_restart_question_expired,
  // The phone has no Continue button, so the text names the computer.
  continuation_failed: m.mobile_list_restart_continuation_failed,
  unknown: status.session_status_restart_unknown,
};

/** How the last turn ended, when the computer names it as the cause. */
function turnEndCause(
  { attention, restart }: Pick<SessionSummary, "attention" | "restart">,
  locale: Locale
): string | null {
  if (restart?.state === "interrupted")
    return RESTART_REASONS[restartReason(restart.reason)]({}, { locale });
  if (attention === "ended_early") return m.mobile_list_stopped_before_delivering({}, { locale });
  if (attention === "turn_failed") return m.mobile_list_turn_failed({}, { locale });
  return null;
}

/** Why the computer asks for attention, as on the desktop. Null when it names no cause. */
export function attentionReason(session: SessionSummary, locale: Locale): string | null {
  if (session.attention_acknowledged) return status.session_status_answer_pending({}, { locale });
  const turnEnd = session.badge === "needs-attention" ? turnEndCause(session, locale) : null;
  if (session.returned_from_later_at) {
    return `${m.mobile_list_back_from_later({}, { locale })}${turnEnd ? " (+1)" : ""}`;
  }
  if (session.badge !== "needs-attention") return null;
  const causes: string[] = [];
  if (session.attention === "stop_verification_failed" && session.state !== "stopped") {
    causes.push(m.mobile_list_stop_not_confirmed({}, { locale }));
  } else if (turnEnd) {
    causes.push(turnEnd);
  }
  const sources = (session.supervision?.sources ?? [])
    .filter(source => source.state in SOURCE_RANK)
    .sort((left, right) => SOURCE_RANK[left.state]! - SOURCE_RANK[right.state]!);
  for (const { kind, state, error } of sources) {
    const source = sourceName(kind, locale);
    if (state === "attention" && error?.trim()) {
      causes.push(error.trim());
      continue;
    }
    causes.push(
      capitalize(
        state === "attention"
          ? m.mobile_list_source_blocked({ source }, { locale })
          : state === "stale"
            ? m.mobile_list_source_stale({ source }, { locale })
            : m.mobile_list_source_unknown({ source }, { locale })
      )
    );
  }
  const [first, ...rest] = causes;
  if (!first) return null;
  return rest.length > 0 ? `${first} (+${rest.length})` : first;
}

/** A permission hides the questions that wait behind it, so the row counts them. */
function hiddenQuestions(session: SessionSummary, locale: Locale): string | null {
  if (session.badge !== "waiting-for-auth") return null;
  const count = pendingInteractions(session).filter(
    (interaction: PendingInteraction) =>
      interaction.kind === "clarify" && interactionBlocksAgent(interaction)
  ).length;
  if (count === 0) return null;
  return pluralForm(count, locale) === "one"
    ? m.mobile_list_hidden_questions_one({ count }, { locale })
    : m.mobile_list_hidden_questions_other({ count }, { locale });
}

/** "Opus 5.6 high", with the runtime that the next message switches to. */
export function sessionModelText(session: SessionSummary): string {
  const { current, next } = sessionRuntimeProjection(session.runtime);
  const now = runtimeModelLabel(current);
  const later = runtimeModelLabel(next);
  if (!later) return now;
  return now ? `${now} → ${later}` : later;
}

export function sessionNotes(session: SessionSummary, locale: Locale): string[] {
  const move = session.computer_move;
  if (move?.role === "source" && move.phase === "moved") {
    return [m.mobile_list_moved_to({ name: move.target.computer_name }, { locale })];
  }
  if (session.archived_at) return [m.mobile_list_archived({}, { locale })];
  return session.later ? [status.session_status_in_later({}, { locale })] : [];
}

const AGENT_TONE: Record<AlwaysOnLineTone, RowDetail["tone"]> = {
  accent: "working",
  warning: "warning",
  danger: "failed",
  subtle: "quiet",
};

function detailOf(
  { session, signal, agent, staleLabel }: ListedSession,
  locale: Locale
): RowDetail {
  // Rows of a computer that does not answer are the last known state (US-012.EC-1).
  if (staleLabel !== null) return { text: staleLabel, tone: "quiet" };
  if (agent) return { text: agent.text, tone: AGENT_TONE[agent.line.tone] };
  if (session.attention_acknowledged)
    return { text: status.session_status_answer_pending({}, { locale }), tone: "quiet" };
  if (signal.needsYou) {
    const words = [
      signal.label,
      attentionReason(session, locale),
      hiddenQuestions(session, locale),
    ];
    return {
      text: words.filter(Boolean).join(" · "),
      tone: signal.glyph === "failed" ? "failed" : "attention",
    };
  }
  return { text: sessionModelText(session) || session.agent_name, tone: "model" };
}

type BelowSignal = NonNullable<ChildBranch["signal"]>;

/** The state that a fold hides, in words. */
export function belowLabel(below: BelowSignal, locale: Locale): string {
  switch (below) {
    case "attention":
      return m.mobile_list_below_needs_you({}, { locale });
    case "failed":
      return m.mobile_list_below_failed({}, { locale });
    case "running":
      return m.mobile_list_below_working({}, { locale });
  }
}

/**
 * The state of folded children and of subagents, which have no visible row of their own. It
 * replaces a weaker state of the session.
 */
function signalBelow({ session, signal }: ListedSession, branch: ChildBranch | null) {
  const folded: BelowSignal | null = branch && !branch.open ? branch.signal : null;
  const below = folded ?? ((session.subagent_summary?.live ?? 0) > 0 ? "running" : null);
  if (!below || signal.glyph === "attention" || signal.glyph === below) return null;
  if (signal.glyph === "failed" && below !== "attention") return null;
  return below;
}

/** The pose of the agent's face for the state of its session. */
export function faceState(glyph: SessionGlyph): "working" | "needs-you" | "failed" | "idle" {
  if (glyph === "running") return "working";
  if (glyph === "attention") return "needs-you";
  return glyph === "failed" ? "failed" : "idle";
}

/** The pose of an always-on agent's face. A computer that does not answer leaves it still. */
export const agentFaceState = ({ agent, staleLabel }: ListedSession): AgentAvatarState =>
  agent && staleLabel === null ? agent.avatarState : "idle";

/** The session title of an always-on agent. Null when it only repeats the name of the agent. */
export function agentSubtitle(session: SessionSummary, name: string): string | null {
  const title = resolveSessionTitle(session);
  const names = [name, session.agent_name, humanizeAgentSlug(session.agent_name)];
  return title && !names.some(own => own.toLowerCase() === title.toLowerCase()) ? title : null;
}

/** Everything that one row draws and says. */
export function rowView(
  row: ListedSession,
  {
    child,
    branch,
    now,
    locale,
    agentName = humanizeAgentSlug(row.session.agent_name),
  }: {
    child: boolean;
    branch: ChildBranch | null;
    now: Date;
    locale: Locale;
    /** The name that the user gave the agent. */
    agentName?: string;
  }
): RowView {
  const { session, signal, agent, staleLabel, computerName } = row;
  const live = staleLabel === null;
  const below = live ? signalBelow(row, branch) : null;
  const title = agent ? agentName : sessionTitle(session, locale);
  const subtitle = agent && agentSubtitle(session, agentName);
  const project = sessionPlace(session, locale);
  const detail = detailOf(row, locale);
  const notes = sessionNotes(session, locale);
  const time = formatShortTime(new Date(session.updated_at), now, locale);
  const labels = (session.session_labels ?? []).filter(label => !label.archived);
  const pullRequest = session.pull_request ?? null;
  const word = detail.tone === "model" ? signal.label : detail.text;
  const status = below ? `${word}, ${belowLabel(below, locale)}` : word;
  return {
    title,
    subtitle,
    project: child ? null : project,
    glyph: live ? (below ?? signal.glyph) : "idle",
    needsYou: live && signal.glyph === "attention",
    detail,
    notes,
    time,
    attentionCount: live ? (agent?.attentionCount ?? 0) : 0,
    labels: labels.slice(0, ROW_LABEL_LIMIT),
    moreLabels: Math.max(0, labels.length - ROW_LABEL_LIMIT),
    pullRequest: pullRequest && { number: pullRequest.number, state: pullRequest.state },
    accessibilityLabel: [
      title,
      agent && m.mobile_list_always_on_agent({}, { locale }),
      subtitle,
      [project, computerName].filter(Boolean).join(" · "),
      status,
      ...notes,
      !agent && session.agent_name,
      !agent && sessionModelText(session),
      pullRequest && m.mobile_list_pull_request({ number: pullRequest.number }, { locale }),
      ...labels.map(label => label.name),
      time,
    ]
      .filter(Boolean)
      .join(", "),
  };
}
