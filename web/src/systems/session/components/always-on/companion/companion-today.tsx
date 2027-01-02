/** The block "Today" of the panel: the day card of the agent and when it was checked. */
import { daySections, freshCount } from "@compozy/client-core/always-on";
import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import { Button, DataSurface, Eyebrow, Skeleton, resolveDataSurfaceState } from "@compozy/ui";

import { daySectionWords, type CompanionToday } from "../../../lib/day-card";
import { reportClock } from "../../../lib/session-away";
import { DayCardSections, DayNewCount } from "../day-card-sections";

export function CompanionTodaySection({ today }: { today: CompanionToday }) {
  const locale = useLocale();
  const { card, loading, failed, onRetry } = today;
  const label = m.session_background_month_today({}, { locale });
  const sections = card ? daySections(card, daySectionWords(locale)) : [];
  const error = failed ? new Error(m.session_background_day_load_error({}, { locale })) : null;
  const state = resolveDataSurfaceState({
    isLoading: loading,
    error: card ? null : error,
    isEmpty: !card,
  });
  return (
    <section
      aria-label={label}
      className="flex min-w-0 flex-col gap-3 p-4"
      data-testid="companion-today"
    >
      <div className="flex items-center justify-between gap-2">
        <Eyebrow className="text-fg">{label}</Eyebrow>
        <DayNewCount count={freshCount(sections)} size="xs" />
      </div>
      {error ? (
        <div className="flex flex-wrap items-center gap-2 text-small-body" role="alert">
          {error.message}
          <Button onClick={onRetry} size="xs" type="button" variant="secondary">
            {m.session_background_try_again_2({}, { locale })}
          </Button>
        </div>
      ) : null}
      <DataSurface state={state}>
        <DataSurface.Loading>
          <Skeleton className="h-14 w-full" />
        </DataSurface.Loading>
        <p className="text-small-body text-pretty text-muted-foreground" data-surface-state="empty">
          {m.session_background_day_empty({}, { locale })}
        </p>
        <DataSurface.Content className="flex flex-col gap-3">
          <DayCardSections className="text-small-body" sections={sections} />
          {card ? (
            <p className="border-t border-line-soft pt-3 text-meta text-muted-foreground tabular-nums">
              {m.session_background_day_checked_at(
                { time: reportClock(card.checked_at) },
                { locale }
              )}
            </p>
          ) : null}
        </DataSurface.Content>
      </DataSurface>
    </section>
  );
}
