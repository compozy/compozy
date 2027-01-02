/** The day in the conversation: one card that keeps the present items, and one line for a later run. */
import { daySections, dayTitle, freshCount } from "@compozy/client-core/always-on";
import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import { AgentAvatar, Button, Marker } from "@compozy/ui";
import { CalendarClock, TriangleAlert } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import type { AgentDayCard } from "@/systems/agent/companion-view";
import { profileSpriteUrl } from "@/systems/profiles/lib/profile-identity";

import { daySectionWords } from "../../../lib/day-card";
import { reportClock } from "../../../lib/session-away";
import type { DayRunResult } from "../../../lib/session-day-reports";
import type { ReportAgent } from "../../../lib/session-report-identity";
import { DayCardSections, DayNewCount } from "../day-card-sections";

export function DayCard({
  agent,
  card,
  history,
}: {
  agent: ReportAgent;
  card: AgentDayCard;
  /** The runs behind the card. */
  history?: ReactNode;
}) {
  const locale = useLocale();
  const title = dayTitle(card.day, locale);
  const sections = daySections(card, daySectionWords(locale));
  return (
    <article
      aria-label={title}
      className="flex gap-4 rounded-lg bg-card p-5 shadow-card"
      data-testid="day-card"
    >
      <AgentAvatar
        appearance={agent.appearance}
        className="mt-0.5 max-sm:hidden"
        label={agent.label}
        provider={agent.provider}
        quietIdle
        size={36}
        spriteUrl={profileSpriteUrl}
      />
      <div className="flex min-w-0 flex-1 flex-col gap-5">
        <div className="flex items-start justify-between gap-3">
          <div className="flex min-w-0 flex-col gap-0.5">
            <span className="text-eyebrow text-subtle">{agent.label}</span>
            <h3 className="text-item-title font-medium text-fg-strong">{title}</h3>
          </div>
          <DayNewCount count={freshCount(sections)} size="sm" />
        </div>
        <DayCardSections className="text-body" sections={sections} />
        <div className="flex flex-col gap-2 border-t border-line-soft pt-3">
          <p className="text-meta text-muted-foreground tabular-nums">
            {m.session_background_day_checked_at(
              { time: reportClock(card.checked_at) },
              { locale }
            )}
          </p>
          {history}
        </div>
      </div>
    </article>
  );
}

export function DayRunLine({
  result,
  source,
  time,
  onGoToCard,
}: {
  result: DayRunResult;
  /** The source that did not answer, in words. */
  source?: string;
  time: string;
  /** Absent where the conversation cannot move, such as a side chat. */
  onGoToCard?: () => void;
}) {
  const locale = useLocale();
  const incomplete = result === "incomplete";
  return (
    <Marker
      data-testid="day-run-line"
      icon={incomplete ? <TriangleAlert /> : <CalendarClock />}
      tone={incomplete ? "warning" : "neutral"}
    >
      {lineText(result, time, source, locale)}{" "}
      {onGoToCard ? (
        <Button className="h-auto px-1" onClick={onGoToCard} size="xs" type="button" variant="link">
          {m.session_background_day_go_to_card({}, { locale })}
        </Button>
      ) : null}
    </Marker>
  );
}

function lineText(
  result: DayRunResult,
  time: string,
  source: string | undefined,
  locale: ReturnType<typeof useLocale>
) {
  switch (result) {
    case "changed":
      return m.session_background_day_line_changed({ time }, { locale });
    case "same":
      return m.session_background_day_line_same({ time }, { locale });
    default:
      return source
        ? m.session_background_day_line_unread({ time, source }, { locale })
        : m.session_background_day_line_incomplete({ time }, { locale });
  }
}
