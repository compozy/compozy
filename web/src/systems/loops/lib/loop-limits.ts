import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type { LoopEffectiveConfig, LoopRunRecord } from "../types";
import { UNBOUNDED_CAP } from "./loop-catalog";
import { resolveLoopEffectiveConfig } from "./loop-effective-config";

export const LOOP_CEILINGS = {
  iterationCap: 100,
  tokens: "20M",
  wallClock: "7d",
  noProgressWindow: 10,
  gateMaxRevisions: 10,
  /** Numeric forms of the token/wall-clock ceilings the run-form override grid clamps to. */
  tokensMax: 20_000_000,
  wallClockMinutes: 7 * 1_440,
} as const;

/** Compact token count (`500K`, `20M`, `2.4M`); `off` when budgets are unset. */
export function formatTokenBudget(tokens: number, locale = getLocale()): string {
  if (tokens <= 0) return m.loops_off({}, { locale });
  if (tokens >= 1_000_000) {
    const millions = tokens / 1_000_000;
    return m.loops_value_m(
      {
        value: Number.isInteger(millions)
          ? millions
          : millions.toLocaleString(locale, {
              minimumFractionDigits: 1,
              maximumFractionDigits: 1,
              useGrouping: false,
            }),
      },
      { locale }
    );
  }
  if (tokens >= 1_000) {
    const thousands = tokens / 1_000;
    return m.loops_value_k(
      {
        value: Number.isInteger(thousands)
          ? thousands
          : thousands.toLocaleString(locale, {
              minimumFractionDigits: 1,
              maximumFractionDigits: 1,
              useGrouping: false,
            }),
      },
      { locale }
    );
  }
  return String(tokens);
}

/** Wall-clock budget as `off` (unset) or a compact `Nd`/`Nh`/`Nm`/`Ns` label. */
export function formatWallClock(seconds: number, locale = getLocale()): string {
  if (seconds <= 0) return m.loops_off({}, { locale });
  const day = 86_400;
  const hour = 3_600;
  const minute = 60;
  if (seconds % day === 0) return m.loops_value_d({ value: seconds / day }, { locale });
  if (seconds >= day)
    return m.loops_value_d(
      {
        value: (seconds / day).toLocaleString(locale, {
          minimumFractionDigits: 1,
          maximumFractionDigits: 1,
          useGrouping: false,
        }),
      },
      { locale }
    );
  if (seconds >= hour) return m.loops_value_h({ value: Math.round(seconds / hour) }, { locale });
  if (seconds >= minute)
    return m.loops_value_m_2({ value: Math.round(seconds / minute) }, { locale });
  return m.loops_seconds_s({ seconds }, { locale });
}

/**
 * Plain labels for the per-loop limits, shared by the detail rail, the configure
 * dialog, and the run-form overrides so every surface names a limit the same way.
 * The config keys stay canonical in payloads.
 */
const createLoopLimitLabels = (locale = getLocale()) =>
  ({
    iteration_cap: m.loops_max_rounds({}, { locale }),
    budget_tokens: m.loops_token_budget({}, { locale }),
    budget_wall_sec: m.loops_time_limit({}, { locale }),
    budget_on_exceeded: m.loops_when_a_budget_runs_out({}, { locale }),
    no_progress_window: m.loops_rounds_without_progress({}, { locale }),
    fan_out_width: m.loops_parallel_workers({}, { locale }),
    gate_max_revisions: m.loops_max_revision_requests({}, { locale }),
  }) as const;

/** Display-only labels for `budget_on_exceeded`; the submitted value stays the enum. */
export const LOOP_BUDGET_POLICY_LABELS = (locale = getLocale()) =>
  ({
    halt: m.loops_stop_the_run({}, { locale }),
    escalate: m.loops_pause_and_ask_me({}, { locale }),
  }) as const satisfies Record<LoopRunRecord["budget_on_exceeded"], string>;

export interface LoopLimitRow {
  label: string;
  /** Per-loop default. */
  value: string;
  /** Hard ceiling or qualifier, read on demand (tooltip), never a column. */
  ceiling: string;
}

/** Limit rows on the Loop-detail right rail, each with its ceiling for the on-demand hint. */
export function buildLoopLimits(
  effectiveConfig: LoopEffectiveConfig,
  locale = getLocale()
): LoopLimitRow[] {
  const effective = resolveLoopEffectiveConfig(effectiveConfig);
  return [
    {
      label: LOOP_LIMIT_LABELS(locale).iteration_cap,
      value: effective.iteration_cap === 0 ? UNBOUNDED_CAP : String(effective.iteration_cap),
      ceiling: m.loops_up_to_iterationcap({ iterationCap: LOOP_CEILINGS.iterationCap }, { locale }),
    },
    {
      label: LOOP_LIMIT_LABELS(locale).budget_tokens,
      value: formatTokenBudget(effective.budget_tokens, locale),
      ceiling: m.loops_up_to_tokens({ tokens: LOOP_CEILINGS.tokens }, { locale }),
    },
    {
      label: LOOP_LIMIT_LABELS(locale).budget_wall_sec,
      value: formatWallClock(effective.budget_wall_sec, locale),
      ceiling: m.loops_up_to_wallclock({ wallClock: LOOP_CEILINGS.wallClock }, { locale }),
    },
    {
      label: LOOP_LIMIT_LABELS(locale).budget_on_exceeded,
      value: LOOP_BUDGET_POLICY_LABELS(locale)[effective.budget_on_exceeded],
      ceiling: "",
    },
    {
      label: LOOP_LIMIT_LABELS(locale).no_progress_window,
      value: String(effective.no_progress_window),
      ceiling: m.loops_up_to_noprogresswindow(
        { noProgressWindow: LOOP_CEILINGS.noProgressWindow },
        { locale }
      ),
    },
    {
      label: LOOP_LIMIT_LABELS(locale).fan_out_width,
      value:
        effective.fan_out_width > 0
          ? String(effective.fan_out_width)
          : m.loops_auto({}, { locale }),
      ceiling: m.loops_no_fixed_limit({}, { locale }),
    },
    {
      label: LOOP_LIMIT_LABELS(locale).gate_max_revisions,
      value: String(effective.gate_max_revisions),
      ceiling: m.loops_up_to_gatemaxrevisions(
        { gateMaxRevisions: LOOP_CEILINGS.gateMaxRevisions },
        { locale }
      ),
    },
  ];
}

const loopLimitLabelsByLocale = new Map<string, ReturnType<typeof createLoopLimitLabels>>();
export function LOOP_LIMIT_LABELS(locale = getLocale()) {
  let value = loopLimitLabelsByLocale.get(locale);
  if (!value) {
    value = createLoopLimitLabels(locale);
    loopLimitLabelsByLocale.set(locale, value);
  }
  return value;
}
