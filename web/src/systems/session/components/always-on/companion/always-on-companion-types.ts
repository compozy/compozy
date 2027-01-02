import { webLink } from "@compozy/client-core/always-on";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_background";
import { localeFormatter, type AgentAvatarState, type PillTone } from "@compozy/ui";

import type { ComputerId } from "@/lib/computer-scope";
import {
  agentInstanceAvatarState,
  type AgentInstanceOccurrence,
  type AgentInstancePayload,
  type AgentInstanceReport,
  type UnsatisfiedRead,
} from "@/systems/agent/companion-view";
import { describeSchedule, type AutomationJob } from "@/systems/automation/schedule-view";

import type { AgentMoveNotice } from "../../../lib/agent-move-copy";
import { monthlyHolds } from "../../../lib/companion-budget";
import type { SessionPayload } from "../../../types";
import { activeProposalDisposition } from "../../../lib/session-report";

export interface CompanionScope {
  session?: Pick<SessionPayload, "id" | "effective_permissions" | "workspace_id" | "activity">;
  instance: AgentInstancePayload | null;
  computerId: ComputerId;
  readOnly: boolean;
  archived: boolean;
}

interface PendingSource {
  pendingCount: number;
}

/** Count actionable rows before each group is collapsed. One incomplete read can miss several sources. */
export function companionPendingCount({
  proposals,
  skillReviews,
  unsatisfiedReads,
  needs,
  uncertain,
  followUps,
}: {
  proposals: readonly CompanionProposalItem[];
  skillReviews: readonly CompanionSkillReviewSummary[];
  unsatisfiedReads: readonly UnsatisfiedRead[];
  needs?: PendingSource;
  uncertain?: PendingSource;
  followUps?: PendingSource;
}) {
  const pending = proposals.filter(item => item.picksTracked && item.state === "pending");
  return (
    new Set(pending.map(item => item.id)).size +
    new Set(skillReviews.map(item => item.reviewId)).size +
    (unsatisfiedReads.length > 0 ? 1 : 0) +
    (needs?.pendingCount ?? 0) +
    (uncertain?.pendingCount ?? 0) +
    (followUps?.pendingCount ?? 0)
  );
}

export type CompanionProposalState =
  | "pending"
  | "picked"
  | "auto_accepted"
  | "snoozed"
  | "dismissed";

export interface CompanionProposalItem {
  id: string;
  reportId: string;
  index: number;
  title: string;
  body: string;
  createdAt: string;
  picksTracked: boolean;
  state: CompanionProposalState;
  snoozedUntil?: string;
  autoAcceptNote?: string;
  actionText?: string;
  fact?: string;
  source?: string;
  sourceURL?: string;
  groupKey?: string;
}

export interface CompanionSkillReviewItem {
  reportId: string;
  reviewId: string;
  createdAt: string;
}

export interface CompanionSkillReviewSummary {
  reviewId: string;
  name: string;
  when: string;
  stale?: boolean;
  onReview?: () => void;
}

export interface CompanionBudgetSnapshot {
  spentUsd: number;
  capUsd: number | null;
  usedTokens: number;
  capTokens: number | null;
  hasUnpricedUsage: boolean;
  pausedForBudget: boolean;
  recoveryHold: boolean;
}

export interface CompanionMcpServerView {
  name: string;
  canWrite: boolean;
}

export type CompanionReadPreviewState =
  | { phase: "idle" }
  | { phase: "running"; label?: string; occurrenceId?: string }
  | { phase: "gated"; label?: string; gate: string; message: string }
  | { phase: "error"; label?: string; message: string }
  | { phase: "finished"; label?: string; occurrence: AgentInstanceOccurrence };

const AUTO_ACCEPT_NOTES = (locale: Locale): Record<string, string> => ({
  get inactive() {
    return m.session_background_the_agent_was_paused({}, { locale });
  },
  get no_main() {
    return m.session_background_the_agent_has_no_main_session({}, { locale });
  },
  get limit() {
    return m.session_background_daily_auto_accept_limit_reached({}, { locale });
  },
  get queue_full() {
    return m.session_background_the_agent_is_busy_pick_it_when_ready({}, { locale });
  },
  get unapproved() {
    return m.session_background_waiting_for_your_approval_of_check_in_changes({}, { locale });
  },
});

