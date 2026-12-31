import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
import { useLocale } from "@compozy/i18n/react";
import { cn } from "@compozy/ui";

import { formatAmount, formatResetMoment } from "../lib/format";
import {
  distinctLimitName,
  formatRemaining,
  limitInk,
  type ProviderUsageLimit,
} from "../lib/limits";

import { ProviderUsageQuotaBar } from "./provider-usage-quota-bar";

/** The raw counts, when the provider reports them: "380 of 500 requests left". */
function amounts({ used, limit }: ProviderUsageLimit, locale: Locale): string | null {
  if (!used) return null;
  const rest = limit && limit.unit === used.unit ? Number(limit.value) - Number(used.value) : NaN;
  if (!limit || !Number.isFinite(rest)) {
    return m.web_core_format_amount_used({ format_amount: formatAmount(used, locale) }, { locale });
  }
  const left = formatAmount({ ...used, value: String(Math.max(0, rest)) }, locale);
  return m.web_core_usage_left(
    {
      value: m.web_core_format_amount_of_format_amount_1(
        { format_amount: left, format_amount_1: formatAmount(limit, locale) },
        { locale }
      ),
    },
    { locale }
  );
}

export interface ProviderUsageWindowLineProps {
  limit: ProviderUsageLimit;
  /** Every limit of the sign-in, so two limits with one name also say their period. */
  limits: readonly ProviderUsageLimit[];
  now: number;
  stale: boolean;
}

/** One limit of an open row: its name, what is left, when it comes back, and the bar. */
export function ProviderUsageWindowLine({
  limit,
  limits,
  now,
  stale,
}: ProviderUsageWindowLineProps) {
  const locale = useLocale();
  const name = distinctLimitName(limit, limits, locale);
  const counts = amounts(limit, locale);
  return (
    <li
      className="flex flex-col gap-1.5"
      data-known={limit.remaining !== null}
      data-slot="provider-usage-window"
    >
      <span className="flex items-baseline gap-2 text-small-body">
        <span className="min-w-0 font-medium wrap-anywhere text-fg">{name}</span>
        <bdi className={cn("tabular-nums", limitInk(limit.remaining, stale))} dir="ltr">
          {formatRemaining(limit.remaining, locale)}
        </bdi>
        <span className="ms-auto text-end text-meta text-muted-foreground tabular-nums">
          {formatResetMoment(limit, now, locale)}
        </span>
      </span>
      <ProviderUsageQuotaBar label={name} remaining={limit.remaining} stale={stale} />
      {counts ? (
        <span className="text-meta text-muted-foreground tabular-nums">{counts}</span>
      ) : null}
    </li>
  );
}
