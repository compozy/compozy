import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
import { useLocale } from "@compozy/i18n/react";
import { cn, Progress, ProgressLabel } from "@compozy/ui";

import {
  clampPercent,
  formatAgo,
  formatAmount,
  formatPercent,
  formatPlan,
  formatResetsAt,
  formatShortDate,
  formatWindowReset,
} from "../lib/format";
import { hasKnownPercent, severityForPercent, toneForSeverity } from "../lib/severity";
import { showsUsageData } from "../lib/status";
import type {
  ProviderUsageBalance,
  ProviderUsageSpendCap,
  ProviderUsageTarget,
  ProviderUsageWindow,
} from "../types";

export interface ProviderUsageDetailProps {
  target: ProviderUsageTarget;
  now: number;
  /** A status message already shown immediately above these details. */
  statusText?: string;
  className?: string;
}

function joinParts(parts: ReadonlyArray<string | null | undefined>): string {
  return parts.filter((part): part is string => Boolean(part)).join(" · ");
}

function windowAmounts(window: ProviderUsageWindow, locale: Locale = getLocale()): string | null {
  if (window.used && window.limit) {
    return m.web_core_format_amount_of_format_amount_1(
      {
        format_amount: String(formatAmount(window.used)),
        format_amount_1: String(formatAmount(window.limit)),
      },
      { locale }
    );
  }
  return window.used
    ? m.web_core_format_amount_used(
        { format_amount: String(formatAmount(window.used)) },
        { locale }
      )
    : null;
}

function UsageWindowLine({
  window,
  now,
  stale,
}: {
  window: ProviderUsageWindow;
  now: number;
  stale: boolean;
}) {
  const locale = useLocale();

  const reset = formatWindowReset(window, now, locale);
  if (!hasKnownPercent(window)) {
    // Unknown is not zero: no bar, the words say so.
    return (
      <li data-slot="provider-usage-window" data-known="false" className="flex flex-col gap-0.5">
        <span className="text-small-body font-medium text-fg">{window.label}</span>
        <span className="text-meta text-muted-foreground">
          <bdi dir="ltr">
            {joinParts([
              m.web_core_usage_unknown({}, { locale }),
              windowAmounts(window, locale),
              reset,
            ])}
          </bdi>
        </span>
      </li>
    );
  }
  const severity = severityForPercent(window.used_percent);
  const usage = m.web_core_format_percent_used(
    { format_percent: String(formatPercent(window.used_percent)) },
    { locale }
  );
  return (
    <li data-slot="provider-usage-window" data-known="true" data-severity={severity}>
      <Progress
        value={clampPercent(window.used_percent)}
        tone={toneForSeverity(severity)}
        getAriaValueText={() => usage}
        className={cn(
          "min-w-0 items-baseline gap-x-2 gap-y-1",
          stale && "[&_[data-slot=progress-track]]:opacity-50"
        )}
      >
        <ProgressLabel>{window.label}</ProgressLabel>
        <span className="min-w-0 text-meta text-muted-foreground tabular-nums @sm/usage-row:ms-auto">
          <bdi dir="ltr">
            {joinParts([
              severity === "exhausted"
                ? m.web_core_usage_limit_reached({ usage }, { locale })
                : usage,
              windowAmounts(window, locale),
              reset,
            ])}
          </bdi>
        </span>
      </Progress>
    </li>
  );
}

function spendCapText(
  cap: ProviderUsageSpendCap,
  now: number,
  locale: Locale = getLocale()
): string {
  // A missing limit is "no cap reported", never "unlimited".
  const amount = cap.limit
    ? m.web_core_format_amount_of_format_amount_1(
        {
          format_amount: String(formatAmount(cap.used)),
          format_amount_1: String(formatAmount(cap.limit)),
        },
        { locale }
      )
    : m.web_core_format_amount_spent({ format_amount: String(formatAmount(cap.used)) }, { locale });
  return joinParts([
    amount,
    cap.enabled === false ? m.web_core_spend_cap_off({}, { locale }) : null,
    formatResetsAt(cap.resets_at, now, locale),
  ]);
}

