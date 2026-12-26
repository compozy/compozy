import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type { LoopRunRecord } from "../types";
import type { LoopApprovalFact } from "./loop-events";
import { isTerminalLoopStatus } from "./loop-formatters";
import { formatTokenCount } from "./loop-runs-view";

export type LoopUsageTone = "neutral" | "warn" | "destructive";

export type LoopUsageKey = "time" | "tokens" | "cost" | "rounds";

export interface LoopRunUsageRow {
  key: LoopUsageKey;
  label: string;
  value: string;
  /** Faint trailing slot (`/ 45m`, `/ ∞`, `estimate`). */
  max: string;
  tone: LoopUsageTone;
}

export const LOOP_COST_PER_1M_TOKENS = 5;

/** `~$1.34` — the leading `~` keeps the estimate qualifier next to the value. */
export function deriveCostEstimate(tokensUsed: number, locale = getLocale()): string {
  const usd = (Math.max(0, tokensUsed) / 1_000_000) * LOOP_COST_PER_1M_TOKENS;
  return m.loops_value(
    {
      value: usd.toLocaleString(locale, {
        minimumFractionDigits: 2,
        maximumFractionDigits: 2,
        useGrouping: false,
      }),
    },
    { locale }
  );
}

/** Warn at 90% of a ceiling, danger at/over it. */
function ratioTone(ratio: number): LoopUsageTone {
  if (ratio >= 1) return "destructive";
  if (ratio >= 0.9) return "warn";
  return "neutral";
}

/** The last permitted round is a normal end: a finished run warns only when the cap stopped it. */
function roundsTone(run: LoopRunRecord): LoopUsageTone {
  if (run.iteration_cap <= 0) return "neutral";
  if (isTerminalLoopStatus(run.status) && run.status !== "exhausted") return "neutral";
  return ratioTone(run.generation / run.iteration_cap);
}

export function runElapsedSeconds(
  run: Pick<
    LoopRunRecord,
    "status" | "historical" | "started_at" | "created_at" | "last_progress_at" | "completed_at"
  >,
  nowMs: number
): number {
  if (run.status === "running" && !run.historical) {
    const started = Date.parse(run.started_at);
    if (Number.isNaN(started)) return 0;
    return Math.max(0, Math.round((nowMs - started) / 1000));
  }
  // A finished run stops at `completed_at`; anything else freezes at its last progress.
  const created = Date.parse(run.created_at);
  const last = Date.parse(run.completed_at ?? run.last_progress_at);
  if (Number.isNaN(created) || Number.isNaN(last) || last < created) return 0;
  return Math.round((last - created) / 1000);
}

/** The daemon advances started_at to exclude parked time from the wall budget. */
export function runBudgetElapsedSeconds(run: LoopRunRecord, nowMs: number): number {
  const started = Date.parse(run.started_at);
  const ended =
    run.status === "running" && !run.historical
      ? nowMs
      : Date.parse(run.completed_at ?? run.last_progress_at);
  if (Number.isNaN(started) || Number.isNaN(ended)) return 0;
  return Math.max(0, Math.round((ended - started) / 1000));
}

/**
 * Uses the terminal status event because the status CAS does not refresh
 * `last_progress_at`; malformed or missing events fall back to the durable span.
 */
export function terminalRunElapsedSeconds(
  run: LoopRunRecord,
  terminalAt: string | undefined,
  nowMs: number
): number {
  if (run.status !== "running" && terminalAt) {
    const created = Date.parse(run.created_at);
    const ended = Date.parse(terminalAt);
    if (!Number.isNaN(created) && !Number.isNaN(ended) && ended >= created) {
      return Math.round((ended - created) / 1000);
    }
  }
  return runElapsedSeconds(run, nowMs);
}

