import type { useCompanionBudget } from "../hooks/use-companion-budget";

export const companionBudgetFixture = {
  local: {
    month: "2026-12",
    usd: 15,
    tokens: 0,
    used_usd: 12.4,
    used_tokens: 34500,
    has_unpriced_usage: true,
    paused: false,
    resumed: false,
    notified: true,
  },
  global: undefined,
  pending: false,
  failed: false,
  onResume: undefined,
  onResumeAll: undefined,
} satisfies ReturnType<typeof useCompanionBudget>;
