import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
/**
 * Truthful Daily Budget meter for the Always-On Companion Panel.
 * Distinguishes estimated USD subtotals, unpriced model usage, $0 spend, and Unlimited caps,
 * using canonical `@compozy/ui` `<Alert>` and `<HelpTip>` with zero hardcoded colors.
 */
import { TriangleAlert } from "@compozy/ui/icons";

import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  Eyebrow,
  FieldHeader,
  HelpTip,
  Pill,
  cn,
} from "@compozy/ui";

import {
  formatCompanionBudgetHeadline,
  type CompanionBudgetSnapshot,
} from "./always-on-companion-types";

export interface CompanionBudgetSectionProps {
  budget: CompanionBudgetSnapshot;
  /** True when the top attention alert already renders a budget-pause banner (avoid duplicating alerts). */
  budgetAlertShownInHeader: boolean;
  canOpenSettings: boolean;
  onEditBudget?: () => void;
}

export function CompanionBudgetSection({
  budget,
  budgetAlertShownInHeader,
  canOpenSettings,
  onEditBudget,
}: CompanionBudgetSectionProps) {
  const locale = useLocale();

  const { primary, secondary, ratio, tone } = formatCompanionBudgetHeadline(budget, locale);
  const fillPct = ratio === null ? 0 : Math.min(100, Math.round(ratio * 100));
  const showUnpricedAlert = budget.hasUnpricedUsage && !budgetAlertShownInHeader;

  return (
    <div className="flex flex-col gap-2.5" data-testid="companion-budget-section">
      <div className="flex items-center justify-between gap-2">
        <FieldHeader>
          <Eyebrow className="text-fg">{m.session_background_daily_budget({}, { locale })}</Eyebrow>
          <HelpTip label={m.session_background_about_daily_budget({}, { locale })}>
            {m.session_background_spend_estimates_follow_provider_pricing_in_flight_turns(
              {},
              { locale }
            )}
          </HelpTip>
        </FieldHeader>
        {canOpenSettings && onEditBudget ? (
          <Button onClick={onEditBudget} size="xs" type="button" variant="quiet">
            {m.session_background_edit_caps({}, { locale })}
          </Button>
        ) : null}
      </div>

      <div className="flex flex-col gap-2">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="text-small-body font-medium text-fg tabular-nums">{primary}</span>
          {budget.pausedForBudget ? (
            <Pill size="xs" tone="warning">
              {m.session_background_paused({}, { locale })}
            </Pill>
          ) : budget.hasUnpricedUsage ? (
            <Pill size="xs" tone="warning">
              {m.session_background_unpriced_usage({}, { locale })}
            </Pill>
          ) : null}
        </div>

        {ratio !== null ? (
          <div
            aria-label={m.session_background_daily_budget_usage_fill_pct(
              { fill_pct: fillPct },
              { locale }
            )}
            aria-valuemax={100}
            aria-valuemin={0}
            aria-valuenow={fillPct}
            className="relative h-2 w-full overflow-hidden rounded-pill bg-bar-fill"
            role="progressbar"
          >
            <div
              className={cn(
                "h-full rounded-pill transition-[width] duration-base",
                tone === "warning" ? "bg-warning" : "bg-fg-2"
              )}
              style={{ width: `${Math.max(fillPct, budget.usedTokens > 0 ? 4 : 0)}%` }}
            />
          </div>
        ) : null}

        <div className="flex flex-wrap items-center justify-between gap-2 text-eyebrow text-subtle tabular-nums">
          <span>{secondary}</span>
          {budget.capUsd !== null || budget.capTokens !== null ? (
            <span>{m.session_background_resets_at_midnight({}, { locale })}</span>
          ) : null}
        </div>
      </div>

      {showUnpricedAlert ? (
        <Alert data-testid="companion-budget-unpriced-alert" variant="warning">
          <TriangleAlert aria-hidden="true" className="size-4" />
          <AlertTitle>{m.session_background_includes_unpriced_usage({}, { locale })}</AlertTitle>
          <AlertDescription>
            {m.session_background_one_or_more_calls_today_used_a_model({}, { locale })}
          </AlertDescription>
        </Alert>
      ) : null}
    </div>
  );
}
