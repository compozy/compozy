/** The block "Today" of the panel: the day card of the agent and when it was checked. */
import { daySections, freshCount } from "@compozy/client-core/always-on";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  DataSurface,
  Eyebrow,
  HelpTip,
  Skeleton,
  resolveDataSurfaceState,
} from "@compozy/ui";

import { isSingular } from "@/lib/plural";

import { daySectionWords, type CompanionToday, type DayNotices } from "../../../lib/day-card";
import { reportClock } from "../../../lib/session-away";
import { SeenNotice } from "../../seen-notice";
import { DayCardSections, DayNewCount } from "../day-card-sections";

function noticeCount({ used, limit }: DayNotices, locale: Locale): string {
  if (limit > 0) {
    return isSingular(limit, locale)
      ? m.session_background_day_notices_one({ used, limit }, { locale })
      : m.session_background_day_notices_other({ used, limit }, { locale });
  }
  return isSingular(used, locale)
    ? m.session_background_day_notices_open_one({ used }, { locale })
    : m.session_background_day_notices_open_other({ used }, { locale });
}

function TodayFooter({ checkedAt, notices }: { checkedAt?: string; notices?: DayNotices }) {
  const locale = useLocale();
  if (!checkedAt && !notices) return null;
  const full = notices !== undefined && notices.limit > 0 && notices.used >= notices.limit;
  return (
    <div className="flex flex-col gap-1.5 border-t border-line-soft pt-3 text-meta text-muted-foreground">
      <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 tabular-nums">
        {checkedAt ? (
          <span>
            {m.session_background_day_checked_at({ time: reportClock(checkedAt) }, { locale })}
          </span>
        ) : null}
        {notices ? (
          <span className="flex items-center gap-1">
            <span className={full ? "font-medium text-fg" : undefined}>
              {noticeCount(notices, locale)}
            </span>
            <HelpTip label={m.session_background_day_notices_about({}, { locale })}>
              {m.session_background_day_notices_help({}, { locale })}
            </HelpTip>
          </span>
        ) : null}
      </div>
      {full ? (
        <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
          <span className="min-w-0 text-pretty">
            {m.session_background_day_notices_full({}, { locale })}
          </span>
          {notices.onChangeLimit ? (
            <Button
              className="px-0"
              onClick={notices.onChangeLimit}
              size="xs"
              type="button"
              variant="link"
            >
              {m.session_background_day_notices_change({}, { locale })}
            </Button>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}

export function CompanionTodaySection({ today }: { today: CompanionToday }) {
  const locale = useLocale();
  const { card, loading, failed, onRetry, notices, alert } = today;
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
        <DataSurface.Content>
          <SeenNotice notice={alert}>
            <DayCardSections className="text-small-body" sections={sections} />
          </SeenNotice>
        </DataSurface.Content>
      </DataSurface>
      {loading ? null : <TodayFooter checkedAt={card?.checked_at} notices={notices} />}
    </section>
  );
}
