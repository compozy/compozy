/**
 * Reset windows (S4): every limit as a bar on one time axis. A solid bar is the window in use,
 * dashed bars are the next ones, and the line is now.
 */
import { ChevronLeft, ChevronRight } from "@compozy/ui/icons";
import type { CSSProperties } from "react";

import { Button, Icon, KindIcon, cn } from "@compozy/ui";

import { NOW } from "./fixtures";
import { formatClock, formatDay, formatMoment } from "./format";
import type { UsageAccountsModel } from "./hooks/use-usage-accounts";
import {
  limitTone,
  type AccountLimit,
  type LimitTone,
  type UsageAccount,
  type UsagePeriod,
} from "./model";
import { limitInk, limitText } from "./tone";

const HOUR = 3_600_000;
const DAY = 24 * HOUR;

interface Axis {
  start: number;
  end: number;
  period: number;
  ticks: readonly number[];
}

function startOfDay(at: number): number {
  return new Date(at).setHours(0, 0, 0, 0);
}

/** Two periods, with now near the start of the first page. */
function buildAxis(period: UsagePeriod, page: number): Axis {
  if (period === "week") {
    const start = startOfDay(NOW - DAY) + page * 7 * DAY;
    const ticks = [0, 4, 8, 12].map(days => start + days * DAY);
    return { start, end: start + 14 * DAY, period: 7 * DAY, ticks };
  }
  const start = Math.floor((NOW - HOUR) / HOUR) * HOUR + page * 5 * HOUR;
  const ticks = [0, 2, 4, 6, 8, 10].map(hours => start + hours * HOUR);
  return { start, end: start + 10 * HOUR, period: 5 * HOUR, ticks };
}

const share = (axis: Axis, at: number) => ((at - axis.start) / (axis.end - axis.start)) * 100;

type WindowKind = "past" | "current" | "next";

function windowsOf(axis: Axis, resetsAt: number) {
  const first = Math.floor((axis.start - resetsAt) / axis.period);
  return Array.from({ length: 5 }, (_, index) => {
    const end = resetsAt + (first + index + 1) * axis.period;
    const start = end - axis.period;
    const kind: WindowKind = end <= NOW ? "past" : start <= NOW ? "current" : "next";
    return { start: Math.max(start, axis.start), end: Math.min(end, axis.end), kind };
  }).filter(window => window.end > window.start);
}

const CURRENT_FILL: Record<LimitTone, string> = {
  success: "bg-success/60",
  warning: "bg-warning/60",
  destructive: "bg-destructive/60",
};

function WindowTrack({ limit, axis, stale }: { limit: AccountLimit; axis: Axis; stale: boolean }) {
  // Without a reset time there is no window to draw; the words above say so.
  if (limit.resetsAt === null) return null;
  const now = share(axis, NOW);
  return (
    <span aria-hidden="true" className="relative h-3.5">
      {windowsOf(axis, limit.resetsAt).map(window => {
        const left = share(axis, window.start);
        const style: CSSProperties = {
          left: `${left}%`,
          width: `calc(${share(axis, window.end) - left}% - 1px)`,
        };
        return (
          <span
            className={cn(
              "absolute inset-y-0 rounded-pill",
              window.kind === "current" &&
                (limit.remaining === null
                  ? "bg-indicator/50"
                  : CURRENT_FILL[limitTone(limit.remaining)]),
              window.kind === "next" && "border border-dashed border-indicator/70",
              window.kind === "past" && "bg-selected",
              stale && "opacity-50"
            )}
            data-window={window.kind}
            key={window.start}
            style={style}
          />
        );
      })}
      {now >= 0 && now <= 100 ? (
        <span
          className="absolute -inset-y-0.5 w-0.5 rounded-pill bg-fg-strong"
          style={{ left: `${now}%` }}
        />
      ) : null}
    </span>
  );
}

const NO_WINDOW: Record<UsagePeriod, string> = {
  week: "No weekly window",
  session: "No 5-hour window",
};

