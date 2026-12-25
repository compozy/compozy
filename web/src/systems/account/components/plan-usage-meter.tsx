import * as m from "@compozy/i18n/messages/account";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import { cn, Pill, Progress, ProgressLabel, ProgressValue, StackedProgress } from "@compozy/ui";

const MAX_DISCRETE_SEGMENTS = 10;

export interface PlanUsageMeterProps {
  label: ReactNode;
  /** Number of slots currently in use (or active computers). */
  used: number;
  /**
   * Plan cap for this resource:
   * - `null` = unlimited (renders count + muted Unlimited label, never a fake 100% bar)
   * - `0` = locked / not included on plan (renders "Part of Pro" instead of "0 of 0")
   * - `1..10` = discrete pill segments (one segment per slot)
   * - `>10` = continuous Progress bar
   */
  limit: number | null;
  /**
   * Plural noun for the readout, e.g. "remote computers" or "hosted routes". The full layout shows
   * the label beside the number, so there only the accessible name carries the noun.
   */
  unitLabel?: string;
  /** Copy when `limit === 0`, default "Part of Pro". */
  lockedLabel?: string;
  /** Copy when `limit === null`, default "Unlimited on Pro". */
  unlimitedLabel?: string;
  /**
   * When downgraded, renders a stacked breakdown showing `used` active +
   * `needsProCount` limited computers instead of a single fill bar.
   */
  needsProCount?: number;
  /** Optional inline CTA (e.g. Upgrade button) aligned to the right. */
  action?: ReactNode;
  /** Compact inline layout for list header lines (thin bar + readout + action on one line). */
  compact?: boolean;
  className?: string;
}

/**
 * Contextual plan-quota meter (`research-product` §3.2, `research-references` §4.1):
 * - Neutral foreground / brand fill for normal usage (amber is reserved for attention)
 * - Discrete pill segments for caps `<= 10`, smooth `Progress` bar above 10
 * - `StackedProgress` (`brand` active + muted `neutral` needs Pro) when downgraded
 * - Honest `Part of Pro` when `limit === 0`, and `Unlimited` when `limit === null`
 */
export function PlanUsageMeter({
  label,
  used,
  limit,
  unitLabel,
  lockedLabel,
  unlimitedLabel,
  needsProCount = 0,
  action,
  compact = false,
  className,
}: PlanUsageMeterProps) {
  const locale = useLocale();
  const unitSuffix = unitLabel ? ` ${unitLabel}` : "";
  const ariaPrefix = typeof label === "string" ? label : m.account_plan_usage({}, { locale });

  if (limit === 0) {
    return (
      <LockedUsageMeter
        action={action}
        className={className}
        compact={compact}
        label={label}
        lockedLabel={lockedLabel}
      />
    );
  }

  if (needsProCount > 0) {
    return (
      <DowngradedUsageMeter
        action={action}
        ariaPrefix={ariaPrefix}
        className={className}
        compact={compact}
        label={label}
        needsProCount={needsProCount}
        used={used}
      />
    );
  }

  if (limit === null) {
    return (
      <UnlimitedUsageMeter
        action={action}
        className={className}
        compact={compact}
        label={label}
        unitSuffix={unitSuffix}
        unlimitedLabel={unlimitedLabel}
        used={used}
      />
    );
  }

  const accessibleReadout = m.account_used_of_limit_unit_suffix(
    { used, limit, unit_suffix: unitSuffix },
    { locale }
  );
  const readout = compact
    ? accessibleReadout
    : m.account_used_of_limit_unit_suffix({ used, limit, unit_suffix: "" }, { locale });

  if (limit <= MAX_DISCRETE_SEGMENTS) {
    return (
      <DiscreteUsageMeter
        accessibleReadout={accessibleReadout}
        action={action}
        ariaPrefix={ariaPrefix}
        className={className}
        compact={compact}
        label={label}
        limit={limit}
        readout={readout}
        used={used}
      />
    );
  }

  return (
    <ContinuousUsageMeter
      accessibleReadout={accessibleReadout}
      action={action}
      ariaPrefix={ariaPrefix}
      className={className}
      compact={compact}
      label={label}
      limit={limit}
      readout={readout}
      used={used}
    />
  );
}

