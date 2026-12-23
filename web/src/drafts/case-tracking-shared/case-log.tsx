/** Complete tracking: every event of the case in time order, with nothing collapsed. */
import { ChevronRight } from "@compozy/ui/icons";
import { useState } from "react";

import { cn } from "@compozy/ui";

import { AttemptDetail } from "./attempt-detail";
import { clock, day, EVENT_LABEL, plural } from "./labels";
import { EvidenceTag, OutcomeMark, StepFace } from "./marks";
import type { AttemptStatus, Case, CaseEvent } from "./model";
import { findRow } from "./selectors";

const EVENT_MARK: Partial<Record<CaseEvent["kind"], AttemptStatus>> = {
  failed: "failed",
  stalled: "stalled",
  waiting_operator: "waiting",
};

function EventRow({
  data,
  event,
  open,
  active,
  onToggle,
}: {
  data: Case;
  event: CaseEvent;
  open: boolean;
  active: boolean;
  onToggle: () => void;
}) {
  const step = data.steps.find(item => item.id === event.step_id);
  const row = findRow(data, event.attempt_id ?? null);
  const mark = EVENT_MARK[event.kind];
  return (
    <li className="border-b border-line-soft last:border-b-0" data-event-id={event.id}>
      <div
        className={cn(
          "grid grid-cols-[3rem_1.5rem_minmax(0,1fr)_auto] items-start gap-x-3 rounded-md px-2 py-3",
          active && "bg-selected"
        )}
      >
        <time className="pt-0.5 text-xs text-subtle tabular-nums" dateTime={event.at}>
          {clock(event.at)}
        </time>
        {step ? <StepFace size={20} step={step} /> : <span />}
        <button
          aria-expanded={row ? open : undefined}
          className="flex min-w-0 flex-col gap-0.5 rounded-xs text-left outline-none focus-visible:shadow-focus-ring disabled:cursor-default"
          disabled={!row}
          onClick={onToggle}
          type="button"
        >
          <span className="flex flex-wrap items-center gap-x-2 text-small-body">
            <span className="font-medium text-fg-strong">{step?.label}</span>
            <span className="inline-flex items-center gap-1.5 text-muted-foreground">
              {mark ? <OutcomeMark className="size-3" status={mark} /> : null}
              {EVENT_LABEL[event.kind]}
            </span>
          </span>
          <span className="wrap-anywhere text-small-body text-fg-2">{event.summary}</span>
        </button>
        <span className="flex items-center gap-2 pt-0.5">
          <EvidenceTag evidence={event.evidence} />
          {row ? (
            <ChevronRight
              aria-hidden="true"
              className={cn(
                "size-3.5 text-subtle transition-transform duration-fast motion-reduce:transition-none",
                open && "rotate-90"
              )}
            />
          ) : (
            <span className="w-3.5" />
          )}
        </span>
      </div>
      {open && row ? (
        <AttemptDetail attempt={row.attempt} className="pt-1 pr-2 pb-5 pl-26" data={data} />
      ) : null}
    </li>
  );
}

export function CaseLog({
  data,
  activeAttemptId = null,
  className,
}: {
  data: Case;
  activeAttemptId?: string | null;
  className?: string;
}) {
  const [openId, setOpenId] = useState<string | null>(null);
  const first = data.events[0];
  return (
    <section
      aria-label="Complete tracking"
      className={cn("flex min-w-0 flex-col gap-2", className)}
    >
      <header className="flex items-baseline justify-between gap-3 px-2">
        <h2 className="m-0 text-item-title font-medium text-fg">
          {plural(data.events.length, "event", "events")} in time order
        </h2>
        {first ? <span className="text-xs text-subtle">{day(first.at)}, UTC</span> : null}
      </header>
      <ol className="m-0 flex list-none flex-col p-0">
        {data.events.map(event => (
          <EventRow
            active={Boolean(activeAttemptId) && event.attempt_id === activeAttemptId}
            data={data}
            event={event}
            key={event.id}
            onToggle={() => setOpenId(openId === event.id ? null : event.id)}
            open={openId === event.id}
          />
        ))}
      </ol>
    </section>
  );
}
