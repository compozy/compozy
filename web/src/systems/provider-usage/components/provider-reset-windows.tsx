import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
import { useLocale } from "@compozy/i18n/react";
import { ChevronLeft, ChevronRight } from "@compozy/ui/icons";

import { Button, cn, Icon, KindIcon, providerKindIconRegistry } from "@compozy/ui";

import type { ProviderUsagePanelModel } from "../hooks/use-provider-usage-panel-model";
import { formatClock, formatDay, formatResetMoment } from "../lib/format";
import {
  distinctLimitName,
  formatRemaining,
  limitInk,
  limitTone,
  type ProviderUsageLimit,
  type ProviderUsageLimitTone,
  type ProviderUsagePeriod,
} from "../lib/limits";
import {
  axisShare,
  buildResetAxis,
  resetWindowsOnAxis,
  type ProviderUsageResetAxis,
} from "../lib/reset-axis";
import type { ProviderUsageRowModel } from "../lib/view-model";

const CURRENT_FILL: Record<ProviderUsageLimitTone, string> = {
  success: "bg-success/60",
  warning: "bg-warning/60",
  destructive: "bg-destructive/60",
};

interface TrackProps {
  limit: ProviderUsageLimit;
  axis: ProviderUsageResetAxis;
  now: number;
  stale: boolean;
}

/** The windows of one limit. The words above each track say the same to a screen reader. */
function WindowTrack({ limit, axis, now, stale }: TrackProps) {
  // Without a reset time there is no window to draw.
  if (limit.resetsAt === null) return null;
  const line = axisShare(axis, now);
  return (
    <span aria-hidden="true" className="relative h-3.5" data-slot="provider-usage-window-track">
      {resetWindowsOnAxis(axis, limit, now).map(({ start, end, phase }) => {
        const from = axisShare(axis, start);
        return (
          <span
            className={cn(
              "absolute inset-y-0 rounded-pill",
              phase === "current" &&
                (limit.remaining === null
                  ? "bg-indicator/50"
                  : CURRENT_FILL[limitTone(limit.remaining)]),
              phase === "next" && "border border-dashed border-indicator/70",
              phase === "past" && "bg-selected",
              stale && "opacity-50"
            )}
            data-window={phase}
            key={start}
            style={{
              insetInlineStart: `${from}%`,
              // A window too short for the axis still shows.
              width: `max(2px, ${axisShare(axis, end) - from}% - 1px)`,
            }}
          />
        );
      })}
      {line >= 0 && line <= 100 ? (
        <span
          className="absolute -inset-y-0.5 w-0.5 rounded-pill bg-fg-strong"
          style={{ insetInlineStart: `${line}%` }}
        />
      ) : null}
    </span>
  );
}

function noWindowText(row: ProviderUsageRowModel, period: ProviderUsagePeriod, locale: Locale) {
  if (row.limits.length === 0) return m.web_core_usage_no_reading({}, { locale });
  return period === "week"
    ? m.web_core_usage_no_weekly_window({}, { locale })
    : m.web_core_usage_no_session_window({}, { locale });
}

function RowWindows({
  row,
  name,
  period,
  axis,
  now,
  stale,
  onOpen,
}: {
  row: ProviderUsageRowModel;
  name: string;
  period: ProviderUsagePeriod;
  axis: ProviderUsageResetAxis;
  now: number;
  stale: boolean;
  onOpen: () => void;
}) {
  const locale = useLocale();
  const limits = row.limits.filter(limit => limit.period === period);
  return (
    <li className="flex flex-col gap-2.5 px-4 py-3" data-provider={row.providerId}>
      <span className="flex min-w-0 items-center gap-2">
        <KindIcon
          aria-hidden="true"
          kind={row.family}
          registry={providerKindIconRegistry}
          tone="default"
        />
        <button
          className="min-w-0 truncate rounded-xs text-body font-medium text-fg hover:underline focus-visible:shadow-focus-ring focus-visible:outline-none"
          onClick={onOpen}
          type="button"
        >
          {name}
        </button>
        {limits.length === 0 ? (
          <span className="ms-auto shrink-0 text-meta text-muted-foreground">
            {noWindowText(row, period, locale)}
          </span>
        ) : null}
      </span>
      {limits.map(limit => (
        <span className="flex flex-col gap-1" key={limit.id}>
          <span className="flex items-baseline gap-2 text-meta tabular-nums">
            <span className="text-fg-2">{distinctLimitName(limit, limits, locale)}</span>
            <bdi className={cn("font-medium", limitInk(limit.remaining, stale))} dir="ltr">
              {formatRemaining(limit.remaining, locale)}
            </bdi>
            <span className="ms-auto text-end text-muted-foreground">
              {formatResetMoment(limit, now, locale)}
            </span>
          </span>
          <WindowTrack axis={axis} limit={limit} now={now} stale={stale} />
        </span>
      ))}
    </li>
  );
}

