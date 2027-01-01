import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
import type { StateGlyphState } from "@compozy/ui";
import { destinationCopy } from "@/systems/workspace/labels";

import type {
  AutomationCatchUpPolicy,
  AutomationFireLimit,
  AutomationJob,
  AutomationRetry,
  AutomationRun,
  AutomationRunStatus,
  AutomationScope,
} from "../types";

/** `now` has no default: a clock that the React Compiler cannot see freezes the text on screen. */
export function formatRelativeTime(
  dateStr: string | null | undefined,
  now: number,
  locale = getLocale()
): string {
  if (!dateStr) {
    return m.automation_not_scheduled({}, { locale });
  }

  const date = new Date(dateStr);
  if (Number.isNaN(date.getTime())) {
    return dateStr;
  }

  const diffMs = date.getTime() - now;
  const diffMinutes = Math.round(diffMs / (1000 * 60));
  const absMinutes = Math.abs(diffMinutes);

  if (absMinutes < 1) {
    return diffMinutes >= 0
      ? m.automation_now_2({}, { locale })
      : m.automation_just_now({}, { locale });
  }

  if (absMinutes < 60) {
    return diffMinutes >= 0
      ? m.automation_in_absminutes_m({ absMinutes }, { locale })
      : m.automation_absminutes_m_ago({ absMinutes }, { locale });
  }

  const absHours = Math.round(absMinutes / 60);
  if (absHours < 24) {
    return diffMinutes >= 0
      ? m.automation_in_abshours_h({ absHours }, { locale })
      : m.automation_abshours_h_ago({ absHours }, { locale });
  }

  const absDays = Math.round(absHours / 24);
  if (absDays === 1)
    return diffMinutes >= 0
      ? m.automation_in_1d({}, { locale })
      : m.automation_1d_ago({}, { locale });
  return diffMinutes >= 0
    ? m.automation_in_absdays_d({ absDays }, { locale })
    : m.automation_absdays_d_ago({ absDays }, { locale });
}

export function describeFireLimit(limit: AutomationFireLimit, locale = getLocale()): string {
  return m.automation_up_to_max_value_per_value3(
    {
      max: limit.max,
      value: limit.max === 1 ? m.automation_run({}, { locale }) : m.automation_runs({}, { locale }),
      value3: humanizeFireWindow(limit.window, locale),
    },
    { locale }
  );
}

/** `Paused after 5 failed runs`: why the daemon turned a schedule off. */
export function describeFailurePause(failedRuns: number, locale = getLocale()): string {
  return new Intl.PluralRules(locale).select(failedRuns) === "one"
    ? m.automation_paused_after_one_failed_run({ count: failedRuns }, { locale })
    : m.automation_paused_after_failed_runs({ count: failedRuns }, { locale });
}

/** `After 5 failed runs in a row` or `Never`. */
export function describeFailureLimit(limit: number | undefined, locale = getLocale()): string {
  if (!limit) return m.automation_failure_limit_never({}, { locale });
  return new Intl.PluralRules(locale).select(limit) === "one"
    ? m.automation_failure_limit_after_one_failed_run({ count: limit }, { locale })
    : m.automation_failure_limit_after_failed_runs({ count: limit }, { locale });
}

/** `1h` → `hour`, `30m` → `30 minutes`; unknown formats stay verbatim. */
export function humanizeFireWindow(window: string, locale = getLocale()): string {
  const match = /^(\d+)([smhd])$/.exec(window.trim());
  if (!match) return window;
  const count = Number(match[1]);
  const unit = {
    d: m.automation_day({}, { locale }),
    h: m.automation_hour({}, { locale }),
    m: m.automation_minute({}, { locale }),
    s: m.automation_second({}, { locale }),
  }[match[2] as "d" | "h" | "m" | "s"];
  return count === 1 ? unit : m.automation_count_unit_s({ count, unit }, { locale });
}

/** Rail Reliability row: `No retries` / `Up to 2, waiting longer each time`. */
export function describeRetryPlain(retry: AutomationRetry, locale = getLocale()): string {
  if (retry.strategy === "none") return m.automation_no_retries({}, { locale });
  return m.automation_up_to_max_retries_waiting_longer_each_time(
    { max_retries: retry.max_retries },
    { locale }
  );
}

const automationRunStatusLabelsForLocale = (locale = getLocale()) =>
  ({
    running: m.automation_running({}, { locale }),
    scheduled: m.automation_scheduled({}, { locale }),
    delegated: m.automation_handed_off({}, { locale }),
    completed: m.automation_completed({}, { locale }),
    failed: m.automation_failed({}, { locale }),
    canceled: m.automation_canceled({}, { locale }),
  }) as const satisfies Record<AutomationRunStatus, string>;

/** Sentence-case label for a job/trigger run status. */
export function automationRunStatusLabel(
  status: AutomationRunStatus,
  locale = getLocale()
): string {
  return automationRunStatusLabelsForLocale(locale)[status] ?? status;
}

