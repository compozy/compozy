import { useLocale } from "@compozy/i18n/react";
import { cn, Progress } from "@compozy/ui";

import { formatRemainingLeft, limitTone } from "../lib/limits";

export interface ProviderUsageQuotaBarProps {
  /** Percent left; without a number there is no bar, because an empty one reads as "none left". */
  remaining: number | null;
  label: string;
  stale?: boolean;
  className?: string;
}

/** What is left of one limit. The track is a step above the popover, so an empty bar still shows. */
export function ProviderUsageQuotaBar({
  remaining,
  label,
  stale = false,
  className,
}: ProviderUsageQuotaBarProps) {
  const locale = useLocale();
  if (remaining === null) return null;
  return (
    <Progress
      aria-label={label}
      className={cn(
        "[&_[data-slot=progress-track]]:h-1.25 [&_[data-slot=progress-track]]:bg-line-strong",
        stale && "opacity-50",
        className
      )}
      getAriaValueText={() => formatRemainingLeft(remaining, locale)}
      tone={limitTone(remaining)}
      value={remaining}
    />
  );
}