function AxisLegend({ page }: { page: number }) {
  const locale = useLocale();
  return (
    <span aria-hidden="true" className="ms-auto flex items-center gap-3 text-meta text-fg-2">
      <span className="flex items-center gap-1.5">
        <span className="h-2 w-3.5 rounded-pill bg-indicator" />
        {m.web_core_usage_current({}, { locale })}
      </span>
      <span className="flex items-center gap-1.5">
        <span className="h-2 w-3.5 rounded-pill border border-dashed border-indicator" />
        {m.web_core_usage_next({}, { locale })}
      </span>
      {page === 0 ? (
        <span className="flex items-center gap-1.5">
          <span className="h-3 w-0.5 rounded-pill bg-fg-strong" />
          {m.web_core_usage_now({}, { locale })}
        </span>
      ) : null}
    </span>
  );
}

function AxisHead({
  model,
  axis,
}: {
  model: ProviderUsagePanelModel;
  axis: ProviderUsageResetAxis;
}) {
  const locale = useLocale();
  const { page, setPage } = model;
  const week = model.period === "week";
  return (
    <div className="flex shrink-0 flex-col gap-2.5 border-b border-line px-4 pt-1 pb-2">
      <div className="flex items-center gap-1">
        <Button
          aria-label={
            week
              ? m.web_core_usage_previous_week({}, { locale })
              : m.web_core_usage_previous_session({}, { locale })
          }
          disabled={page === 0}
          onClick={() => setPage(page - 1)}
          size="icon-sm"
          variant="quiet"
        >
          <Icon as={ChevronLeft} className="rtl:rotate-180" />
        </Button>
        <Button
          disabled={page === 0}
          onClick={() => setPage(0)}
          size="sm"
          variant={page === 0 ? "ghost" : "secondary"}
        >
          {week ? m.web_core_usage_today({}, { locale }) : m.web_core_usage_now({}, { locale })}
        </Button>
        <Button
          aria-label={
            week
              ? m.web_core_usage_next_week({}, { locale })
              : m.web_core_usage_next_session({}, { locale })
          }
          onClick={() => setPage(page + 1)}
          size="icon-sm"
          variant="quiet"
        >
          <Icon as={ChevronRight} className="rtl:rotate-180" />
        </Button>
        <AxisLegend page={page} />
      </div>
      <div
        aria-hidden="true"
        className="relative h-4.5 text-meta text-muted-foreground tabular-nums"
      >
        {axis.ticks.map((tick, index) => (
          <span
            className={cn(
              "absolute whitespace-nowrap",
              tick === axis.end && "-translate-x-full rtl:translate-x-full",
              index > 0 && tick !== axis.end && "-translate-x-1/2 rtl:translate-x-1/2"
            )}
            key={tick}
            style={{ insetInlineStart: `${axisShare(axis, tick)}%` }}
          >
            {week ? formatDay(tick, locale) : formatClock(tick, locale)}
          </span>
        ))}
      </div>
    </div>
  );
}

export interface ProviderResetWindowsProps {
  model: ProviderUsagePanelModel;
  now: number;
  unavailable: boolean;
}

/**
 * When quota comes back: every limit of the period on one time axis. A solid bar is the window in
 * use, dashed bars are the next ones, and the line is now.
 */
export function ProviderResetWindows({ model, now, unavailable }: ProviderResetWindowsProps) {
  const locale = useLocale();
  const axis = buildResetAxis(model.period, model.page, now);
  const rows = model.shown.flatMap(group => group.rows);
  const reported = rows.some(row =>
    row.limits.some(limit => limit.period === model.period && limit.resetsAt !== null)
  );
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <AxisHead axis={axis} model={model} />
      {reported ? null : (
        <p className="px-4 pt-3 text-small-body text-muted-foreground">
          {m.web_core_usage_no_window_reported({}, { locale })}
        </p>
      )}
      <ul
        aria-label={m.web_core_usage_reset_windows({}, { locale })}
        className="min-h-0 flex-1 divide-y divide-line overflow-y-auto [scrollbar-width:thin]"
      >
        {rows.map(row => (
          <RowWindows
            axis={axis}
            key={row.id}
            name={model.names.get(row.id) ?? row.familyName}
            now={now}
            onOpen={() => model.revealRow(row.id)}
            period={model.period}
            row={row}
            stale={unavailable || row.stale}
          />
        ))}
      </ul>
    </div>
  );
}
