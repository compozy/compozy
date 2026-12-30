import * as m from "@compozy/i18n/messages/web_core";
import { useLocale } from "@compozy/i18n/react";
import { Unplug } from "@compozy/ui/icons";

import { cn, Icon, KindIcon, providerKindIconRegistry } from "@compozy/ui";

import { formatClock } from "../lib/format";
import { formatRemaining, limitInk, limitName } from "../lib/limits";
import {
  partitionProviderUsageRows,
  rowMoney,
  signInName,
  type ProviderUsageRowModel,
  type ProviderUsageViewModel,
} from "../lib/view-model";

import { ProviderUsageQuotaBar } from "./provider-usage-quota-bar";

function SignInLine({ row, unavailable }: { row: ProviderUsageRowModel; unavailable: boolean }) {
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
        </>
      ) : (
        <span className="col-span-3 text-end text-muted-foreground">
          {rowMoney(row, locale) ?? m.web_core_usage_no_reading({}, { locale })}
        </span>
      )}
    </li>
  );
}

export interface ProviderUsageTrayCardProps {
  viewModel: ProviderUsageViewModel | null;
  unavailable: boolean;
}

/** What the menu bar item says on hover: for each sign-in, the limit that ends first. */
export function ProviderUsageTrayCard({ viewModel, unavailable }: ProviderUsageTrayCardProps) {
  const locale = useLocale();
  if (!viewModel) {
    return <p className="px-3.5 py-2.5">{m.web_core_usage_reading({}, { locale })}</p>;
  }
  const { measured } = partitionProviderUsageRows(viewModel.rows);
  return (
    <div
      className="flex w-80 max-w-full flex-col tabular-nums"
      data-slot="provider-usage-tray-card"
    >
      {unavailable ? (
        <p className="flex items-center gap-2 border-b border-line px-3.5 py-2.5">
          <Icon as={Unplug} className="size-3.5 shrink-0 text-warning" />
          <span className="min-w-0 flex-1 truncate text-fg">
            {m.web_core_daemon_unavailable({}, { locale })}
          </span>
          {viewModel.readAt === null ? null : (
            <span className="text-meta text-muted-foreground">
              {m.web_core_usage_read_at(
                { time: formatClock(viewModel.readAt, locale) },
                { locale }
              )}
            </span>
          )}
        </p>
      ) : null}
      {measured.length === 0 ? (
        <p className="px-3.5 py-2.5">{m.web_core_usage_no_reading({}, { locale })}</p>
      ) : (
        <div className="flex flex-col gap-2.5 px-3.5 py-3">
          <p className="text-meta text-muted-foreground">
            {m.web_core_usage_lowest_limit_of_each_provider({}, { locale })}
          </p>
          <ul className="grid grid-cols-[auto_minmax(0,1fr)_auto_4rem_auto] gap-x-2.5 gap-y-2.5">
            {measured.map(row => (
              <SignInLine key={row.id} row={row} unavailable={unavailable} />
            ))}
          </ul>
        </div>
      )}
    </div>
  );
}
