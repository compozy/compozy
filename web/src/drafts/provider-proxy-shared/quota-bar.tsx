import { Progress, cn } from "@compozy/ui";

import { limitTone } from "./model";

/** What is left of one limit. The track is a step above the popover, so an empty bar still shows. */
export function QuotaBar({
  remaining,
  label,
  stale = false,
  className,
}: {
  remaining: number | null;
  label: string;
  stale?: boolean;
  className?: string;
}) {
  // An empty bar would read as "nothing left".
  if (remaining === null) return null;
  return (
    <Progress
      aria-label={label}
      className={cn(
        "[&_[data-slot=progress-track]]:h-1.25 [&_[data-slot=progress-track]]:bg-line-strong",
        stale && "opacity-50",
        className
      )}
      getAriaValueText={() => `${remaining}% left`}
      tone={limitTone(remaining)}
      value={remaining}
    />
  );
}
