/**
 * Catalog time labels built around `@compozy/ui` `Time`.
 * - `CatalogClockTime`: time-only ("16:19") with full `<Time mode="absolute">` on hover/focus.
 * - `CatalogRelativeTime`: relative age ("9 min ago") pinned to `RELEASE_NOW_MS`, with full
 *   `<Time mode="absolute">` on hover/focus.
 */
import { Time, Tooltip, TooltipContent, TooltipTrigger, cn } from "@compozy/ui";

import { formatClockOnly, formatPinnedRelative } from "./catalog-time-format";

const TIME_TRIGGER_CLASS =
  "cursor-default rounded-xxs tabular-nums outline-none focus-visible:shadow-focus-ring";

interface CatalogTimeProps {
  iso: string;
  className?: string;
  /** Set false inside buttons so focus is not nested; the tooltip then opens on hover only. */
  focusable?: boolean;
}

function CatalogTimeTooltip({
  iso,
  text,
  className,
  focusable = true,
}: CatalogTimeProps & { text: string }) {
  return (
    <Tooltip>
      {focusable ? (
        <TooltipTrigger
          render={<button className={cn(TIME_TRIGGER_CLASS, className)} type="button" />}
        >
          <time data-slot="time" dateTime={iso}>
            {text}
          </time>
        </TooltipTrigger>
      ) : (
        <TooltipTrigger
          render={
            <time className={cn(TIME_TRIGGER_CLASS, className)} data-slot="time" dateTime={iso} />
          }
        >
          {text}
        </TooltipTrigger>
      )}
      <TooltipContent>
        <Time iso={iso} mode="absolute" />
      </TooltipContent>
    </Tooltip>
  );
}

export function CatalogClockTime({ iso, className, focusable }: CatalogTimeProps) {
  return (
    <CatalogTimeTooltip
      className={className}
      focusable={focusable}
      iso={iso}
      text={formatClockOnly(iso)}
    />
  );
}

export function CatalogRelativeTime({ iso, className, focusable }: CatalogTimeProps) {
  return (
    <CatalogTimeTooltip
      className={className}
      focusable={focusable}
      iso={iso}
      text={formatPinnedRelative(iso)}
    />
  );
}
