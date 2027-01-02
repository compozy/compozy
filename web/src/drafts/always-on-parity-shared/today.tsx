/** The block "Today": the day card, when it was checked, and how many notices the day used. */
import { TriangleAlert } from "@compozy/ui/icons";

import { Button, Eyebrow, HelpTip, Pill } from "@compozy/ui";

import { COMPANION_COPY } from "./companion-copy";
import type { DayCardData } from "./day";
import { DayGroups } from "./day-list";
import { useDraftCopy } from "./hooks/use-draft-copy";

const NOTICE_LIMIT = 6;

export function TodaySection({
  day,
  incomplete = false,
  notices = 4,
}: {
  day?: DayCardData;
  incomplete?: boolean;
  notices?: number;
}) {
  const t = useDraftCopy(COMPANION_COPY);
  const fresh = day?.groups.reduce((total, group) => total + group.fresh.length, 0) ?? 0;
  const full = notices >= NOTICE_LIMIT;
  return (
    <section aria-label={t.today} className="flex flex-col gap-3 p-4" id="today">
      <div className="flex items-center justify-between gap-2">
        <Eyebrow className="text-fg">{t.today}</Eyebrow>
        {fresh > 0 ? (
          <Pill size="xs" tone="brand">
            {t.newCount(fresh)}
          </Pill>
        ) : null}
      </div>
      {day ? (
        <>
          {incomplete ? (
            <p className="flex gap-2 text-small-body text-pretty text-fg-2">
              <TriangleAlert aria-hidden="true" className="mt-0.5 size-3.5 shrink-0 text-warning" />
              {t.incompleteDay}
            </p>
          ) : null}
          <DayGroups className="text-small-body" groups={day.groups} />
          <div className="flex flex-col gap-1.5 border-t border-line-soft pt-3 text-meta text-muted-foreground">
            <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 tabular-nums">
              <span>{t.checkedAt("15:30")}</span>
              <span className="flex items-center gap-1">
                <span className={full ? "font-medium text-fg" : undefined}>
                  {t.notices(notices, NOTICE_LIMIT)}
                </span>
                <HelpTip label={t.noticesAbout}>{t.noticesHelp}</HelpTip>
              </span>
            </div>
            {full ? (
              <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
                <span className="min-w-0 text-pretty">{t.noticesFull}</span>
                <Button className="px-0" size="xs" type="button" variant="link">
                  {t.noticesChange}
                </Button>
              </div>
            ) : null}
          </div>
        </>
      ) : (
        <p className="text-small-body text-pretty text-muted-foreground">{t.emptyDay}</p>
      )}
    </section>
  );
}