export function formatRunDuration(run: AutomationRun, locale = getLocale()): string {
  const startedAt = run.started_at ? new Date(run.started_at) : null;
  if (!startedAt || Number.isNaN(startedAt.getTime())) {
    return m.automation_queued({}, { locale });
  }

  if (!run.ended_at) {
    return m.automation_running({}, { locale });
  }

  const endedAt = new Date(run.ended_at);
  if (Number.isNaN(endedAt.getTime())) {
    return m.automation_unavailable({}, { locale });
  }

  const diffMs = Math.max(0, endedAt.getTime() - startedAt.getTime());
  const totalSeconds = Math.round(diffMs / 1000);

  if (totalSeconds < 60) {
    return m.automation_totalseconds_s({ totalSeconds }, { locale });
  }

  const hours = Math.floor(totalSeconds / 3600);
  const minutes = Math.floor((totalSeconds % 3600) / 60);
  const seconds = totalSeconds % 60;

  if (hours > 0) {
    return m.automation_hours_h_minutes_m({ hours, minutes }, { locale });
  }

  return m.automation_minutes_m_seconds_s({ minutes, seconds }, { locale });
}

export function formatPromptPreview(prompt: string, maxLength = 72): string {
  const normalized = prompt.replaceAll(/\s+/g, " ").trim();
  if (normalized.length <= maxLength) {
    return normalized;
  }

  return `${normalized.slice(0, maxLength - 1).trimEnd()}...`;
}

/**
 * Run status → canonical `StateGlyph` state: scheduled runs wait their turn,
 * running runs are in flight, handed-off runs are parked with their owner,
 * completed runs are done, failures fail and canceled runs (including durable
 * skips) read as stopped.
 */
const AUTOMATION_RUN_GLYPH = {
  scheduled: "queued",
  running: "running",
  delegated: "delegated",
  completed: "done",
  failed: "failed",
  canceled: "stopped",
} as const satisfies Record<AutomationRunStatus, StateGlyphState>;

export function automationRunStateGlyph(status: AutomationRunStatus): StateGlyphState {
  return AUTOMATION_RUN_GLYPH[status] ?? "idle";
}

const catchUpPolicyLabelsForLocale = (locale = getLocale()) =>
  ({
    skip_missed: m.automation_skip_missed({}, { locale }),
    coalesce: m.automation_catch_up_once({}, { locale }),
    replay: m.automation_run_every_missed_time({}, { locale }),
    run_once_on_catchup: m.automation_run_once_then_continue({}, { locale }),
  }) as const satisfies Record<AutomationCatchUpPolicy, string>;

/**
 * Human label for a scheduler catch-up policy. An omitted policy is the
 * target-aware default the daemon resolves per target type — never the removed
 * legacy `skip` value.
 */
export function catchUpPolicyLabel(policy?: AutomationCatchUpPolicy, locale = getLocale()): string {
  return policy
    ? catchUpPolicyLabelsForLocale(locale)[policy]
    : m.automation_default({}, { locale });
}

/** Durable skip reasons the daemon records on a canceled run's `metadata.reason`. */
const automationSkipReasonLabelsForLocale = (locale = getLocale()) =>
  ({
    concurrency_limit: m.automation_event_queue_full({}, { locale }),
    fire_limit: m.automation_event_fire_limit({}, { locale }),
    sign_in_required: m.automation_event_sign_in({}, { locale }),
    self_overlap: m.automation_skipped({}, { locale }),
    misfire_grace_exceeded: m.automation_missed({}, { locale }),
    "no inputs": m.automation_no_inputs({}, { locale }),
    no_change: m.automation_check_result_no_change({}, { locale }),
    baseline: m.automation_check_result_baseline({}, { locale }),
    filtered: m.automation_check_result_filtered({}, { locale }),
    check_failed: m.automation_check_result_failed({}, { locale }),
    pending: m.automation_skipped({}, { locale }),
    check_other: m.automation_skipped({}, { locale }),
  }) as const;

export type AutomationSkipReason = keyof ReturnType<typeof automationSkipReasonLabelsForLocale>;

/**
 * The history and the last-run summary expose the same durable reason. A check result that this
 * version does not know still says that the check started nothing.
 */
export function parseAutomationSkipReason(
  reason: unknown,
  precheckResult?: string
): AutomationSkipReason | undefined {
  const known = knownSkipReason(reason) ?? knownSkipReason(precheckResult);
  if (known) return known;
  return precheckResult && precheckResult !== "changed" ? "check_other" : undefined;
}

function knownSkipReason(reason: unknown): AutomationSkipReason | undefined {
  switch (reason) {
    case "self_overlap":
    case "misfire_grace_exceeded":
    case "no inputs":
    case "concurrency_limit":
    case "fire_limit":
    case "sign_in_required":
    case "no_change":
    case "baseline":
    case "filtered":
    case "check_failed":
    case "pending":
      return reason;
    default:
      return undefined;
  }
}