type UsageMeterViewProps = Pick<
  PlanUsageMeterProps,
  "action" | "className" | "compact" | "label" | "used"
> & { ariaPrefix: string };

/** `readout` is what the row shows; `accessibleReadout` also names the unit. */
type UsageReadoutProps = { accessibleReadout: string; limit: number; readout: string };

type CapStateProps = Pick<PlanUsageMeterProps, "action" | "className" | "compact" | "label">;

function LockedUsageMeter({
  action,
  className,
  compact,
  label,
  lockedLabel,
}: CapStateProps & Pick<PlanUsageMeterProps, "lockedLabel">) {
  const locale = useLocale();

  return (
    <div
      className={cn(
        "flex min-w-0 flex-wrap items-center justify-between gap-2",
        compact ? "text-meta" : "text-small-body",
        className
      )}
      data-slot="plan-usage-meter"
      data-state="locked"
    >
      {label ? <span className="font-medium text-fg">{label}</span> : null}
      <div className="flex items-center gap-2">
        <Pill size="xs" tone="brand">
          {lockedLabel ?? m.account_part_of_pro({}, { locale })}
        </Pill>
        {action}
      </div>
    </div>
  );
}

function UnlimitedUsageMeter({
  action,
  className,
  compact,
  label,
  unitSuffix,
  unlimitedLabel,
  used,
}: CapStateProps &
  Pick<PlanUsageMeterProps, "unlimitedLabel" | "used"> & {
    unitSuffix: string;
  }) {
  const locale = useLocale();

  return (
    <div
      className={cn(
        "flex min-w-0 flex-wrap items-center justify-between gap-2",
        compact ? "text-meta" : "text-small-body",
        className
      )}
      data-slot="plan-usage-meter"
      data-state="unlimited"
    >
      {label ? <span className="font-medium text-fg">{label}</span> : null}
      <div className="flex items-center gap-2">
        <span className="text-meta text-muted-foreground tabular-nums">
          {used}
          {unitSuffix ? (
            <span className={compact ? undefined : "sr-only"}>{unitSuffix}</span>
          ) : null}
        </span>
        <span aria-hidden="true" className="size-0.5 rounded-full bg-faint" />
        <span className="text-meta text-subtle">
          {unlimitedLabel ?? m.account_unlimited_on_pro({}, { locale })}
        </span>
        {action}
      </div>
    </div>
  );
}

function DowngradedUsageMeter({
  action,
  ariaPrefix,
  className,
  compact,
  label,
  needsProCount,
  used,
}: UsageMeterViewProps & { needsProCount: number }) {
  const locale = useLocale();

  const total = used + needsProCount;
  const summary =
    needsProCount === 1
      ? m.account_needs_pro_single({ used }, { locale })
      : m.account_used_active_needs_pro_count_need_pro(
          { used, needs_pro_count: needsProCount },
          { locale }
        );

  if (compact) {
    return (
      <div
        className={cn("flex min-w-0 flex-wrap items-center gap-2.5", className)}
        data-slot="plan-usage-meter"
        data-state="downgraded"
      >
        <StackedProgress
          ariaLabel={`${ariaPrefix}: ${summary}`}
          className="h-1 w-20 shrink-0"
          segments={[
            { value: used, tone: "brand", label: m.account_active({}, { locale }) },
            { value: needsProCount, tone: "neutral", label: m.account_needs_pro({}, { locale }) },
          ]}
          total={total}
        />
        <span className="text-meta text-muted-foreground tabular-nums">{summary}</span>
        {action}
      </div>
    );
  }

  return (
    <div
      className={cn("flex min-w-0 flex-col gap-2", className)}
      data-slot="plan-usage-meter"
      data-state="downgraded"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-small-body font-medium text-fg">{label}</span>
        <div className="flex flex-wrap items-center gap-2.5">
          <span className="text-meta text-muted-foreground tabular-nums">{summary}</span>
          {action}
        </div>
      </div>
      <StackedProgress
        ariaLabel={`${ariaPrefix}: ${summary}`}
        className="h-1"
        segments={[
          { value: used, tone: "brand", label: m.account_active({}, { locale }) },
          { value: needsProCount, tone: "neutral", label: m.account_needs_pro({}, { locale }) },
        ]}
        total={total}
      />
    </div>
  );
}

