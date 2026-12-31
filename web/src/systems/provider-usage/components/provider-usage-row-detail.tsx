import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
import { useLocale } from "@compozy/i18n/react";
import { Pin, PinOff, RefreshCw } from "@compozy/ui/icons";

import { Button, Icon, Spinner } from "@compozy/ui";

import {
  formatAmount,
  formatAmountLeft,
  formatClock,
  formatMoment,
  formatResetsIn,
  formatShortDate,
  parseTime,
} from "../lib/format";
import type { ProviderAccountTest } from "../hooks/use-provider-proxy";
import type { ProviderUsageRowModel } from "../lib/view-model";
import type { ProviderUsageBalance, ProviderUsageSpendCap } from "../types";

import { ProviderUsageAccountTest } from "./provider-usage-account-test";
import { ProviderUsageWindowLine } from "./provider-usage-window-line";

function joinParts(parts: ReadonlyArray<string | null>): string {
  return parts.filter((part): part is string => Boolean(part)).join(" · ");
}

function spendCapText(cap: ProviderUsageSpendCap, now: number, locale: Locale): string {
  const used = formatAmount(cap.used, locale);
  // A missing limit is "no cap reported", never "unlimited".
  const amount = cap.limit
    ? m.web_core_format_amount_of_format_amount_1(
        { format_amount: used, format_amount_1: formatAmount(cap.limit, locale) },
        { locale }
      )
    : m.web_core_format_amount_spent({ format_amount: used }, { locale });
  return joinParts([
    amount,
    cap.enabled === false ? m.web_core_spend_cap_off({}, { locale }) : null,
    formatResetsIn({ resetsAt: parseTime(cap.resets_at), resetText: "" }, now, locale),
  ]);
}

function balanceText(balance: ProviderUsageBalance, locale: Locale): string {
  const expires = formatShortDate(balance.expires_at, locale);
  return joinParts([
    formatAmountLeft(balance.remaining, locale),
    expires ? m.web_core_expires_expires({ expires }, { locale }) : null,
  ]);
}

function lastReading(row: ProviderUsageRowModel, now: number, locale: Locale): string {
  const at = parseTime(row.target.measured_at);
  if (at === null) return m.web_core_usage_never({}, { locale });
  const today = new Date(at).toDateString() === new Date(now).toDateString();
  return today ? formatClock(at, locale) : formatMoment(at, now, locale);
}

function Fact({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex min-w-0 items-baseline justify-between gap-3 text-meta wrap-anywhere">
      <dt className="max-w-2/5 shrink-0 text-muted-foreground">{label}</dt>
      <dd className="min-w-0 text-end text-fg tabular-nums">
        <bdi dir="auto">{value}</bdi>
      </dd>
    </div>
  );
}

/** Who a direct sign-in is and where its numbers come from. The proxy is the source of a pool. */
function SignInFacts({ row, name }: { row: ProviderUsageRowModel; name: string }) {
  const locale = useLocale();
  const { source } = row.target;
  return (
    <>
      {row.login === name ? <Fact label={m.web_core_account({}, { locale })} value={name} /> : null}
      {row.plan ? <Fact label={m.web_core_plan({}, { locale })} value={row.plan} /> : null}
      {source ? <Fact label={m.web_core_source({}, { locale })} value={source.label} /> : null}
    </>
  );
}

/** Money in its own units, then who and where the numbers come from, and when they were read. */
function RowFacts({ row, name, now }: { row: ProviderUsageRowModel; name: string; now: number }) {
  const locale = useLocale();
  const { target } = row;
  return (
    <dl className="flex flex-col gap-1.5">
      {target.spend_caps.map(cap => (
        <Fact key={`cap-${cap.id}`} label={cap.label} value={spendCapText(cap, now, locale)} />
      ))}
      {target.balances.map(balance => (
        <Fact
          key={`balance-${balance.id}`}
          label={balance.label}
          value={balanceText(balance, locale)}
        />
      ))}
      {row.account ? null : <SignInFacts name={name} row={row} />}
      <Fact
        label={m.web_core_usage_last_reading({}, { locale })}
        value={lastReading(row, now, locale)}
      />
    </dl>
  );
}

function RowActions({
  name,
  canPin,
  pinned,
  onTogglePin,
  onRefresh,
  refreshing,
}: {
  name: string;
  canPin: boolean;
  pinned: boolean;
  onTogglePin?: () => void;
  onRefresh?: () => void;
  refreshing: boolean;
}) {
  const locale = useLocale();
  return (
    <div className="flex flex-wrap items-center gap-2">
      {canPin ? (
        <Button className="border-line-strong" onClick={onTogglePin} size="sm" variant="outline">
          <Icon as={pinned ? PinOff : Pin} />
          {pinned ? m.web_core_usage_unpin({}, { locale }) : m.web_core_usage_pin({}, { locale })}
        </Button>
      ) : null}
      <span className="flex-1" />
      {onRefresh ? (
        <Button
          aria-busy={refreshing || undefined}
          aria-label={`${m.web_core_refresh({}, { locale })}, ${name}`}
          className="border-line-strong"
          disabled={refreshing}
          onClick={onRefresh}
          size="sm"
          variant="outline"
        >
          {refreshing ? <Spinner aria-hidden="true" className="size-3" /> : <Icon as={RefreshCw} />}
          {m.web_core_refresh({}, { locale })}
        </Button>
      ) : null}
    </div>
  );
}

export interface ProviderUsageRowDetailProps {
  row: ProviderUsageRowModel;
  /** The row's name on screen, so hidden names stay hidden here too. */
  name: string;
  now: number;
  /** The numbers are old, or nothing can refresh them now. */
  stale: boolean;
  /** Why the last reading failed. */
  message: string | null;
  pinned?: boolean;
  onTogglePin?: () => void;
  onRefresh?: () => void;
  refreshing?: boolean;
  /** Tests the account now. Absent when nobody can ask for it here. */
  accountTest?: ProviderAccountTest;
}

/**
 * Every limit, then money in its own units (balances and spend caps, never summed), then who and
 * where the numbers come from and when they were read, with the row's actions at the end.
 */
export function ProviderUsageRowDetail({
  row,
  name,
  now,
  stale,
  message,
  pinned = false,
  onTogglePin,
  onRefresh,
  refreshing = false,
  accountTest,
}: ProviderUsageRowDetailProps) {
  const locale = useLocale();
  const { limits } = row;
  const canPin = onTogglePin !== undefined && (row.tightest !== null || pinned);
  return (
    <div className="flex flex-col gap-4 px-4 pt-1 pb-4" data-slot="provider-usage-detail">
      {message ? (
        <p className="text-small-body text-pretty wrap-anywhere text-fg-2">{message}</p>
      ) : null}
      {limits.length > 0 ? (
        <ul
          aria-label={m.web_core_provider_name_limits({ provider_name: name }, { locale })}
          className="flex flex-col gap-3"
        >
          {limits.map(limit => (
            <ProviderUsageWindowLine
              key={limit.id}
              limit={limit}
              limits={limits}
              now={now}
              stale={stale}
            />
          ))}
        </ul>
      ) : null}
      <RowFacts name={name} now={now} row={row} />
      {row.account && accountTest ? (
        <ProviderUsageAccountTest
          account={{ id: row.id, state: row.account.state }}
          name={name}
          test={accountTest}
        />
      ) : null}
      {canPin || onRefresh ? (
        <RowActions
          canPin={canPin}
          name={name}
          onRefresh={onRefresh}
          onTogglePin={onTogglePin}
          pinned={pinned}
          refreshing={refreshing}
        />
      ) : null}
    </div>
  );
}