/** `22m 14s` / `1h 04m` — the ticking clock voice from the prototypes. */
export function formatClockDuration(seconds: number, locale = getLocale()): string {
  const total = Math.max(0, Math.floor(seconds));
  const hours = Math.floor(total / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  const secs = total % 60;
  if (hours > 0)
    return m.loops_hours_h_value_m({ hours, value: String(minutes).padStart(2, "0") }, { locale });
  return m.loops_minutes_m_value_s({ minutes, value: String(secs).padStart(2, "0") }, { locale });
}

/** Compact wall-clock ceiling label (`45m`, `1.5h`, `2d`). */
function wallLabel(seconds: number, locale = getLocale()): string {
  if (seconds <= 0) return m.loops_0s({}, { locale });
  const day = 86_400;
  const hour = 3_600;
  const minute = 60;
  if (seconds >= day)
    return m.loops_value_d(
      {
        value: (seconds / day).toLocaleString(locale, {
          maximumFractionDigits: 1,
          minimumFractionDigits: seconds % day === 0 ? 0 : 1,
          useGrouping: false,
        }),
      },
      { locale }
    );
  if (seconds >= hour) {
    const hours = seconds / hour;
    return m.loops_value_h(
      {
        value: Number.isInteger(hours)
          ? hours
          : hours.toLocaleString(locale, {
              minimumFractionDigits: 1,
              maximumFractionDigits: 1,
              useGrouping: false,
            }),
      },
      { locale }
    );
  }
  if (seconds >= minute)
    return m.loops_value_m_2({ value: Math.round(seconds / minute) }, { locale });
  return m.loops_seconds_s({ seconds }, { locale });
}

/** Builds the four Usage rows from the run projection + the ticking elapsed. */
export function buildRunUsage(
  run: LoopRunRecord,
  elapsedSeconds: number,
  locale = getLocale()
): LoopRunUsageRow[] {
  const wallCapped = run.budget_wall_sec > 0;
  const tokensCapped = run.budget_tokens > 0;
  const roundsCapped = run.iteration_cap > 0;
  // Zero tokens means the agent never reported usage, not a free run; showing a
  // confident `0 / ~$0.00` would be plausible-but-untrue UI.
  const tokensReported = run.tokens_used > 0;
  return [
    {
      key: "time",
      label: m.loops_time({}, { locale }),
      value: formatClockDuration(elapsedSeconds, locale),
      max: wallCapped ? `/ ${wallLabel(run.budget_wall_sec, locale)}` : "/ ∞",
      tone: wallCapped ? ratioTone(elapsedSeconds / run.budget_wall_sec) : "neutral",
    },
    {
      key: "tokens",
      label: m.loops_tokens({}, { locale }),
      value: tokensReported
        ? formatTokenCount(run.tokens_used, locale)
        : m.loops_not_reported({}, { locale }),
      max: tokensReported
        ? tokensCapped
          ? `/ ${formatTokenCount(run.budget_tokens, locale)}`
          : "/ ∞"
        : "",
      tone:
        tokensCapped && tokensReported ? ratioTone(run.tokens_used / run.budget_tokens) : "neutral",
    },
    {
      key: "cost",
      label: m.loops_cost({}, { locale }),
      value: tokensReported ? deriveCostEstimate(run.tokens_used, locale) : "—",
      max: tokensReported ? m.loops_estimate({}, { locale }) : "",
      tone: "neutral",
    },
    {
      key: "rounds",
      label: m.loops_rounds({}, { locale }),
      value: String(run.generation),
      max: roundsCapped ? `/ ${run.iteration_cap}` : "/ ∞",
      tone: roundsTone(run),
    },
  ];
}

export function usageNote(run: LoopRunRecord, locale = getLocale()): string | null {
  if (run.historical) return null;
  if (isTerminalLoopStatus(run.status)) return null;
  if (run.status === "watching") {
    return m.loops_watching_costs_nothing_time_only_counts_while_the({}, { locale });
  }
  if (run.status === "paused") {
    return m.loops_paused_runs_use_nothing_limits_pick_up_where({}, { locale });
  }
  const escalate = run.budget_on_exceeded === "escalate";
  if (run.status === "needs-approval" && escalate) {
    return m.loops_cost_is_an_estimate_tokens_rate_never_a_3({}, { locale });
  }
  const policy = escalate
    ? m.loops_cost_is_an_estimate_tokens_rate_never_a_2({}, { locale })
    : m.loops_cost_is_an_estimate_tokens_rate_never_a({}, { locale });
  return [policy, m.loops_budget_between_steps({}, { locale })].join(" ");
}

export function usageSnapshotFacts(
  run: LoopRunRecord,
  elapsedSeconds: number,
  locale = getLocale()
): LoopApprovalFact[] {
  return [
    {
      label: m.loops_time_used({}, { locale }),
      value: m.loops_value_of_value2(
        {
          value: formatClockDuration(elapsedSeconds, locale),
          value2: run.budget_wall_sec > 0 ? wallLabel(run.budget_wall_sec, locale) : "∞",
        },
        { locale }
      ),
    },
    {
      label: m.loops_tokens({}, { locale }),
      value:
        run.tokens_used > 0
          ? `${formatTokenCount(run.tokens_used, locale)} / ${
              run.budget_tokens > 0 ? formatTokenCount(run.budget_tokens, locale) : "∞"
            }`
          : m.loops_not_reported({}, { locale }),
    },
    {
      label: m.loops_cost({}, { locale }),
      value:
        run.tokens_used > 0
          ? m.loops_value_est({ value: deriveCostEstimate(run.tokens_used, locale) }, { locale })
          : "—",
    },
    { label: m.loops_round({}, { locale }), value: String(run.generation) },
  ];
}
