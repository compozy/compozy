import { useLocale } from "@compozy/i18n/react";
import { cn, localeFormatter } from "@compozy/ui";

const clock = localeFormatter(Intl.DateTimeFormat, {
  hour: "2-digit",
  minute: "2-digit",
  hour12: false,
});

/**
 * A panel timestamp shows the time only (`16:19`), with the full date on hover. An item that
 * waits for the operator shows relative time with `Time` instead.
 */
export function PanelClockTime({ iso, className }: { iso: string; className?: string }) {
  const locale = useLocale();
  const at = Date.parse(iso);
  if (!Number.isFinite(at)) return null;
  return (
    <time
      className={cn("tabular-nums", className)}
      data-slot="panel-clock-time"
      dateTime={iso}
      title={new Date(at).toLocaleString(locale)}
    >
      {clock(locale).format(at)}
    </time>
  );
}