export function automationRunSkipReason(run: AutomationRun): AutomationSkipReason | null {
  return run.status === "canceled"
    ? (parseAutomationSkipReason(run.metadata?.reason, run.precheck_result) ?? null)
    : null;
}

export function automationSkipReasonLabel(
  reason: AutomationSkipReason,
  locale = getLocale()
): string {
  return automationSkipReasonLabelsForLocale(locale)[reason];
}

export function automationSourceLabel(
  source: AutomationJob["source"],
  locale = getLocale()
): string {
  return {
    config: m.automation_from_config({}, { locale }),
    dynamic: m.automation_created_here({}, { locale }),
    package: m.automation_from_package({}, { locale }),
  }[source];
}

/** Scope label: `workspace` reads as "Project" per the COPY.md surface aliases. */
export function automationScopeLabel(scope: AutomationScope, locale = getLocale()): string {
  return scope === "workspace"
    ? m.automation_project({}, { locale })
    : destinationCopy(locale).user;
}

/** Run label that names a durable skip: `Skipped` / `Missed`, else the status label. */
export function automationLastRunLabel(
  run: {
    status: AutomationRunStatus;
    skipReason?: AutomationSkipReason;
  },
  locale = getLocale()
): string {
  if (run.status === "canceled" && run.skipReason) {
    return automationSkipReasonLabel(run.skipReason, locale);
  }
  return automationRunStatusLabel(run.status, locale);
}

export interface AutomationLastRunMeta {
  tone: "destructive" | "neutral";
  /** `fail` = alert glyph (danger); `skip` = skip glyph (subtle). */
  glyph: "fail" | "skip" | null;
  text: string;
  /** Relative-time anchor rendered after `text`; absent for skips and running runs. */
  at?: string;
}

/** What a check found when it started nothing. */
export const checkSkipTextForLocale = (locale = getLocale()) =>
  ({
    no_change: m.automation_check_skip_no_change({}, { locale }),
    baseline: m.automation_check_skip_baseline({}, { locale }),
    filtered: m.automation_check_skip_filtered({}, { locale }),
    check_failed: m.automation_check_skip_failed({}, { locale }),
    pending: m.automation_check_skip_pending({}, { locale }),
    check_other: m.automation_check_skip_other({}, { locale }),
  }) as const;

const lastRunSkipTextForLocale = (locale = getLocale()) =>
  ({
    concurrency_limit: m.automation_event_queue_full_detail({}, { locale }),
    fire_limit: m.automation_event_fire_limit_detail({}, { locale }),
    sign_in_required: m.automation_event_sign_in_detail({}, { locale }),
    self_overlap: m.automation_last_run_skipped_the_one_before_was_still({}, { locale }),
    misfire_grace_exceeded: m.automation_last_run_missed_compozyos_was_off_at_the({}, { locale }),
    "no inputs": m.automation_last_run_skipped_the_input_command_found_no({}, { locale }),
    ...checkSkipTextForLocale(locale),
  }) as const satisfies Record<AutomationSkipReason, string>;

const lastRunTextForLocale = (locale = getLocale()) =>
  ({
    scheduled: m.automation_last_run_scheduled({}, { locale }),
    running: m.automation_running_now({}, { locale }),
    delegated: m.automation_last_run_handed_off({}, { locale }),
    completed: m.automation_last_run_completed({}, { locale }),
    failed: m.automation_last_run_failed({}, { locale }),
    canceled: m.automation_last_run_canceled({}, { locale }),
  }) as const satisfies Record<AutomationRunStatus, string>;

/** The one instant a last run is dated by, on every surface: its start, else its end. */
export function automationLastRunAt(
  run: { startedAt?: string; endedAt?: string } | undefined
): string | undefined {
  return run?.startedAt ?? run?.endedAt;
}

/** Row meta for an automation's last run (Business Rule 7); null when it never ran. */
export function automationLastRunMeta(
  run:
    | {
        status: AutomationRunStatus;
        startedAt?: string;
        endedAt?: string;
        skipReason?: AutomationSkipReason;
      }
    | undefined,
  locale = getLocale()
): AutomationLastRunMeta | null {
  if (!run) return null;
  if (run.status === "canceled" && run.skipReason) {
    return {
      tone: "neutral",
      glyph: "skip",
      text: lastRunSkipTextForLocale(locale)[run.skipReason],
    };
  }
  const at = automationLastRunAt(run);
  return {
    tone: run.status === "failed" ? "destructive" : "neutral",
    glyph: run.status === "failed" ? "fail" : null,
    text: lastRunTextForLocale(locale)[run.status],
    ...(run.status !== "running" && at ? { at } : {}),
  };
}
