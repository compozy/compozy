import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import { TriangleAlert } from "@compozy/ui/icons";

import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  Eyebrow,
  FieldHeader,
  HelpTip,
  IntensityMeter,
  Pill,
  cn,
} from "@compozy/ui";

import type { useCompanionBudget } from "../../../hooks/use-companion-budget";
import { monthlyUsage, monthlyHolds } from "../../../lib/companion-budget";

import {
  formatCompanionBudgetHeadline,
  type CompanionBudgetSnapshot,
} from "./always-on-companion-types";

export interface CompanionBudgetSectionProps {
  budget: CompanionBudgetSnapshot;
  monthlyBudget?: ReturnType<typeof useCompanionBudget>;
  readOnly?: boolean;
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
  readOnly = false,
  monthlyBudget,
}: CompanionBudgetSectionProps) {
  const locale = useLocale();

  const local = monthlyUsage(monthlyBudget?.local, locale);
  const global = monthlyUsage(monthlyBudget?.global, locale);
  const showUnpricedAlert = budget.hasUnpricedUsage && !budgetAlertShownInHeader;

  return (
    <div className="flex flex-col gap-2.5" data-testid="companion-budget-section">
      <div className="flex items-center justify-between gap-2">
        <FieldHeader>
          <Eyebrow className="text-fg">
            {local || global
              ? m.session_background_month_budget({}, { locale })
              : m.session_background_daily_budget({}, { locale })}
          </Eyebrow>
          <HelpTip label={m.session_background_about_daily_budget({}, { locale })}>
            {m.session_background_spend_estimates_follow_provider_pricing_in_flight_turns(
              {},
              { locale }
            )}
          </HelpTip>
        </FieldHeader>
        {!readOnly && canOpenSettings && onEditBudget ? (
          <Button onClick={onEditBudget} size="xs" type="button" variant="quiet">
            {m.session_background_edit_caps({}, { locale })}
          </Button>
        ) : null}
      </div>

      <div className={cn("grid min-w-0 gap-3", (local || global) && "grid-cols-2")}>
        <DailyUsage budget={budget} />
        <MonthlyUsage local={local} global={global} />
      </div>
      {monthlyBudget && <MonthlyActions model={monthlyBudget} readOnly={readOnly} />}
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

function DailyUsage({ budget }: { budget: CompanionBudgetSnapshot }) {
  const locale = useLocale();
  const { primary, secondary, ratio } = formatCompanionBudgetHeadline(budget, locale);
  return (
    <div className="flex min-w-0 flex-col gap-1 wrap-anywhere">
      <Eyebrow>{m.session_background_month_today({}, { locale })}</Eyebrow>
      {ratio !== null && (
        <BudgetMeter
          ratio={ratio}
          label={m.session_background_daily_budget_usage_fill_pct(
            { fill_pct: Math.floor(ratio * 100) },
            { locale }
          )}
        />
      )}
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

      <span className="text-eyebrow text-subtle tabular-nums">{secondary}</span>
      {ratio !== null && (
        <span className="text-eyebrow text-subtle">
          {m.session_background_resets_at_midnight({}, { locale })}
        </span>
      )}
    </div>
  );
}

function BudgetMeter({ ratio, label }: { ratio: number; label: string }) {
  const percent = Math.floor(ratio * 100);
  const tone = ratio >= 1 ? "text-destructive" : ratio >= 0.8 ? "text-warning" : "text-subtle";
  return (
    <div className={cn("flex items-center gap-2 text-small-body font-medium tabular-nums", tone)}>
      <IntensityMeter
        aria-hidden={false}
        role="progressbar"
        aria-label={label}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={percent}
        position={Math.ceil(ratio * 7)}
      />
      <span>{percent}%</span>
    </div>
  );
}

type Usage = ReturnType<typeof monthlyUsage>;

function MonthlyUsage({ local, global }: { local: Usage; global: Usage }) {
  const locale = useLocale();
  if (!local && !global) return null;
  const agent = m.session_background_month_agent({}, { locale });
  const all = m.session_background_month_all({}, { locale });
  const limit = (global?.ratio ?? -1) > (local?.ratio ?? -1) ? all : agent;
  return (
    <div className="flex min-w-0 flex-col gap-1 wrap-anywhere">
      <Eyebrow>{m.session_background_month_title({}, { locale })}</Eyebrow>
      <BudgetMeter
        ratio={Math.max(local?.ratio ?? 0, global?.ratio ?? 0)}
        label={m.session_background_month_usage({ scope: limit }, { locale })}
      />
      {local && <MonthlyTotal usage={local} label={global ? agent : undefined} />}
      {global && <MonthlyTotal usage={global} label={all} />}
    </div>
  );
}

function MonthlyTotal({ usage, label }: { usage: NonNullable<Usage>; label?: string }) {
  return (
    <>
      {label && <span className="text-eyebrow text-subtle">{label}</span>}
      <span className="text-small-body font-medium text-fg tabular-nums">{usage.amount}</span>
      <span className="text-eyebrow text-subtle tabular-nums">{usage.tokens}</span>
    </>
  );
}

function MonthlyActions({
  model,
  readOnly,
}: {
  model: ReturnType<typeof useCompanionBudget>;
  readOnly: boolean;
}) {
  const locale = useLocale();
  const holds = monthlyHolds(model.local, model.global);
  if (!holds.all && !holds.agent) return null;
  return (
    <div className="flex flex-col gap-1 text-small-body">
      {model.local?.paused && (
        <p className="text-destructive">{m.session_background_month_paused({}, { locale })}</p>
      )}
      {holds.all && (
        <p className="text-destructive">
          {holds.agent
            ? m.session_background_month_paused_all({}, { locale })
            : m.session_background_month_exempt({}, { locale })}
        </p>
      )}
      {!readOnly && (
        <div className="flex flex-wrap gap-2">
          {model.onResume && (
            <Button
              type="button"
              variant="secondary"
              size="xs"
              disabled={model.pending}
              onClick={model.onResume}
            >
              {m.session_background_resume({}, { locale })}
            </Button>
          )}
          {model.onResumeAll && (
            <Button
              type="button"
              variant="secondary"
              size="xs"
              disabled={model.pending}
              onClick={model.onResumeAll}
            >
              {m.session_background_month_resume_all({}, { locale })}
            </Button>
          )}
        </div>
      )}
      {model.failed && (
        <p role="alert" className="text-destructive">
          {m.session_background_month_resume_failed({}, { locale })}
        </p>
      )}
    </div>
  );
}