function balanceText(balance: ProviderUsageBalance, locale: Locale = getLocale()): string {
  const expires = formatShortDate(balance.expires_at);
  return joinParts([
    formatAmount(balance.remaining),
    expires ? m.web_core_expires_expires({ expires }, { locale }) : null,
  ]);
}

function FactRow({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex min-w-0 items-baseline justify-between gap-3 wrap-anywhere">
      <dt className="max-w-2/5 shrink-0 text-meta text-muted-foreground">{label}</dt>
      <dd className="min-w-0 text-end text-meta text-fg tabular-nums">
        <bdi dir="auto">{value}</bdi>
      </dd>
    </div>
  );
}

function SourceFacts({ target, now }: { target: ProviderUsageTarget; now: number }) {
  const locale = useLocale();

  const facts: Array<{ label: string; value: string }> = [];
  if (target.account?.label)
    facts.push({ label: m.web_core_account({}, { locale }), value: target.account.label });
  if (target.account?.plan)
    facts.push({ label: m.web_core_plan({}, { locale }), value: formatPlan(target.account.plan) });
  if (target.source)
    facts.push({ label: m.web_core_source({}, { locale }), value: target.source.label });
  const measured = showsUsageData(target) ? formatAgo(target.measured_at, now, locale) : null;
  if (measured) facts.push({ label: m.web_core_measured({}, { locale }), value: measured });
  if (facts.length === 0) return null;
  return (
    <dl
      aria-label={m.web_core_provider_name_source(
        { provider_name: target.provider_name },
        { locale }
      )}
      className="flex flex-col gap-1 border-t border-line-soft pt-2"
    >
      {facts.map(fact => (
        <FactRow key={fact.label} label={fact.label} value={fact.value} />
      ))}
    </dl>
  );
}

function MoneyFacts({ target, now }: { target: ProviderUsageTarget; now: number }) {
  const locale = useLocale();

  if (target.spend_caps.length === 0 && target.balances.length === 0) return null;
  return (
    <dl
      aria-label={m.web_core_provider_name_spend(
        { provider_name: target.provider_name },
        { locale }
      )}
      className="flex flex-col gap-1"
    >
      {target.spend_caps.map(cap => (
        <FactRow key={`cap-${cap.id}`} label={cap.label} value={spendCapText(cap, now, locale)} />
      ))}
      {target.balances.map(balance => (
        <FactRow
          key={`balance-${balance.id}`}
          label={balance.label}
          value={balanceText(balance, locale)}
        />
      ))}
    </dl>
  );
}

/**
 * Every window, then money in its own units (balances and spend caps, never
 * summed), then who and where the numbers come from and when they were
 * measured, and the provider's error message when the row failed.
 */
export function ProviderUsageDetail({
  target,
  now,
  statusText,
  className,
}: ProviderUsageDetailProps) {
  const locale = useLocale();

  const hasData = showsUsageData(target);
  const stale = target.status === "stale";
  const errorMessage = target.status === "error" || stale ? target.error?.message.trim() : "";

  return (
    <div data-slot="provider-usage-detail" className={cn("flex min-w-0 flex-col gap-3", className)}>
      {hasData && target.windows.length > 0 ? (
        <ul
          aria-label={m.web_core_provider_name_limits(
            { provider_name: target.provider_name },
            { locale }
          )}
          className="flex flex-col gap-2.5"
        >
          {target.windows.map(window => (
            <UsageWindowLine key={window.id} window={window} now={now} stale={stale} />
          ))}
        </ul>
      ) : null}
      {hasData ? <MoneyFacts target={target} now={now} /> : null}
      {errorMessage && errorMessage !== statusText ? (
        <p data-slot="provider-usage-error" className="text-meta text-pretty text-muted-foreground">
          {errorMessage}
        </p>
      ) : null}
      <SourceFacts target={target} now={now} />
    </div>
  );
}
