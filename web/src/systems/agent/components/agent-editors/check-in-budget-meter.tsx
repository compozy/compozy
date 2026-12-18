/**
 * Truthful Daily Budget meter shared between `CheckInBudgetCard` and the right rail.
 * Strictly numeric + status pills + HelpTip — active budget alerts live once in `CheckInBudgetCard`.
 */
import { HelpTip, Pill, cn } from "@compozy/ui";

import { formatDailyBudgetMeter } from "../../lib/agent-daily-budget";
import type { AgentInstancePayload } from "../../types";

export interface CheckInBudgetMeterProps {
  instance: Pick<
    AgentInstancePayload,
    "daily_budget" | "daily_budget_usage" | "pause_reason" | "state"
  >;
  compact?: boolean;
  className?: string;
}

export function CheckInBudgetMeter({
  instance,
  compact = false,
  className,
}: CheckInBudgetMeterProps) {
  const meter = formatDailyBudgetMeter(instance);

  return (
    <div className={cn("flex flex-col gap-2", className)} data-testid="daily-budget-meter">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="flex items-center gap-1.5 text-small-body font-medium text-fg tabular-nums">
          <span>{meter.primary}</span>
          {!compact && meter.hasUnpricedUsage && !meter.isPausedByBudget ? (
            <HelpTip label="About unpriced model usage">
              One or more turns used unpriced models, so actual spend may exceed the estimated
              subtotal shown.
            </HelpTip>
          ) : null}
        </span>
        {meter.isPausedByBudget ? (
          <Pill size="xs" tone="warning">
            Paused
          </Pill>
        ) : meter.hasUnpricedUsage ? (
          <Pill size="xs" tone="warning">
            Unpriced usage
          </Pill>
        ) : null}
      </div>

      {meter.ratio !== null ? (
        <div
          aria-label={`Daily budget usage ${meter.fillPct}%`}
          aria-valuemax={100}
          aria-valuemin={0}
          aria-valuenow={meter.fillPct}
          className="relative h-2 w-full overflow-hidden rounded-pill bg-bar-fill"
          role="progressbar"
        >
          <div
            className={cn(
              "h-full rounded-pill transition-[width] duration-base",
              meter.tone === "warning" ? "bg-warning" : "bg-fg-2"
            )}
            style={{ width: `${Math.max(meter.fillPct, meter.hasUsage ? 4 : 0)}%` }}
          />
        </div>
      ) : null}

      <div className="flex flex-wrap items-center justify-between gap-2 text-eyebrow text-subtle tabular-nums">
        <span>{meter.secondary}</span>
        {!compact && meter.hasAnyCap ? <span>Resets 00:00</span> : null}
      </div>
    </div>
  );
}