function AccountWindows({
  account,
  label,
  period,
  axis,
  stale,
  onOpen,
}: {
  account: UsageAccount;
  label: string;
  period: UsagePeriod;
  axis: Axis;
  stale: boolean;
  onOpen: () => void;
}) {
  const limits = account.limits.filter(limit => limit.period === period);
  return (
    <li className="flex flex-col gap-2.5 px-4 py-3">
      <span className="flex min-w-0 items-center gap-2">
        <KindIcon aria-hidden="true" kind={account.provider} tone="default" />
        <button
          className="min-w-0 truncate rounded-xs text-body font-medium text-fg hover:underline focus-visible:shadow-focus-ring focus-visible:outline-none"
          onClick={onOpen}
          type="button"
        >
          {label}
        </button>
        {limits.length === 0 ? (
          <span className="ms-auto shrink-0 text-meta text-muted-foreground">
            {account.limits.length === 0 ? "No reading" : NO_WINDOW[period]}
          </span>
        ) : null}
      </span>
      {limits.map(limit => (
        <span className="flex flex-col gap-1" key={limit.id}>
          <span className="flex items-baseline gap-2 text-meta tabular-nums">
            <span className="text-fg-2">{limit.label}</span>
            <span className={cn("font-medium", limitInk(limit.remaining, stale))}>
              {limitText(limit)}
            </span>
            <span className="ms-auto text-muted-foreground">
              {limit.resetsAt === null
                ? (limit.resetText ?? "No reset time")
                : formatMoment(limit.resetsAt)}
            </span>
          </span>
          <WindowTrack axis={axis} limit={limit} stale={stale} />
        </span>
      ))}
    </li>
  );
}

function AxisHead({ model, axis }: { model: UsageAccountsModel; axis: Axis }) {
  const { page, setPage, period } = model;
  const unit = period === "week" ? "week" : "5 hours";
  return (
    <div className="flex shrink-0 flex-col gap-2.5 border-b border-line px-4 pt-1 pb-2">
      <div className="flex items-center gap-1">
        <Button
          aria-label={`Previous ${unit}`}
          disabled={page === 0}
          onClick={() => setPage(page - 1)}
          size="icon-sm"
          variant="quiet"
        >
          <Icon as={ChevronLeft} />
        </Button>
        <Button
          disabled={page === 0}
          onClick={() => setPage(0)}
          size="sm"
          variant={page === 0 ? "ghost" : "secondary"}
        >
          {period === "week" ? "Today" : "Now"}
        </Button>
        <Button
          aria-label={`Next ${unit}`}
          onClick={() => setPage(page + 1)}
          size="icon-sm"
          variant="quiet"
        >
          <Icon as={ChevronRight} />
        </Button>
        <span aria-hidden="true" className="ms-auto flex items-center gap-3 text-meta text-fg-2">
          <span className="flex items-center gap-1.5">
            <span className="h-2 w-3.5 rounded-pill bg-indicator" />
            Current
          </span>
          <span className="flex items-center gap-1.5">
            <span className="h-2 w-3.5 rounded-pill border border-dashed border-indicator" />
            Next
          </span>
          {page === 0 ? (
            <span className="flex items-center gap-1.5">
              <span className="h-3 w-0.5 rounded-pill bg-fg-strong" />
              Now
            </span>
          ) : null}
        </span>
      </div>
      <div
        aria-hidden="true"
        className="relative h-4.5 text-meta text-muted-foreground tabular-nums"
      >
        {axis.ticks.map((tick, index) => (
          <span
            className={cn(
              "absolute whitespace-nowrap",
              tick === axis.end && "-translate-x-full",
              index > 0 && tick !== axis.end && "-translate-x-1/2"
            )}
            key={tick}
            style={{ left: `${share(axis, tick)}%` }}
          >
            {period === "week" ? formatDay(tick) : formatClock(tick)}
          </span>
        ))}
      </div>
    </div>
  );
}

export function ResetWindows({ model }: { model: UsageAccountsModel }) {
  const axis = buildAxis(model.period, model.page);
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <AxisHead axis={axis} model={model} />
      <ul
        aria-label="Reset windows"
        className="min-h-0 flex-1 divide-y divide-line overflow-y-auto [scrollbar-width:thin]"
      >
        {model.shown.flatMap(pool =>
          pool.accounts.map(account => (
            <AccountWindows
              account={account}
              axis={axis}
              key={account.id}
              label={model.labels[account.id]!}
              onOpen={() => model.openAccount(account.id)}
              period={model.period}
              stale={model.proxy === "offline" || account.state === "failed"}
            />
          ))
        )}
      </ul>
    </div>
  );
}
