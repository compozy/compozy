import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
import { useLocale } from "@compozy/i18n/react";
import { Gauge, TriangleAlert } from "@compozy/ui/icons";
import { useState } from "react";

import {
  cn,
  HoverCard,
  HoverCardContent,
  HoverCardTrigger,
  Icon,
  KindIcon,
  providerKindIconRegistry,
  Skeleton,
} from "@compozy/ui";

import type { ProviderProxyConnection } from "../hooks/use-provider-proxy";
import { useProviderUsagePreferences } from "../hooks/use-provider-usage-preferences";
import { useUsageClock } from "../hooks/use-usage-clock";
import { formatWait } from "../lib/format";
import { formatRemaining, formatRemainingLeft, limitName } from "../lib/limits";
import { isProxySilent, needsManagementKey } from "../lib/proxy-state";
import {
  selectTrayCount,
  selectTrayReading,
  trayRowName,
  warnsInTray,
  type ProviderUsageTrayCount,
  type ProviderUsageTrayReading,
} from "../lib/tray";
import {
  providerUsageRowNames,
  type ProviderUsageProxyModel,
  type ProviderUsageViewModel,
} from "../lib/view-model";

import { ProviderUsageTrayCard } from "./provider-usage-tray-card";

/** What the item shows: one sign-in with its name, else a count, else neither. */
interface TrayValue {
  reading: ProviderUsageTrayReading | null;
  /** What the sign-in is called; empty without one. */
  name: string;
  count: ProviderUsageTrayCount | null;
  /** The number on show is from an earlier read. */
  old: boolean;
  warn: boolean;
}

function readingWords({ reading, name }: TrayValue, locale: Locale): string[] {
  if (!reading) return [];
  const { row, limit } = reading;
  const left = formatRemainingLeft(limit.remaining, locale);
  const words = [name, `${limitName(limit, locale)} ${left}`];
  // An account is also old while its proxy is silent, and that is not a failed reading.
  const failed = row.account ? row.account.failed : row.stale;
  return failed ? [...words, m.web_core_usage_last_reading_failed({}, { locale })] : words;
}

/** The provider behind the warning mark: "Codex, None available · first returns in 41m". */
function emptyPoolWords({ pools }: ProviderUsageProxyModel, now: number, locale: Locale) {
  return pools.flatMap(({ available, name, returnsAt }) => {
    if (available > 0) return [];
    const wait = formatWait(returnsAt, now, locale);
    return [
      name,
      wait
        ? m.web_core_usage_none_available_until({ wait }, { locale })
        : m.web_core_usage_none_available({}, { locale }),
    ];
  });
}

/** The item with a proxy: whether it answers, then the pinned sign-in or the count. */
function proxyWords(
  proxy: ProviderUsageProxyModel,
  value: TrayValue,
  now: number,
  locale: Locale
): string[] {
  const { count } = value;
  const number = value.reading
    ? readingWords(value, locale)
    : count
      ? [
          m.web_core_usage_tray_accounts_available(
            {
              available: count.available.toLocaleString(locale),
              total: count.total.toLocaleString(locale),
            },
            { locale }
          ),
        ]
      : [];
  switch (proxy.state) {
    case "hidden":
      return [m.web_core_usage_tray_accounts_not_visible({}, { locale }), ...number];
    case "offline":
      return [m.web_core_usage_tray_proxy_offline({}, { locale }), ...number];
    case "checking":
      return [m.web_core_usage_tray_proxy_checking({}, { locale }), ...number];
    case "connected":
      return [...number, ...emptyPoolWords(proxy, now, locale)];
  }
}

function trayLabel(
  proxy: ProviderUsageProxyModel | null,
  value: TrayValue,
  state: { loading: boolean; unavailable: boolean; now: number },
  locale: Locale
): string {
  if (state.loading) return m.web_core_usage_tray_reading({}, { locale });
  const words = proxy ? proxyWords(proxy, value, state.now, locale) : readingWords(value, locale);
  return [
    m.web_core_usage({}, { locale }),
    ...(state.unavailable ? [m.web_core_daemon_unavailable({}, { locale })] : []),
    ...(words.length > 0 ? words : [m.web_core_usage_no_numbers({}, { locale })]),
  ].join(", ");
}

