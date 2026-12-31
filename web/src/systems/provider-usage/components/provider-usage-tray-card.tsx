import * as m from "@compozy/i18n/messages/web_core";
import { useLocale } from "@compozy/i18n/react";
import { Unplug } from "@compozy/ui/icons";

import { cn, Icon, KindIcon, providerKindIconRegistry, Spinner } from "@compozy/ui";

import { useUsageClock } from "../hooks/use-usage-clock";
import { formatReadAt } from "../lib/format";
import { formatRemaining, limitInk, limitName } from "../lib/limits";
import { isProxySilent } from "../lib/proxy-state";
import type { ProviderUsageTrayReading } from "../lib/tray";
import {
  partitionProviderUsageRows,
  rowMoney,
  signInName,
  type ProviderUsageRowModel,
  type ProviderUsageViewModel,
} from "../lib/view-model";

import { ProviderUsageQuotaBar } from "./provider-usage-quota-bar";
import { ProviderUsageTrayPools } from "./provider-usage-tray-pools";
import { ProviderUsageTrayResetLine } from "./provider-usage-tray-reset-line";

function SignInLine({
  row,
  now,
  unavailable,
}: {
  row: ProviderUsageRowModel;
  now: number;
  unavailable: boolean;
}) {
  const locale = useLocale();
  const limit = row.tightest;
  const stale = unavailable || row.stale;
  return (
    <li className="col-span-full grid grid-cols-subgrid items-center">
      <KindIcon
        aria-hidden="true"
        className="size-4"
        kind={row.family}
        registry={providerKindIconRegistry}
        tone="default"
      />
      <span className="truncate text-fg">{signInName(row)}</span>
      {limit ? (
        <>
          <span className="truncate text-meta text-muted-foreground">
            {limitName(limit, locale)}
          </span>
          <ProviderUsageQuotaBar
            label={limitName(limit, locale)}
            remaining={limit.remaining}
            stale={stale}
          />
          <bdi className={cn("text-end font-medium", limitInk(limit.remaining, stale))} dir="ltr">
            {formatRemaining(limit.remaining, locale)}
          </bdi>
          <ProviderUsageTrayResetLine
            className="col-span-4 col-start-2"
            limit={limit}
            now={now}
            row={row}
          />
        </>
      ) : (
        <span className="col-span-3 text-end text-muted-foreground">
          {rowMoney(row, locale) ?? m.web_core_usage_no_reading({}, { locale })}
        </span>
      )}
    </li>
  );
}

/** What does not answer, or is checked now, and when the numbers under it were read. */
function StaleLine({
  text,
  readAt,
  checking = false,
}: {
  text: string;
  readAt: number | null;
  checking?: boolean;
}) {
  const locale = useLocale();
  const now = useUsageClock();
  return (
    <p className="flex items-center gap-2 border-b border-line px-3.5 py-2.5">
      {checking ? (
        <Spinner aria-hidden="true" className="size-3.5 shrink-0" />
      ) : (
        <Icon as={Unplug} className="size-3.5 shrink-0 text-warning" />
      )}
      <span className="min-w-0 flex-1 truncate text-fg">{text}</span>
      {readAt === null ? null : (
        <span className="text-meta text-muted-foreground">{formatReadAt(readAt, now, locale)}</span>
      )}
    </p>
  );
}

function SignInLines({
  viewModel,
  unavailable,
}: {
  viewModel: ProviderUsageViewModel;
  unavailable: boolean;
}) {
  const locale = useLocale();
  const now = useUsageClock();
  const { measured } = partitionProviderUsageRows(viewModel.rows);
  if (measured.length === 0) {
    return <p className="px-3.5 py-2.5">{m.web_core_usage_no_reading({}, { locale })}</p>;
  }
  return (
    <div className="flex flex-col gap-2.5 px-3.5 py-3">
      <p className="text-meta text-muted-foreground">
        {m.web_core_usage_lowest_limit_of_each_provider({}, { locale })}
      </p>
      <ul className="grid grid-cols-[auto_minmax(0,1fr)_auto_4rem_auto] gap-x-2.5 gap-y-2.5">
        {measured.map(row => (
          <SignInLine key={row.id} now={now} row={row} unavailable={unavailable} />
        ))}
      </ul>
    </div>
  );
}

export interface ProviderUsageTrayCardProps {
  viewModel: ProviderUsageViewModel | null;
  /** The sign-in the item shows; with a proxy, the pinned one, explained above the accounts. */
  reading: ProviderUsageTrayReading | null;
  /** What that sign-in is called. */
  name: string;
  unavailable: boolean;
}

/**
 * What the menu bar item says on hover: for each sign-in, the limit that ends first or, with a
 * proxy, how many accounts of each provider can work now.
 */
export function ProviderUsageTrayCard({
  viewModel,
  reading,
  name,
  unavailable,
}: ProviderUsageTrayCardProps) {
  const locale = useLocale();
  if (!viewModel) {
    return <p className="px-3.5 py-2.5">{m.web_core_usage_reading({}, { locale })}</p>;
  }
  const { proxy, readAt } = viewModel;
  const checking = proxy?.state === "checking";
  return (
    <div
      className="flex w-80 max-w-full flex-col tabular-nums"
      data-slot="provider-usage-tray-card"
    >
      {unavailable ? (
        <StaleLine readAt={readAt} text={m.web_core_daemon_unavailable({}, { locale })} />
      ) : null}
      {proxy && isProxySilent(proxy) && !unavailable ? (
        <StaleLine
          checking={checking}
          readAt={proxy.readAt}
          text={
            checking
              ? m.web_core_usage_proxy_checking({}, { locale })
              : m.web_core_usage_proxy_does_not_answer({}, { locale })
          }
        />
      ) : null}
      {proxy ? (
        <ProviderUsageTrayPools
          name={name}
          pinned={reading}
          proxy={proxy}
          unavailable={unavailable}
        />
      ) : (
        <SignInLines unavailable={unavailable} viewModel={viewModel} />
      )}
    </div>
  );
}
