import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import { AgentInstanceApiError } from "../adapters/agent-instance-error";
import type { AgentInstancePayload } from "../types";

export interface DailyBudgetPreset {
  readonly label: string;
  readonly value: number | null;
}

export const dailyBudgetPresets = (locale: Locale): readonly DailyBudgetPreset[] => [
  {
    label: m.agent_editors_1_day({}, { locale }),
    value: 1,
  },
  {
    label: m.agent_editors_5_day({}, { locale }),
    value: 5,
  },
  {
    label: m.agent_editors_10_day({}, { locale }),
    value: 10,
  },
  {
    label: m.agent_editors_no_usd_cap({}, { locale }),
    value: null,
  },
];

export interface DailyBudgetDraft {
  usd: number | null;
  tokens: number | null;
}

export interface DailyBudgetMeterView {
  primary: string;
  secondary: string;
  ratio: number | null;
  fillPct: number;
  tone: "neutral" | "warning";
  hasUnpricedUsage: boolean;
  isPausedByBudget: boolean;
  isBudgetRecovery: boolean;
  hasUsdCap: boolean;
  hasAnyCap: boolean;
  hasUsage: boolean;
}

/** Parses the daemon's decimal `known_usd` string without inventing `$0` when absent. */
export function parseKnownUsd(value: string | null | undefined): number | null {
  if (typeof value !== "string" || value.trim() === "") return null;
  const parsed = Number(value);
  return Number.isFinite(parsed) && parsed >= 0 ? parsed : null;
}

export function formatUsd(value: number, locale: Locale): string {
  if (locale !== "en") return value.toLocaleString(locale, { style: "currency", currency: "USD" });
  return `$${value.toFixed(2)}`;
}

function formatTokens(value: number, locale: Locale): string {
  return value.toLocaleString(locale);
}

export function dailyBudgetDraftFromInstance(
  instance: Pick<AgentInstancePayload, "daily_budget"> | null
): DailyBudgetDraft {
  const budget = instance?.daily_budget;
  return {
    usd: typeof budget?.usd === "number" && budget.usd > 0 ? budget.usd : null,
    tokens: typeof budget?.tokens === "number" && budget.tokens > 0 ? budget.tokens : null,
  };
}

/**
 * Builds the full paired `{ tokens, usd }` PATCH payload so editing one cap
 * never clears the other dimension on the backend.
 */
export function buildPairedDailyBudgetPatch(draft: DailyBudgetDraft): {
  tokens?: number | null;
  usd?: number | null;
} {
  return {
    tokens: draft.tokens !== null && draft.tokens > 0 ? Math.floor(draft.tokens) : null,
    usd: draft.usd !== null && draft.usd > 0 ? draft.usd : null,
  };
}

export function sameDailyBudgetDraft(a: DailyBudgetDraft, b: DailyBudgetDraft): boolean {
  return a.usd === b.usd && a.tokens === b.tokens;
}

/** Truthful daily budget meter derived strictly from daemon payload fields. */
export function formatDailyBudgetMeter(
  instance: Pick<
    AgentInstancePayload,
    "daily_budget" | "daily_budget_usage" | "pause_reason" | "state"
  >,
  locale: Locale = getLocale()
): DailyBudgetMeterView {
  const capUsd =
    typeof instance.daily_budget?.usd === "number" && instance.daily_budget.usd > 0
      ? instance.daily_budget.usd
      : null;
  const capTokens =
    typeof instance.daily_budget?.tokens === "number" && instance.daily_budget.tokens > 0
      ? instance.daily_budget.tokens
      : null;
  const usage = instance.daily_budget_usage ?? null;
  const knownUsd = parseKnownUsd(usage?.known_usd);
  const usedTokens = usage?.tokens ?? null;
  const hasUnpricedUsage = Boolean(usage?.has_unpriced_usage);
  const isBudgetRecovery =
    instance.state === "paused" && instance.pause_reason === "daily_budget_recovery";
  const isPausedByBudget =
    instance.state === "paused" && (instance.pause_reason === "daily_budget" || isBudgetRecovery);
  const hasAnyCap = capUsd !== null || capTokens !== null;

  const suffix = hasUnpricedUsage
    ? m.agent_editors_est({}, { locale })
    : m.agent_editors_est_9({}, { locale });
  let primary: string;
  if (capUsd !== null) {
    if (knownUsd !== null) {
      primary = `${formatUsd(knownUsd, locale)}${suffix} / ${formatUsd(capUsd, locale)}`;
    } else if (hasUnpricedUsage) {
      primary = m.agent_editors_unpriced_usage_format_usd(
        {
          format_usd: String(formatUsd(capUsd, locale)),
        },
        { locale }
      );
    } else {
      primary = `${formatUsd(0, locale)} / ${formatUsd(capUsd, locale)}`;
    }
  } else if (knownUsd === null) {
    primary = hasUnpricedUsage
      ? m.agent_editors_unlimited_unpriced_usage_today({}, { locale })
      : m.agent_editors_unlimited({}, { locale });
  } else if (knownUsd === 0 && !hasUnpricedUsage) {
    primary = m.agent_editors_unlimited_0_00_today({}, { locale });
  } else {
    primary = m.agent_editors_unlimited_format_usd_suffix_today(
      {
        format_usd: String(formatUsd(knownUsd, locale)),
        suffix,
      },
      { locale }
    );
  }

  let secondary: string;
  if (capTokens !== null) {
    secondary = m.agent_editors_format_tokens_format_tokens_1_tokens(
      {
        format_tokens: String(formatTokens(usedTokens ?? 0, locale)),
        format_tokens_1: String(formatTokens(capTokens, locale)),
      },
      { locale }
    );
  } else if (usedTokens !== null) {
    secondary = m.agent_editors_format_tokens_tokens_today(
      {
        format_tokens: String(formatTokens(usedTokens, locale)),
      },
      { locale }
    );
  } else {
    secondary = m.agent_editors_no_token_limit({}, { locale });
  }

  const usdRatio = capUsd !== null && knownUsd !== null ? Math.min(1, knownUsd / capUsd) : null;
  const tokenRatio =
    capTokens !== null && usedTokens !== null ? Math.min(1, usedTokens / capTokens) : null;
  const ratio =
    usdRatio !== null && tokenRatio !== null
      ? Math.max(usdRatio, tokenRatio)
      : (usdRatio ?? tokenRatio);
  const fillPct = ratio === null ? 0 : Math.min(100, Math.round(ratio * 100));
  const tone =
    isPausedByBudget || hasUnpricedUsage || (ratio !== null && ratio >= 0.8)
      ? "warning"
      : "neutral";

  return {
    primary,
    secondary,
    ratio,
    fillPct,
    tone,
    hasUnpricedUsage,
    isPausedByBudget,
    isBudgetRecovery,
    hasUsdCap: capUsd !== null,
    hasAnyCap,
    hasUsage: (usedTokens ?? 0) > 0 || (knownUsd ?? 0) > 0 || hasUnpricedUsage,
  };
}

/** True when enabling a daily cap failed with HTTP 409 because today's history is uncertain. */
export function isBudgetHistoryUncertainError(error: unknown): boolean {
  return error instanceof AgentInstanceApiError && error.status === 409;
}