/** The mark, the number and the warning, closer together in a narrow bar. */
function TrayFace({
  value: { reading, count },
  loading,
  stale,
  warn,
}: {
  value: TrayValue;
  loading: boolean;
  stale: boolean;
  warn: boolean;
}) {
  const locale = useLocale();
  return (
    <>
      {reading ? (
        <KindIcon
          aria-hidden="true"
          className="@max-[26rem]/bar:size-3.5"
          kind={reading.row.family}
          registry={providerKindIconRegistry}
          tone="default"
        />
      ) : (
        <Icon aria-hidden="true" as={Gauge} className="size-4" />
      )}
      {loading ? <Skeleton className="h-3 w-7" /> : null}
      {reading || count ? (
        <bdi className={cn("text-fg-2", stale && "opacity-60")} dir="ltr">
          {reading
            ? formatRemaining(reading.limit.remaining, locale)
            : `${count?.available.toLocaleString(locale)}/${count?.total.toLocaleString(locale)}`}
        </bdi>
      ) : null}
      {warn ? (
        <TriangleAlert
          aria-hidden="true"
          className="size-3.5 text-warning @max-[26rem]/bar:size-3"
          data-slot="provider-usage-tray-warning"
        />
      ) : null}
    </>
  );
}

export interface ProviderUsageTrayItemProps extends Omit<
  React.ComponentProps<"button">,
  "children"
> {
  viewModel: ProviderUsageViewModel | null;
  /**
   * The first usage read has not answered. The item holds its slot unmeasured and stays transparent
   * for a beat (as a skeleton does), so an answer that comes quickly never flashes it.
   */
  loading?: boolean;
  daemonUnavailable?: boolean;
  /** The provider proxy itself, for what the hover card says while its accounts are hidden. */
  connection?: ProviderProxyConnection;
  /** The Usage popover is open, so the hover card stays away. */
  panelOpen: boolean;
}

/** What the item says of one read, for the sign-in the operator pinned. */
function trayValue(
  viewModel: ProviderUsageViewModel | null,
  { pinnedId, namesHidden }: { pinnedId: string | null; namesHidden: boolean }
): TrayValue {
  if (!viewModel) return { reading: null, name: "", count: null, old: false, warn: false };
  const reading = selectTrayReading(viewModel, pinnedId);
  const warn = warnsInTray(viewModel, reading);
  if (!reading) {
    const { proxy } = viewModel;
    const old = isProxySilent(proxy);
    return { reading, name: "", count: selectTrayCount(proxy), old, warn };
  }
  const names = providerUsageRowNames(viewModel.rows, namesHidden);
  const name = trayRowName(reading.row, names);
  return { reading, name, count: null, old: reading.row.stale, warn };
}

/**
 * The menu bar item: what is left of the pinned sign-in. Without a pin it is the limit that ends
 * first or, with a proxy, how many of its accounts can work now. A warning mark joins it when that
 * limit is almost at its end, a provider has no available account, or something does not answer. A
 * narrow bar keeps all three and tightens the space around them. The menu bar owns the footprint
 * through `className`; hand the item to a popover trigger's `render`.
 */
export function ProviderUsageTrayItem({
  viewModel,
  loading = false,
  daemonUnavailable = false,
  connection,
  panelOpen,
  className,
  ref,
  ...props
}: ProviderUsageTrayItemProps) {
  const locale = useLocale();
  const preferences = useProviderUsagePreferences(viewModel?.profileId ?? "");
  const now = useUsageClock();
  const [hover, setHover] = useState(false);
  const value = trayValue(viewModel, preferences);
  const stale = daemonUnavailable || value.old;
  return (
    <HoverCard onOpenChange={setHover} open={hover && !panelOpen}>
      <HoverCardTrigger
        onClick={() => setHover(false)}
        render={
          <button
            aria-haspopup="dialog"
            aria-label={trayLabel(
              viewModel?.proxy ?? null,
              value,
              { loading, unavailable: daemonUnavailable, now },
              locale
            )}
            className={cn(
              className,
              "flex w-auto items-center gap-1.5 px-2.5 text-small-body font-medium tabular-nums",
              "@max-[26rem]/bar:min-w-7.5 @max-[26rem]/bar:gap-0.5 @max-[26rem]/bar:px-0.5 @max-[23rem]/bar:w-auto",
              loading && "animate-skeleton-reveal"
            )}
            data-loading={loading || undefined}
            data-slot="provider-usage-tray-meter"
            data-stale={stale || undefined}
            ref={ref}
            type="button"
            {...props}
          >
            <TrayFace
              loading={loading}
              stale={stale}
              value={value}
              warn={daemonUnavailable || value.warn}
            />
          </button>
        }
      />
      <HoverCardContent align="end" className="w-auto max-w-80 p-0">
        <ProviderUsageTrayCard
          noKey={needsManagementKey(viewModel?.proxy ?? null, connection?.hasManagementKey)}
          name={value.name}
          reading={value.reading}
          unavailable={daemonUnavailable}
          viewModel={viewModel}
        />
      </HoverCardContent>
    </HoverCard>
  );
}
