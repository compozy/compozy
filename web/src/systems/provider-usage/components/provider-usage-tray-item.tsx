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

import { useProviderUsagePreferences } from "../hooks/use-provider-usage-preferences";
import { formatRemaining, formatRemainingLeft, limitName, limitTone } from "../lib/limits";
import {
  selectTrayReading,
  signInName,
  type ProviderUsageTrayReading,
  type ProviderUsageViewModel,
} from "../lib/view-model";

import { ProviderUsageTrayCard } from "./provider-usage-tray-card";

function trayLabel(
  reading: ProviderUsageTrayReading | null,
  state: { loading: boolean; unavailable: boolean },
  locale: Locale
): string {
  if (state.loading) return m.web_core_usage_tray_reading({}, { locale });
  const parts = [m.web_core_usage({}, { locale })];
  if (state.unavailable) parts.push(m.web_core_daemon_unavailable({}, { locale }));
  if (reading) {
    const { row, limit } = reading;
    parts.push(
      signInName(row),
      `${limitName(limit, locale)} ${formatRemainingLeft(limit.remaining, locale)}`
    );
    if (row.stale) parts.push(m.web_core_usage_last_reading_failed({}, { locale }));
  } else {
    parts.push(m.web_core_usage_no_numbers({}, { locale }));
  }
  return parts.join(", ");
}

/** The mark, the percent and the warning. A narrow bar keeps the percent only. */
function TrayFace({
  reading,
  loading,
  stale,
  warn,
}: {
  reading: ProviderUsageTrayReading | null;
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
          className="@max-[26rem]/bar:hidden"
          kind={reading.row.family}
          registry={providerKindIconRegistry}
          tone="default"
        />
      ) : (
        <Icon aria-hidden="true" as={Gauge} className="size-4" />
      )}
      {loading ? <Skeleton className="h-3 w-7" /> : null}
      {reading ? (
        <bdi
          className={cn(
            "text-fg-2",
            stale && "opacity-60",
            warn && "@max-[26rem]/bar:text-warning"
          )}
          dir="ltr"
        >
          {formatRemaining(reading.limit.remaining, locale)}
        </bdi>
      ) : null}
      {warn ? (
        <TriangleAlert
          aria-hidden="true"
          className={cn("size-3.5 text-warning", reading && "@max-[26rem]/bar:hidden")}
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
  /** The Usage popover is open, so the hover card stays away. */
  panelOpen: boolean;
}

/**
 * The menu bar item: what is left of the pinned sign-in, else of the limit that ends first. A
 * warning mark joins it when that limit is almost at its end or CompozyOS does not answer. In a
 * narrow bar only the percent stays, in the warning ink, so the item takes no more room than an
 * icon button. The menu bar owns the footprint through `className`; hand the item to a popover
 * trigger's `render`.
 */
export function ProviderUsageTrayItem({
  viewModel,
  loading = false,
  daemonUnavailable = false,
  panelOpen,
  className,
  ref,
  ...props
}: ProviderUsageTrayItemProps) {
  const locale = useLocale();
  const { pinnedId } = useProviderUsagePreferences(viewModel?.profileId ?? "");
  const [hover, setHover] = useState(false);
  const reading = viewModel ? selectTrayReading(viewModel, pinnedId) : null;
  const ending = reading !== null && limitTone(reading.limit.remaining) === "destructive";
  const warn = ending || daemonUnavailable;
  const stale = daemonUnavailable || reading?.row.stale === true;
  return (
    <HoverCard onOpenChange={setHover} open={hover && !panelOpen}>
      <HoverCardTrigger
        onClick={() => setHover(false)}
        render={
          <button
            aria-haspopup="dialog"
            aria-label={trayLabel(reading, { loading, unavailable: daemonUnavailable }, locale)}
            className={cn(
              className,
              "flex w-auto items-center gap-1.5 px-2.5 text-small-body font-medium tabular-nums",
              "@max-[26rem]/bar:px-0.5 @max-[23rem]/bar:w-auto",
              loading && "animate-skeleton-reveal"
            )}
            data-loading={loading || undefined}
            data-slot="provider-usage-tray-meter"
            data-stale={stale || undefined}
            ref={ref}
            type="button"
            {...props}
          >
            <TrayFace loading={loading} reading={reading} stale={stale} warn={warn} />
          </button>
        }
      />
      <HoverCardContent align="end" className="w-auto max-w-80 p-0">
        <ProviderUsageTrayCard unavailable={daemonUnavailable} viewModel={viewModel} />
      </HoverCardContent>
    </HoverCard>
  );
}
