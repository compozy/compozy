import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
import { useLocale } from "@compozy/i18n/react";
import { ChevronRight, Pin, TriangleAlert } from "@compozy/ui/icons";

import {
  cn,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Icon,
  KindIcon,
  providerKindIconRegistry,
} from "@compozy/ui";

import type { ProviderAccountTest } from "../hooks/use-provider-proxy";
import { describeProviderUsageRow } from "../lib/account-status";
import { formatResetWait, formatResetsIn } from "../lib/format";
import {
  formatRemaining,
  formatRemainingLeft,
  limitInk,
  limitName,
  limitTone,
  noLimitText,
  type ProviderUsageLimit,
  type ProviderUsagePeriod,
} from "../lib/limits";
import type { ProviderUsageRowAction, ProviderUsageStatusPresentation } from "../lib/status";
import { rowLimit, rowMoney, signInName, type ProviderUsageRowModel } from "../lib/view-model";

import { ProviderUsageBlockedRow } from "./provider-usage-blocked-row";
import { ProviderUsageQuotaBar } from "./provider-usage-quota-bar";
import { ProviderUsageRowDetail } from "./provider-usage-row-detail";

export interface ProviderUsageRowProps {
  row: ProviderUsageRowModel;
  /** The login, or its masked name. Defaults to the login, else the configured name. */
  name?: string;
  now: number;
  isMacHost: boolean;
  remoteClient?: boolean;
  period?: ProviderUsagePeriod;
  /** The daemon does not answer: the numbers lose their color. */
  unavailable?: boolean;
  onAction?: (providerId: string, action: ProviderUsageRowAction) => void;
  pending?: boolean;
  pinned?: boolean;
  onTogglePin?: () => void;
  /** Tests an account of the proxy that waits for quota. */
  accountTest?: ProviderAccountTest;
  /** Controlled by a list that keeps one row open; a row alone keeps its own state. */
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  className?: string;
}

/** What is left, when it comes back and the bar; or money, for a sign-in without a percent. */
function RowMeter({
  limit,
  money,
  missing,
  now,
  stale,
}: {
  limit: ProviderUsageLimit | null;
  money: string | null;
  /** What to say without a limit and without money; nothing when the caption says why. */
  missing: string | null;
  now: number;
  stale: boolean;
}) {
  const locale = useLocale();
  if (!limit || (limit.remaining === null && money)) {
    const text = money ?? missing;
    return text === null ? null : (
      <bdi
        className={cn(
          "shrink-0 text-end text-meta tabular-nums",
          money && "font-medium",
          stale || !money ? "text-muted-foreground" : "text-fg"
        )}
        dir="auto"
      >
        {text}
      </bdi>
    );
  }
  return (
    <span className="flex w-34 shrink-0 flex-col gap-1.5 @max-[26rem]/usage:w-24">
      <span className="flex items-baseline justify-between gap-2 text-meta tabular-nums">
        <bdi className={cn("font-medium", limitInk(limit.remaining, stale))} dir="ltr">
          {formatRemaining(limit.remaining, locale)}
        </bdi>
        <bdi className="line-clamp-2 min-w-0 text-end text-muted-foreground" dir="auto">
          {formatResetWait(limit, now, locale)}
        </bdi>
      </span>
      <ProviderUsageQuotaBar
        label={limitName(limit, locale)}
        remaining={limit.remaining}
        stale={stale}
      />
    </span>
  );
}

/** "Fable 5 at 12%", when the limit that ends first is worse than the one this row shows. */
function tighterWords(
  { account, tightest }: ProviderUsageRowModel,
  limit: ProviderUsageLimit | null,
  locale: Locale
): string | null {
  // With a proxy the menu bar counts accounts, so no limit of theirs needs an explanation here.
  if (account || !tightest || !limit || limit.remaining === null || tightest.id === limit.id)
    return null;
  if (limitTone(tightest.remaining) === limitTone(limit.remaining)) return null;
  return m.web_core_usage_limit_at(
    { limit: limitName(tightest, locale), percent: formatRemaining(tightest.remaining, locale) },
    { locale }
  );
}

/** The second line, after the state of the sign-in. A problem takes the line for itself. */
function rowCaption(
  {
    row,
    name,
    limit,
    period,
    status,
  }: {
    row: ProviderUsageRowModel;
    name: string;
    limit: ProviderUsageLimit | null;
    period: ProviderUsagePeriod;
    status: ProviderUsageStatusPresentation | null;
  },
  locale: Locale
): string {
  if (status?.warn) return "";
  const otherPeriod = limit !== null && limit.remaining !== null && limit.period !== period;
  return [
    tighterWords(row, limit, locale),
    row.alias === name ? null : row.alias,
    row.plan,
    otherPeriod ? limitName(limit, locale) : null,
  ]
    .filter(Boolean)
    .join(" · ");
}

/** Inline spans join without spaces in the computed name, so the trigger names itself. */
function accessibleName(
  parts: {
    row: ProviderUsageRowModel;
    name: string;
    limit: ProviderUsageLimit | null;
    money: string | null;
    missing: string | null;
    words: Array<string | null>;
    now: number;
  },
  locale: Locale
): string {
  const { row, name, limit, money, missing, words, now } = parts;
  const reading =
    limit && (limit.remaining !== null || !money)
      ? `${limitName(limit, locale)} ${formatRemainingLeft(limit.remaining, locale)}`
      : (money ?? missing);
  return [
    name,
    name.startsWith(row.familyName) ? null : row.familyName,
    row.alias === name ? null : row.alias,
    row.plan,
    reading,
    limit ? formatResetsIn(limit, now, locale) : null,
    ...words,
  ]
    .filter(Boolean)
    .join(", ");
}

