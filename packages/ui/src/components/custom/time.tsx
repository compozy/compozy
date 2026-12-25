"use client";

import { useLocale } from "@compozy/i18n/react";

import * as React from "react";

import { formatCompactRelativeTime, formatRelativeTime } from "../../lib/format-time";
import { cn } from "../../lib/utils";
import { useAbsoluteTime } from "./hooks/use-absolute-time";
import { useRelativeTick } from "./hooks/use-relative-tick";

export type TimeMode = "relative" | "compact" | "absolute";

export interface TimeProps extends Omit<React.ComponentProps<"time">, "title" | "children"> {
  /** ISO 8601 timestamp. */
  iso: string;
  /**
   * `relative` (default) renders `"5m ago"`; `compact` renders `"5m"` for dense
   * rows; `absolute` renders a locale timestamp.
   */
  mode?: TimeMode;
  /**
   * Tick interval in milliseconds for the relative text, which is the primary text in
   * `relative`/`compact` mode and the tooltip in `absolute` mode. Defaults to 30 s.
   */
  refreshMs?: number;
}

function Time({ iso, mode = "relative", refreshMs, className, ...props }: TimeProps) {
  // Every mode ticks: absolute mode still shows the relative time as its tooltip.
  const locale = useLocale();
  const now = useRelativeTick(iso, refreshMs);

  const relative = formatRelativeTime(iso, now, locale);
  const absolute = useAbsoluteTime(iso, locale);
  const primary =
    mode === "absolute"
      ? absolute
      : mode === "compact"
        ? formatCompactRelativeTime(iso, now, locale)
        : relative;
  const title = mode === "absolute" ? relative : absolute;

  return (
    <time
      data-slot="time"
      data-mode={mode}
      dateTime={iso}
      title={title}
      className={cn("tabular-nums", className)}
      {...props}
    >
      {primary}
    </time>
  );
}

export { Time };