/** Extract action proposals from projected reports, strictly excluding `skill_review_id` reports. */
export function extractCompanionProposals(
  reports: readonly AgentInstanceReport[],
  nowMs: number,
  locale: Locale
): CompanionProposalItem[] {
  const items: CompanionProposalItem[] = [];
  const seen = new Set<string>();
  for (const report of reports) {
    if (report.kind !== "proposal" || report.skill_review_id) continue;
    const proposals = report.proposals ?? [];
    const picks = report.picks ?? [];
    const dispositions = report.dispositions ?? [];
    const picksTracked = report.picks_tracked === true;

    proposals.forEach((proposal, index) => {
      const id = report.id + ":" + index;
      if (seen.has(id) || (proposal.held_until && Date.parse(proposal.held_until) > nowMs)) return;
      seen.add(id);
      const source = proposal.sources?.find(row => webLink(row.url)) ?? proposal.sources?.[0];
      const autoPicked =
        picks.some(pick => pick.proposal_index === index && pick.actor === "auto_accept") ||
        proposal.auto_accept_status === "picked";
      const operatorPicked = picks.some(
        pick => pick.proposal_index === index && pick.actor === "operator"
      );
      const disposition = picksTracked
        ? activeProposalDisposition(dispositions, index, nowMs)
        : null;

      let state: CompanionProposalState = "pending";
      let snoozedUntil: string | undefined;
      if (autoPicked) {
        state = "auto_accepted";
      } else if (operatorPicked) {
        state = "picked";
      } else if (disposition?.state === "dismissed") {
        state = "dismissed";
      } else if (disposition?.state === "snoozed") {
        state = "snoozed";
        snoozedUntil = disposition.snoozedUntil;
      }

      const autoAcceptNote = AUTO_ACCEPT_NOTES(locale)[proposal.auto_accept_status ?? ""];
      items.push({
        id,
        source: source?.source_ref || source?.source_id || source?.kind,
        sourceURL: webLink(source?.url),
        fact: proposal.fact,
        groupKey: proposal.group_key,
        actionText: proposal.action_text || proposal.action?.title,
        reportId: report.id,
        index,
        title: proposal.title,
        body: proposal.body,
        createdAt: report.created_at,
        picksTracked,
        state,
        ...(snoozedUntil ? { snoozedUntil } : {}),
        ...(autoAcceptNote ? { autoAcceptNote } : {}),
      });
    });
  }
  return items;
}

/** Extract skill-review reports separately from action proposals so they are never conflated. */
export function extractCompanionSkillReviews(
  reports: readonly AgentInstanceReport[]
): CompanionSkillReviewItem[] {
  const seen = new Set<string>();
  const items: CompanionSkillReviewItem[] = [];
  for (const report of reports) {
    const reviewId = report.skill_review_id?.trim();
    if (report.kind !== "proposal" || !reviewId || seen.has(reviewId)) continue;
    seen.add(reviewId);
    items.push({
      reportId: report.id,
      reviewId,
      createdAt: report.created_at,
    });
  }
  return items;
}

export function extractCompanionBudget(instance: AgentInstancePayload): CompanionBudgetSnapshot {
  const rawUsd = instance.daily_budget_usage?.known_usd ?? "0";
  const parsedUsd = Number.parseFloat(rawUsd);
  const spentUsd = Number.isFinite(parsedUsd) && parsedUsd >= 0 ? parsedUsd : 0;
  const usedTokens = Math.max(0, instance.daily_budget_usage?.tokens ?? 0);
  const capUsd =
    typeof instance.daily_budget?.usd === "number" && instance.daily_budget.usd > 0
      ? instance.daily_budget.usd
      : null;
  const capTokens =
    typeof instance.daily_budget?.tokens === "number" && instance.daily_budget.tokens > 0
      ? instance.daily_budget.tokens
      : null;
  const recoveryHold = instance.pause_reason === "daily_budget_recovery";
  const pausedForBudget = instance.pause_reason === "daily_budget" || recoveryHold;
  return {
    spentUsd,
    capUsd,
    usedTokens,
    capTokens,
    hasUnpricedUsage: instance.daily_budget_usage?.has_unpriced_usage === true,
    pausedForBudget,
    recoveryHold,
  };
}

function formatUsd(value: number, locale: Locale): string {
  return value.toLocaleString(locale, {
    style: "currency",
    currency: "USD",
    useGrouping: false,
  });
}

function formatTokens(value: number, locale: Locale): string {
  return value.toLocaleString(locale);
}

/** Truthful daily budget headline: never hides unpriced usage or fabricates zero spend. */
export function formatCompanionBudgetHeadline(
  budget: CompanionBudgetSnapshot,
  locale: Locale
): {
  primary: string;
  secondary: string;
  ratio: number | null;
  tone: "neutral" | "warning";
} {
  const suffix = budget.hasUnpricedUsage
    ? m.session_background_est({}, { locale })
    : m.session_background_est_2({}, { locale });
  const primary =
    budget.capUsd !== null
      ? `${formatUsd(budget.spentUsd, locale)}${suffix} / ${formatUsd(budget.capUsd, locale)}`
      : budget.spentUsd === 0 && !budget.hasUnpricedUsage
        ? m.session_background_unlimited_0_00_today({}, { locale })
        : m.session_background_unlimited_amount_suffix_today(
            {
              amount: formatUsd(budget.spentUsd, locale),
              suffix,
            },
            { locale }
          );

  const secondary =
    budget.capTokens !== null
      ? m.session_background_used_limit_tokens(
          {
            used: formatTokens(budget.usedTokens, locale),
            limit: formatTokens(budget.capTokens, locale),
          },
          { locale }
        )
      : m.session_background_value_tokens_today(
          { value: formatTokens(budget.usedTokens, locale) },
          { locale }
        );

  const usdRatio = budget.capUsd ? Math.min(1, budget.spentUsd / budget.capUsd) : null;
  const tokenRatio = budget.capTokens ? Math.min(1, budget.usedTokens / budget.capTokens) : null;
  const ratio =
    usdRatio !== null && tokenRatio !== null
      ? Math.max(usdRatio, tokenRatio)
      : (usdRatio ?? tokenRatio);

  const tone =
    budget.pausedForBudget || budget.hasUnpricedUsage || (ratio !== null && ratio >= 0.8)
      ? "warning"
      : "neutral";

  return { primary, secondary, ratio, tone };
}

