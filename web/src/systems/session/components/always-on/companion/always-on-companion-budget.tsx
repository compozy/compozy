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
  const { primary, secondary, ratio, tone } = formatCompanionBudgetHeadline(budget);
  const fillPct = ratio === null ? 0 : Math.min(100, Math.round(ratio * 100));
  const showUnpricedAlert = budget.hasUnpricedUsage && !budgetAlertShownInHeader;

  return (
    <div className="flex flex-col gap-2.5" data-testid="companion-budget-section">
      <div className="flex items-center justify-between gap-2">
        <FieldHeader>
          <Eyebrow className="text-fg">Daily budget</Eyebrow>
          <HelpTip label="About daily budget">
            Spend estimates follow provider pricing. In-flight turns finish before checks pause.
          </HelpTip>
        </FieldHeader>
        {canOpenSettings && onEditBudget ? (
          <Button onClick={onEditBudget} size="xs" type="button" variant="quiet">
            Edit caps
          </Button>
        ) : null}
      </div>

      <div className="flex flex-col gap-2">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="text-small-body font-medium text-fg tabular-nums">{primary}</span>
          {budget.pausedForBudget ? (
            <Pill size="xs" tone="warning">
              Paused
            </Pill>
          ) : budget.hasUnpricedUsage ? (
            <Pill size="xs" tone="warning">
              Unpriced usage
            </Pill>
          ) : null}
        </div>

        {ratio !== null ? (
          <div
            aria-label={`Daily budget usage ${fillPct}%`}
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
            <span>Resets 00:00 UTC</span>
          ) : null}
        </div>
      </div>

      {showUnpricedAlert ? (
        <Alert data-testid="companion-budget-unpriced-alert" variant="warning">
          <TriangleAlert aria-hidden="true" className="size-4" />
          <AlertTitle>Includes unpriced usage</AlertTitle>
          <AlertDescription>
            One or more calls today used a model without pricing data, so actual spend may exceed
            the estimated subtotal shown.
          </AlertDescription>
        </Alert>
      ) : null}
    </div>
  );
}
