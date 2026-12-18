import { AgentInstanceApiError } from "../adapters/agent-instance-api";
import type { AgentInstancePayload } from "../types";

export interface DailyBudgetPreset {
  readonly label: string;
  readonly value: number | null;
}

export const USD_BUDGET_PRESETS: readonly DailyBudgetPreset[] = [
  { label: "$1/day", value: 1 },
  { label: "$5/day", value: 5 },
  { label: "$10/day", value: 10 },
  { label: "No USD cap", value: null },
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

function formatUsd(value: number): string {
  return `$${value.toFixed(2)}`;
}

function formatTokens(value: number): string {
  return value.toLocaleString("en-US");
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
  >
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

  const suffix = hasUnpricedUsage ? "+ est." : " est.";
  let primary: string;
  if (capUsd !== null) {
    if (knownUsd !== null) {
      primary = `${formatUsd(knownUsd)}${suffix} / ${formatUsd(capUsd)}`;
    } else if (hasUnpricedUsage) {
      primary = `Unpriced usage / ${formatUsd(capUsd)}`;
    } else {
      primary = `${formatUsd(0)} / ${formatUsd(capUsd)}`;
    }
  } else if (knownUsd === null) {
    primary = hasUnpricedUsage ? "Unlimited · unpriced usage today" : "Unlimited";
  } else if (knownUsd === 0 && !hasUnpricedUsage) {
    primary = "Unlimited · $0.00 today";
  } else {
    primary = `Unlimited · ${formatUsd(knownUsd)}${suffix} today`;
  }

  let secondary: string;
  if (capTokens !== null) {
    secondary = `${formatTokens(usedTokens ?? 0)} / ${formatTokens(capTokens)} tokens`;
  } else if (usedTokens !== null) {
    secondary = `${formatTokens(usedTokens)} tokens today`;
  } else {
    secondary = "No token limit";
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