function ContinuousUsageMeter({
  accessibleReadout,
  action,
  ariaPrefix,
  className,
  compact,
  label,
  limit,
  readout,
  used,
}: UsageMeterViewProps & UsageReadoutProps) {
  const state = used >= limit ? "at-limit" : "within-limit";
  const pct = Math.max(0, Math.min(100, Math.round((used / limit) * 100)));

  if (compact) {
    return (
      <div
        className={cn("flex min-w-0 flex-wrap items-center gap-2.5", className)}
        data-slot="plan-usage-meter"
        data-state={state}
      >
        <meter
          aria-label={`${ariaPrefix}: ${accessibleReadout}`}
          className="sr-only"
          max={limit}
          min={0}
          value={used}
        />
        <span
          aria-hidden="true"
          className="relative inline-flex h-1 w-20 shrink-0 overflow-hidden rounded-full bg-surface-2"
        >
          <span
            aria-hidden="true"
            className="h-full rounded-full bg-brand"
            style={{ width: `${pct}%` }}
          />
        </span>
        <span className="text-meta text-muted-foreground tabular-nums">{readout}</span>
        {action}
      </div>
    );
  }

  return (
    <div
      className={cn("flex min-w-0 flex-col gap-1.5", className)}
      data-slot="plan-usage-meter"
      data-state={state}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Progress className="flex-1" tone="brand" value={pct}>
          <ProgressLabel>{label}</ProgressLabel>
          <ProgressValue>{() => readout}</ProgressValue>
        </Progress>
        {action}
      </div>
    </div>
  );
}

function DiscreteUsageMeter({
  accessibleReadout,
  action,
  ariaPrefix,
  className,
  compact,
  label,
  limit,
  readout,
  used,
}: UsageMeterViewProps & UsageReadoutProps) {
  const fillClass = used >= limit ? "bg-brand" : "bg-fg";

  if (compact) {
    return (
      <div
        className={cn("flex min-w-0 flex-wrap items-center gap-2.5", className)}
        data-slot="plan-usage-meter"
        data-state={used >= limit ? "at-limit" : "within-limit"}
      >
        <meter
          aria-label={`${ariaPrefix}: ${accessibleReadout}`}
          className="sr-only"
          max={limit}
          min={0}
          value={used}
        />
        <div aria-hidden="true" className="flex w-16 shrink-0 items-center gap-0.5">
          {Array.from({ length: limit }, (_, index) => {
            const filled = index < used;
            return (
              <span
                aria-hidden="true"
                className={cn(
                  "h-1 flex-1 rounded-full transition-colors duration-base",
                  filled ? fillClass : "bg-surface-2"
                )}
                data-filled={filled ? "true" : "false"}
                key={index}
              />
            );
          })}
        </div>
        <span className="text-meta text-muted-foreground tabular-nums">{readout}</span>
        {action}
      </div>
    );
  }

  return (
    <div
      className={cn("flex min-w-0 flex-col gap-2", className)}
      data-slot="plan-usage-meter"
      data-state={used >= limit ? "at-limit" : "within-limit"}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-small-body font-medium text-fg">{label}</span>
        <div className="flex flex-wrap items-center gap-2.5">
          <span className="text-meta text-muted-foreground tabular-nums">{readout}</span>
          {action}
        </div>
      </div>
      <meter
        aria-label={`${ariaPrefix}: ${accessibleReadout}`}
        className="sr-only"
        max={limit}
        min={0}
        value={used}
      />
      <div aria-hidden="true" className="flex w-full items-center gap-1">
        {Array.from({ length: limit }, (_, index) => {
          const filled = index < used;
          return (
            <span
              aria-hidden="true"
              className={cn(
                "h-1 flex-1 rounded-full transition-colors duration-base",
                filled ? fillClass : "bg-surface-2"
              )}
              data-filled={filled ? "true" : "false"}
              key={index}
            />
          );
        })}
      </div>
    </div>
  );
}
