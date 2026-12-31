import * as m from "@compozy/i18n/messages/web_core";
import { useLocale } from "@compozy/i18n/react";

import { cn } from "@compozy/ui";

import { formatReadAt, formatResetLine, parseTime } from "../lib/format";
import type { KnownProviderUsageLimit } from "../lib/limits";
import { lastReadingFailed } from "../lib/tray";
import type { ProviderUsageRowModel } from "../lib/view-model";

/**
 * Under a limit of the menu bar card: when it resets and, after a failed reading, when the number
 * was read. The card says the time of a silent proxy or daemon once, above its lines.
 */
export function ProviderUsageTrayResetLine({
  row,
  limit,
  now,
  className,
}: {
  row: ProviderUsageRowModel;
  limit: KnownProviderUsageLimit;
  now: number;
  className?: string;
}) {
  const locale = useLocale();
  const failed = lastReadingFailed(row);
  const readAt = failed ? parseTime(row.target.measured_at) : null;
  return (
    <span className={cn("flex min-w-0 flex-col text-meta text-muted-foreground", className)}>
      <span>{formatResetLine(limit, now, locale)}</span>
      {failed ? (
        <span>
          {[
            m.web_core_usage_last_reading_failed({}, { locale }),
            readAt === null ? null : formatReadAt(readAt, now, locale),
          ]
            .filter(word => word !== null)
            .join(" · ")}
        </span>
      ) : null}
    </span>
  );
}
