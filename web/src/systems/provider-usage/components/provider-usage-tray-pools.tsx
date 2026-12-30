import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
import { useLocale } from "@compozy/i18n/react";

import { cn, KindIcon, providerKindIconRegistry } from "@compozy/ui";

import { useUsageClock } from "../hooks/use-usage-clock";
import { formatReturn } from "../lib/account-status";
import { formatWait } from "../lib/format";
import { formatRemaining, limitInk, limitName } from "../lib/limits";
import { isProxySilent } from "../lib/proxy-state";
import {
  selectTrayCount,
  type ProviderUsageTrayCount,
  type ProviderUsageTrayReading,
} from "../lib/tray";
import type { ProviderUsagePoolCount, ProviderUsageProxyModel } from "../lib/view-model";

import { ProviderUsageQuotaBar } from "./provider-usage-quota-bar";

/** With more accounts than this the marks are too thin to count, and one bar shows the share. */
const MAX_MARKS = 12;

/** One mark for each account; a filled mark can work now. The words beside it say the count. */
function AccountMarks({ pool, stale }: { pool: ProviderUsagePoolCount; stale: boolean }) {
  const { available, total } = pool;
  if (total > MAX_MARKS) {
    return (
      <span aria-hidden="true" className="h-1.25 overflow-hidden rounded-pill bg-line-strong">
        <span
          className={cn("block h-full bg-success", stale && "opacity-50")}
          style={{ width: `${(available / total) * 100}%` }}
        />
      </span>
    );
  }
  return (
    <span aria-hidden="true" className="flex gap-0.75">
      {Array.from({ length: total }, (_, index) => index).map(mark => (
        <span
          className={cn(
            "h-1.25 flex-1 rounded-pill",
            mark < available ? "bg-success" : "bg-line-strong",
            stale && "opacity-50"
          )}
          data-slot="provider-usage-account-mark"
          key={mark}
        />
      ))}
    </span>
  );
}

function PoolLine({
  pool,
  now,
  stale,
}: {
  pool: ProviderUsagePoolCount;
  now: number;
  stale: boolean;
}) {
  const locale = useLocale();
  const empty = pool.available === 0;
  return (
    <li className="col-span-full grid grid-cols-subgrid items-center">
      <KindIcon
        aria-hidden="true"
        className="size-4"
        kind={pool.family}
        registry={providerKindIconRegistry}
        tone="default"
      />
      <span className="truncate text-fg">{pool.name}</span>
      <AccountMarks pool={pool} stale={stale} />
      <span
        className={cn(
          "text-end whitespace-nowrap",
          empty && !stale ? "text-warning" : "text-muted-foreground"
        )}
      >
        {empty && pool.returnsAt !== null
          ? formatReturn(pool.returnsAt, now, locale)
          : countText(pool, locale)}
      </span>
    </li>
  );
}

function countText({ available, total }: ProviderUsageTrayCount, locale: Locale): string {
  return m.web_core_usage_count_of_total(
    { available: available.toLocaleString(locale), total: total.toLocaleString(locale) },
    { locale }
  );
}

function PinnedSignIn({
  pinned: { row, limit },
  name,
  now,
  unavailable,
}: {
  pinned: ProviderUsageTrayReading;
  name: string;
  now: number;
  unavailable: boolean;
}) {
  const locale = useLocale();
  const stale = unavailable || row.stale;
  const wait = formatWait(limit.resetsAt, now, locale);
  return (
    <div className="flex flex-col gap-2 border-b border-line px-3.5 py-3 last:border-b-0">
      <span className="flex items-baseline justify-between gap-3">
        <span className="truncate font-medium text-fg-strong">{name}</span>
        <bdi className={cn("font-medium", limitInk(limit.remaining, stale))} dir="ltr">
          {formatRemaining(limit.remaining, locale)}
        </bdi>
      </span>
      <ProviderUsageQuotaBar
        label={limitName(limit, locale)}
        remaining={limit.remaining}
        stale={stale}
      />
      <span className="flex justify-between gap-3 text-meta text-muted-foreground">
        <span>{limitName(limit, locale)}</span>
        <span>{resetWords(limit.resetsAt, wait, locale)}</span>
      </span>
    </div>
  );
}

function resetWords(resetsAt: number | null, wait: string | null, locale: Locale): string {
  if (resetsAt === null) return m.web_core_usage_no_reset_time({}, { locale });
  return wait
    ? m.web_core_usage_resets_in({ wait }, { locale })
    : m.web_core_resetting({}, { locale });
}

export interface ProviderUsageTrayPoolsProps {
  proxy: ProviderUsageProxyModel;
  pinned: ProviderUsageTrayReading | null;
  /** What the pinned sign-in is called. */
  name: string;
  /** The management key is the one thing that is missing. */
  noKey: boolean;
  unavailable: boolean;
}

/** The pinned sign-in, then every provider of the proxy with its accounts. */
export function ProviderUsageTrayPools({
  proxy,
  pinned,
  name,
  noKey,
  unavailable,
}: ProviderUsageTrayPoolsProps) {
  const locale = useLocale();
  const now = useUsageClock();
  const { pools, state } = proxy;
  const stale = unavailable || isProxySilent(proxy);
  const count = selectTrayCount(proxy);
  return (
    <>
      {pinned ? (
        <PinnedSignIn name={name} now={now} pinned={pinned} unavailable={unavailable} />
      ) : null}
      {state === "hidden" ? (
        <p className="px-3.5 py-2.5">
          {noKey
            ? m.web_core_usage_proxy_add_key_to_see({}, { locale })
            : m.web_core_usage_proxy_accounts_not_visible({}, { locale })}
        </p>
      ) : null}
      {count ? (
        <div className="flex flex-col gap-2.5 px-3.5 py-3">
          <p className="flex items-baseline justify-between gap-3 text-meta text-muted-foreground">
            <span>{m.web_core_usage_accounts_available({}, { locale })}</span>
            <span>{countText(count, locale)}</span>
          </p>
          <ul className="grid grid-cols-[auto_minmax(0,1fr)_5rem_auto] gap-x-2.5 gap-y-2.5">
            {pools.map(pool => (
              <PoolLine key={pool.family} now={now} pool={pool} stale={stale} />
            ))}
          </ul>
        </div>
      ) : null}
    </>
  );
}
