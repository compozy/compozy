/** The day card as it reads in the conversation: one card a day, updated in place. */
import { TriangleAlert } from "@compozy/ui/icons";

import { ActivityLog, AgentAvatar, Disclosure, Pill } from "@compozy/ui";

import { COMPANION_COPY } from "./companion-copy";
import type { DayCardData } from "./day";
import { DAY_CARD_ID } from "./day-card-id";
import { DayGroups } from "./day-list";
import { useDraftCopy } from "./hooks/use-draft-copy";
import { ASSISTANT } from "./world";

export function DayCard({ day, incomplete = false }: { day: DayCardData; incomplete?: boolean }) {
  const t = useDraftCopy(COMPANION_COPY);
  const fresh = day.groups.reduce((total, group) => total + group.fresh.length, 0);
  return (
    <article
      aria-label={day.title}
      className="flex scroll-mt-6 gap-4 rounded-lg bg-card p-5 shadow-card"
      id={DAY_CARD_ID}
    >
      <AgentAvatar
        appearance={ASSISTANT.appearance}
        className="mt-0.5 max-sm:hidden"
        label={ASSISTANT.label}
        quietIdle
        size={36}
      />
      <div className="flex min-w-0 flex-1 flex-col gap-5">
        <div className="flex items-start justify-between gap-3">
          <div className="flex min-w-0 flex-col gap-0.5">
            <span className="text-eyebrow text-subtle">{ASSISTANT.label}</span>
            <h3 className="text-item-title font-medium text-fg-strong">{day.title}</h3>
          </div>
          {fresh > 0 ? (
            <Pill size="sm" tone="brand">
              {t.newCount(fresh)}
            </Pill>
          ) : null}
        </div>
        {incomplete ? (
          <p className="flex gap-2 text-small-body text-fg-2">
            <TriangleAlert aria-hidden="true" className="mt-0.5 size-3.5 shrink-0 text-warning" />
            {t.incompleteDay}
          </p>
        ) : null}
        <DayGroups className="text-body" groups={day.groups} />
        <div className="border-t border-line-soft pt-3">
          <Disclosure label={`${t.earlier} · ${day.runs.length}`}>
            <ActivityLog
              entries={day.runs.map(run => ({
                id: run.at,
                action: run.result,
                after: run.schedule,
                timeLabel: run.at,
                status: run.incomplete ? "attention" : "done",
              }))}
            />
          </Disclosure>
        </div>
      </div>
    </article>
  );
}