export function companionStateBadge(
  instance: AgentInstancePayload,
  needsYouCount: number,
  archived: boolean,
  locale: Locale,
  moveNotice: AgentMoveNotice | null = null
): { label: string; tone: PillTone; avatarState: AgentAvatarState } {
  if (moveNotice) {
    return { label: moveNotice.badge, tone: moveNotice.tone, avatarState: "paused" };
  }
  if (archived) {
    return {
      label: m.session_background_archived({}, { locale }),
      tone: "neutral",
      avatarState: "paused",
    };
  }
  if (instance.state === "paused") {
    const label =
      instance.pause_reason === "daily_budget" || instance.pause_reason === "daily_budget_recovery"
        ? m.session_background_budget_paused({}, { locale })
        : m.session_background_paused({}, { locale });
    return {
      label,
      tone: instance.pause_reason === "manual" ? "neutral" : "warning",
      avatarState: "paused",
    };
  }
  if (monthlyHolds(instance.monthly_budget, instance.global_monthly_budget).agent) {
    return {
      label: m.session_background_budget_paused({}, { locale }),
      tone: "warning",
      avatarState: "paused",
    };
  }
  if (instance.activity === "working") {
    return {
      label: m.session_background_checking({}, { locale }),
      tone: "info",
      avatarState: "working",
    };
  }
  if (needsYouCount > 0 || instance.needs_attention) {
    return {
      label: m.session_background_needs_you({}, { locale }),
      tone: "attn",
      avatarState: "needs-you",
    };
  }
  const avatarState = agentInstanceAvatarState(instance);
  if (avatarState === "failed") {
    return {
      label: m.session_background_failed({}, { locale }),
      tone: "destructive",
      avatarState: "failed",
    };
  }
  return { label: m.session_background_active({}, { locale }), tone: "success", avatarState };
}

/** The cadence of a schedule. A schedule without a zone reads in `timeZone`, the zone it inherits. */
export function formatJobCadence(
  job: AutomationJob,
  timeZone: string | undefined,
  locale: Locale
): string {
  return job.schedule
    ? describeSchedule(job.schedule, { timeZone }, locale)
    : m.session_background_scheduled({}, { locale });
}

const LOCAL_JOB_NEXT_RUN_FORMATTER = localeFormatter(Intl.DateTimeFormat, {
  month: "short",
  day: "numeric",
  hour: "2-digit",
  hourCycle: "h23",
  minute: "2-digit",
});

const TZ_JOB_NEXT_RUN_FORMATTERS = new Map<string, Intl.DateTimeFormat>();

function getJobNextRunFormatter(tz: string | undefined, locale: Locale): Intl.DateTimeFormat {
  if (!tz) return LOCAL_JOB_NEXT_RUN_FORMATTER(locale);
  const key = locale + ":" + tz;
  const cached = TZ_JOB_NEXT_RUN_FORMATTERS.get(key);
  if (cached) return cached;
  try {
    const formatter = new Intl.DateTimeFormat(locale, {
      month: "short",
      day: "numeric",
      hour: "2-digit",
      hourCycle: "h23",
      minute: "2-digit",
      timeZone: tz,
    });
    TZ_JOB_NEXT_RUN_FORMATTERS.set(key, formatter);
    return formatter;
  } catch {
    return LOCAL_JOB_NEXT_RUN_FORMATTER(locale);
  }
}

/** `job.next_run` in the zone of the schedule, else in `timeZone`, the zone it inherits. */
export function formatJobNextRun(
  job: AutomationJob,
  timeZone: string | undefined,
  locale: Locale
): string | null {
  if (!job.next_run) return null;
  const at = new Date(job.next_run);
  if (Number.isNaN(at.getTime())) return null;
  return getJobNextRunFormatter(job.schedule?.timezone?.trim() || timeZone, locale).format(at);
}

/** Group MCP tools exposed to this agent into per-server readiness pills. */
export function groupConnectedMcpServers(
  tools: readonly { server?: string; access: string }[]
): CompanionMcpServerView[] {
  const servers = new Map<string, boolean>();
  for (const tool of tools) {
    const server = tool.server?.trim();
    if (!server) continue;
    const canWrite = tool.access === "write" || tool.access === "mixed";
    servers.set(server, Boolean(servers.get(server)) || canWrite);
  }
  return [...servers.entries()]
    .sort(([left], [right]) => left.localeCompare(right))
    .map(([name, canWrite]) => ({
      name,
      canWrite,
    }));
}