/** The name and, under it, the caption. */
function RowWords({
  name,
  status,
  caption,
  muted,
  pinned,
}: {
  name: string;
  status: ProviderUsageStatusPresentation | null;
  caption: string;
  /** Sessions do not use this account. */
  muted: boolean;
  pinned: boolean;
}) {
  return (
    <span className="flex min-w-0 flex-1 flex-col gap-0.5">
      <span className="flex min-w-0 items-center gap-1.5">
        <span
          className={cn(
            "truncate text-body font-medium",
            muted ? "text-muted-foreground" : "text-fg"
          )}
        >
          {name}
        </span>
        {pinned ? (
          <Icon
            aria-hidden="true"
            as={Pin}
            className="size-3 text-muted-foreground"
            data-slot="provider-usage-pin"
          />
        ) : null}
      </span>
      {status || caption ? (
        <span className="flex min-w-0 items-center gap-1 text-meta text-muted-foreground">
          {status?.warn ? (
            <TriangleAlert aria-hidden="true" className="size-3 shrink-0 text-warning" />
          ) : null}
          <span className="truncate">
            {status ? <span className="text-fg-2">{status.text}</span> : null}
            {status && caption ? " · " : null}
            {caption}
          </span>
        </span>
      ) : null}
    </span>
  );
}

/** The closed line of a sign-in with numbers. It opens the row. */
function RowTrigger({
  row,
  name,
  now,
  period,
  status,
  pinned,
  stale,
}: {
  row: ProviderUsageRowModel;
  name: string;
  now: number;
  period: ProviderUsagePeriod;
  status: ProviderUsageStatusPresentation | null;
  pinned: boolean;
  stale: boolean;
}) {
  const locale = useLocale();
  const limit = rowLimit(row, period);
  const money = rowMoney(row, locale);
  const off = row.account?.state === "off";
  // The state of an account already says why it has no numbers.
  const missing =
    status && row.limits.length === 0 ? null : noLimitText(row.limits, period, locale);
  const words = [
    tighterWords(row, limit, locale),
    status?.text ?? null,
    pinned ? m.web_core_usage_pinned({}, { locale }) : null,
  ];
  return (
    <CollapsibleTrigger
      aria-label={accessibleName({ row, name, limit, money, missing, now, words }, locale)}
      className={cn(
        "group/account flex w-full min-w-0 items-center gap-3 px-4 py-3 text-start transition-colors duration-fast",
        "hover:bg-surface-2 focus-visible:shadow-focus-inset focus-visible:outline-none"
      )}
    >
      <KindIcon
        aria-hidden="true"
        className={cn("size-5.5", off && "opacity-50")}
        kind={row.family}
        registry={providerKindIconRegistry}
        tone="default"
      />
      <RowWords
        caption={rowCaption({ row, name, limit, period, status }, locale)}
        muted={off}
        name={name}
        pinned={pinned}
        status={status}
      />
      <RowMeter limit={limit} missing={missing} money={money} now={now} stale={stale} />
      <ChevronRight
        aria-hidden="true"
        className="size-3.5 shrink-0 text-subtle duration-base ease-out group-data-panel-open/account:rotate-90 app-motion-safe:transition-transform"
      />
    </CollapsibleTrigger>
  );
}

/** A sign-in with numbers: its closed line, and every limit, fact and action when it is open. */
function MeasuredRow({
  row,
  name,
  now,
  isMacHost,
  remoteClient,
  period = "week",
  unavailable = false,
  onAction,
  pending = false,
  pinned = false,
  onTogglePin,
  accountTest,
  open,
  onOpenChange,
  className,
}: ProviderUsageRowProps & { name: string }) {
  const locale = useLocale();
  const { target } = row;
  const status = describeProviderUsageRow(row, { now, isMacHost, remoteClient }, locale);
  const stale = unavailable || row.stale;
  return (
    <Collapsible
      className={cn("flex min-w-0 flex-col data-open:bg-surface-2", className)}
      data-provider={row.providerId}
      data-row={row.id}
      data-slot="provider-usage-row"
      data-stale={row.stale || undefined}
      data-status={target.status}
      onOpenChange={next => onOpenChange?.(next)}
      open={open}
    >
      <RowTrigger
        name={name}
        now={now}
        period={period}
        pinned={pinned}
        row={row}
        stale={stale}
        status={status}
      />
      <CollapsibleContent>
        <ProviderUsageRowDetail
          accountTest={accountTest}
          message={status?.note ?? null}
          name={name}
          now={now}
          onRefresh={onAction ? () => onAction(row.providerId, "refresh") : undefined}
          onTogglePin={onTogglePin}
          pinned={pinned}
          refreshing={pending || target.refreshing}
          row={row}
          stale={stale}
        />
      </CollapsibleContent>
    </Collapsible>
  );
}

/**
 * One sign-in: mark, name and plan on the left; what is left, when it resets and the bar on the
 * right. Opening it shows every limit, the facts and the actions in place. A sign-in that has no
 * numbers shows its reason instead, and does not open.
 */
export function ProviderUsageRow(props: ProviderUsageRowProps) {
  const { row } = props;
  const name = props.name ?? row.login ?? signInName(row);
  if (row.readable) return <MeasuredRow {...props} name={name} />;
  return (
    <ProviderUsageBlockedRow
      className={props.className}
      isMacHost={props.isMacHost}
      name={name}
      now={props.now}
      onAction={props.onAction}
      pending={props.pending}
      pinned={props.pinned}
      remoteClient={props.remoteClient}
      row={row}
    />
  );
}
