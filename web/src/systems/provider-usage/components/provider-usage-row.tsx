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

import { formatResetWait, formatResetsIn } from "../lib/format";
import {
  formatRemaining,
  formatRemainingLeft,
  limitForPeriod,
  limitInk,
  limitName,
  limitTone,
  type ProviderUsageLimit,
  type ProviderUsagePeriod,
} from "../lib/limits";
import {
  describeProviderUsageStatus,
  showsUsageData,
  type ProviderUsageRowAction,
} from "../lib/status";
import { rowMoney, signInName, type ProviderUsageRowModel } from "../lib/view-model";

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
  /** Controlled by a list that keeps one row open; a row alone keeps its own state. */
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  className?: string;
}

/** What is left, when it comes back and the bar; or money, for a sign-in without a percent. */
function RowMeter({
  limit,
  money,
  now,
  stale,
}: {
  limit: ProviderUsageLimit | null;
  money: string | null;
  now: number;
  stale: boolean;
}) {
  const locale = useLocale();
  if (!limit || (limit.remaining === null && money)) {
    return (
      <bdi
        className={cn(
          "shrink-0 text-end text-meta font-medium tabular-nums",
          stale || !money ? "text-muted-foreground" : "text-fg"
        )}
        dir="ltr"
      >
        {money ?? m.web_core_usage_no_reading({}, { locale })}
      </bdi>
    );
  }
  return (
    <span className="flex w-34 shrink-0 flex-col gap-1.5 @max-[26rem]/usage:w-24">
      <span className="flex items-baseline justify-between gap-2 text-meta tabular-nums">
        <bdi className={cn("font-medium", limitInk(limit.remaining, stale))} dir="ltr">
          {formatRemaining(limit.remaining, locale)}
        </bdi>
        <bdi className="text-end text-muted-foreground" dir="auto">
          {formatResetWait(limit.resetsAt, now, locale)}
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
  { tightest }: ProviderUsageRowModel,
  limit: ProviderUsageLimit | null,
  locale: Locale
): string | null {
  if (!tightest || !limit || limit.remaining === null || tightest.id === limit.id) return null;
  if (limitTone(tightest.remaining) === limitTone(limit.remaining)) return null;
  return m.web_core_usage_limit_at(
    { limit: limitName(tightest, locale), percent: formatRemaining(tightest.remaining, locale) },
    { locale }
  );
}

/** Inline spans join without spaces in the computed name, so the trigger names itself. */
function accessibleName(
  parts: {
    row: ProviderUsageRowModel;
    name: string;
    limit: ProviderUsageLimit | null;
    money: string | null;
    words: Array<string | null>;
    now: number;
  },
  locale: Locale
): string {
  const { row, name, limit, money, words, now } = parts;
  const reading =
    limit && (limit.remaining !== null || !money)
      ? `${limitName(limit, locale)} ${formatRemainingLeft(limit.remaining, locale)}`
      : (money ?? m.web_core_usage_no_reading({}, { locale }));
  return [
    name,
    name.startsWith(row.familyName) ? null : row.familyName,
    row.alias === name ? null : row.alias,
    row.plan,
    reading,
    limit ? formatResetsIn(limit.resetsAt, now, locale) : null,
    ...words,
  ]
    .filter(Boolean)
    .join(", ");
}

/**
 * One sign-in: mark, name and plan on the left; what is left, when it resets and the bar on the
 * right. Opening it shows every limit, the facts and the actions in place. A sign-in that has no
 * numbers shows its reason instead, and does not open.
 */
export function ProviderUsageRow({
  row,
  name = row.login ?? signInName(row),
  now,
  isMacHost,
  remoteClient,
  period = "week",
  unavailable = false,
  onAction,
  pending = false,
  pinned = false,
  onTogglePin,
  open,
  onOpenChange,
  className,
}: ProviderUsageRowProps) {
  const locale = useLocale();
  const { target } = row;
  if (!showsUsageData(target)) {
    return (
      <ProviderUsageBlockedRow
        className={className}
        isMacHost={isMacHost}
        name={name}
        now={now}
        onAction={onAction}
        pending={pending}
        remoteClient={remoteClient}
        row={row}
      />
    );
  }
  const status = describeProviderUsageStatus(target, { now, isMacHost, remoteClient }, locale);
  const limit = limitForPeriod(row.limits, period);
  const money = rowMoney(row, locale);
  const tighter = tighterWords(row, limit, locale);
  const otherPeriod = limit !== null && limit.remaining !== null && limit.period !== period;
  // A problem takes the line for itself.
  const caption = status
    ? status.text
    : [
        tighter,
        row.alias === name ? null : row.alias,
        row.plan,
        otherPeriod ? limitName(limit, locale) : null,
      ]
        .filter(Boolean)
        .join(" · ");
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
      <CollapsibleTrigger
        aria-label={accessibleName(
          {
            row,
            name,
            limit,
            money,
            now,
            words: [
              tighter,
              status?.text ?? null,
              pinned ? m.web_core_usage_pinned({}, { locale }) : null,
            ],
          },
          locale
        )}
        className={cn(
          "group/account flex w-full min-w-0 items-center gap-3 px-4 py-3 text-start transition-colors duration-fast",
          "hover:bg-surface-2 focus-visible:shadow-focus-inset focus-visible:outline-none"
        )}
      >
        <KindIcon
          aria-hidden="true"
          className="size-5.5"
          kind={row.family}
          registry={providerKindIconRegistry}
          tone="default"
        />
        <span className="flex min-w-0 flex-1 flex-col gap-0.5">
          <span className="flex min-w-0 items-center gap-1.5">
            <span className="truncate text-body font-medium text-fg">{name}</span>
            {pinned ? (
              <Icon
                aria-hidden="true"
                as={Pin}
                className="size-3 text-muted-foreground"
                data-slot="provider-usage-pin"
              />
            ) : null}
          </span>
          {caption ? (
            <span className="flex min-w-0 items-center gap-1 text-meta text-muted-foreground">
              {status?.warn ? (
                <TriangleAlert aria-hidden="true" className="size-3 shrink-0 text-warning" />
              ) : null}
              <span className={cn("truncate", status?.warn && "text-fg-2")}>{caption}</span>
            </span>
          ) : null}
        </span>
        <RowMeter limit={limit} money={money} now={now} stale={unavailable || row.stale} />
        <ChevronRight
          aria-hidden="true"
          className="size-3.5 shrink-0 text-subtle duration-base ease-out group-data-panel-open/account:rotate-90 app-motion-safe:transition-transform"
        />
      </CollapsibleTrigger>
      <CollapsibleContent>
        <ProviderUsageRowDetail
          message={status?.note ?? null}
          name={name}
          now={now}
          onRefresh={onAction ? () => onAction(row.providerId, "refresh") : undefined}
          onTogglePin={onTogglePin}
          pinned={pinned}
          refreshing={pending || target.refreshing}
          row={row}
          stale={unavailable || row.stale}
        />
      </CollapsibleContent>
    </Collapsible>
  );
}
