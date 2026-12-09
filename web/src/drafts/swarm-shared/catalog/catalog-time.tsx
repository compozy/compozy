/**
 * Time formatting helpers built around `@compozy/ui` `Time` for catalog blocks.
 * - `CatalogClockTime`: time-only ("16:19") with full `<Time mode="absolute">` on hover/focus.
 * - `CatalogRelativeTime`: relative age ("9 min ago") pinned to `RELEASE_NOW_MS`, with full
 *   `<Time mode="absolute">` on hover/focus.
 * - `catalogDayKey` / `catalogDayLabel`: calendar day dividers ("Today", "Yesterday", "Dec 8").
 */
import { Time, Tooltip, TooltipContent, TooltipTrigger, cn } from "@compozy/ui";

import { RELEASE_NOW_ISO, RELEASE_NOW_MS } from "./fixtures-release-shell";

const CLOCK_FORMATTER = new Intl.DateTimeFormat(undefined, {
  hour: "2-digit",
  minute: "2-digit",
  hour12: false,
});

const MONTH_DAY_FORMATTER = new Intl.DateTimeFormat("en-US", {
  month: "short",
  day: "numeric",
});

export function formatClockMs(ms: number): string {
  if (!Number.isFinite(ms)) return "";
  return CLOCK_FORMATTER.format(new Date(ms));
}

function formatClockOnly(iso: string): string {
  return formatClockMs(Date.parse(iso));
}

function formatPinnedRelative(iso: string): string {
  const diffSec = Math.max(0, Math.round((RELEASE_NOW_MS - Date.parse(iso)) / 1000));
  if (diffSec < 60) return "just now";
  const mins = Math.floor(diffSec / 60);
  if (mins < 60) return `${mins} min ago`;
  const hours = Math.floor(mins / 60);
  if (hours < 24) return hours === 1 ? "1 hr ago" : `${hours} hr ago`;
  const days = Math.floor(hours / 24);
  return days === 1 ? "1 day ago" : `${days} days ago`;
}

export function catalogDayKey(iso: string): string {
  const date = new Date(iso);
  if (!Number.isFinite(date.getTime())) return "";
  const y = date.getFullYear();
  const m = String(date.getMonth() + 1).padStart(2, "0");
  const d = String(date.getDate()).padStart(2, "0");
  return `${y}-${m}-${d}`;
}

export function catalogDayLabel(iso: string): string {
  const target = new Date(iso);
  const base = new Date(RELEASE_NOW_ISO);
  if (!Number.isFinite(target.getTime())) return "";
  const targetDay = new Date(target.getFullYear(), target.getMonth(), target.getDate()).getTime();
  const baseDay = new Date(base.getFullYear(), base.getMonth(), base.getDate()).getTime();
  const diffDays = Math.round((baseDay - targetDay) / 86_400_000);
  if (diffDays === 0) return "Today";
  if (diffDays === 1) return "Yesterday";
  return MONTH_DAY_FORMATTER.format(target);
}

export function CatalogClockTime({ iso, className }: { iso: string; className?: string }) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <time
            className={cn(
              "cursor-default rounded-xxs tabular-nums outline-none focus-visible:shadow-focus-ring",
              className
            )}
            data-slot="time"
            dateTime={iso}
            tabIndex={0}
          />
        }
      >
        {formatClockOnly(iso)}
      </TooltipTrigger>
      <TooltipContent>
        <Time iso={iso} mode="absolute" />
      </TooltipContent>
    </Tooltip>
  );
}

export function CatalogRelativeTime({ iso, className }: { iso: string; className?: string }) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <time
            className={cn(
              "cursor-default rounded-xxs tabular-nums outline-none focus-visible:shadow-focus-ring",
              className
            )}
            data-slot="time"
            dateTime={iso}
            tabIndex={0}
          />
        }
      >
        {formatPinnedRelative(iso)}
      </TooltipTrigger>
      <TooltipContent>
        <Time iso={iso} mode="absolute" />
      </TooltipContent>
    </Tooltip>
  );
}
