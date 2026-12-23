/** One event of All events: when, who, what, and how CompozyOS knows it. It opens its attempt. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { ChevronRight } from "@compozy/ui/icons";

import { cn } from "@compozy/ui";

import { clock, list } from "../lib/format";
import { eventLabel, outcomeLabel, statedBy, stepLabel, type CountedStatus } from "../lib/labels";
import { findRow } from "../lib/selectors";
import { evidenceOf, type Case, type CaseEvent } from "../types";
import { AttemptDetail } from "./attempt-detail";
import { EvidenceTag } from "./evidence";
import { OutcomeMark } from "./outcome-mark";
import { StepFace } from "./step-face";
import { UntrustedText } from "./untrusted-text";

const EVENT_MARK: Record<string, CountedStatus> = {
  failed: "failed",
  rejected: "failed",
  stalled: "stalled",
  interrupted: "interrupted",
  waiting_operator: "needs_you",
};

/** A result that was withdrawn has no step on the path any more. */
const RESULT = { kind: "outcome", label: "" } as const;

/** Verbatim words of a record, or the signal and the result it names. */
function eventText(data: Case, event: CaseEvent, locale: Locale): string | null {
  if (event.outcome) {
    const facts = [outcomeLabel(event.outcome, locale), statedBy(data, event.outcome, locale)];
    return list(event.summary ? [...facts, event.summary] : facts, locale);
  }
  const signal = data.origin.signals.find(item => item.key === event.signal_key);
  return signal?.title || event.summary || null;
}

function EventHead({ data, event }: { data: Case; event: CaseEvent }) {
  const locale = useLocale();
  const step = data.steps.find(item => item.id === event.step_id);
  const mark = EVENT_MARK[event.kind];
  const text = eventText(data, event, locale);
  return (
    <span className="flex min-w-0 flex-col gap-0.5">
      <span className="flex flex-wrap items-center gap-x-2">
        {event.at ? (
          <span className="text-xs text-subtle tabular-nums @md/case:hidden">
            {clock(event.at, locale)}
          </span>
        ) : null}
        {step ? (
          <span className="font-medium text-fg-strong">{stepLabel(data, step, locale)}</span>
        ) : null}
        <span className="inline-flex items-center gap-1.5 text-muted-foreground">
          {mark ? <OutcomeMark className="size-3" status={mark} /> : null}
          {eventLabel(event.kind, locale)}
        </span>
        {event.at ? null : (
          <span className="text-xs text-subtle">{m.cases_event_no_time({}, { locale })}</span>
        )}
      </span>
      {text ? <UntrustedText className="text-fg-2">{text}</UntrustedText> : null}
      {event.outcome?.note ? (
        <UntrustedText className="text-muted-foreground">{event.outcome.note}</UntrustedText>
      ) : null}
    </span>
  );
}

export function EventRow({
  data,
  event,
  group,
  open,
  selected,
  onToggle,
}: {
  data: Case;
  event: CaseEvent;
  /** The run that holds the event. */
  group?: string;
  open: boolean;
  /** The event belongs to the selected attempt. */
  selected: boolean;
  onToggle: () => void;
}) {
  const locale = useLocale();
  const step = data.steps.find(item => item.id === event.step_id);
  const row = findRow(data, event.attempt_id);
  const evidence = evidenceOf(event.evidence);
  return (
    <li className="border-b border-line-soft last:border-b-0">
      <button
        aria-expanded={event.attempt_id ? open : undefined}
        className={cn(
          "grid w-full grid-cols-[minmax(0,1fr)_auto] items-start gap-x-3 rounded-md px-2 py-3 text-left text-small-body outline-none hover:bg-surface-2 focus-visible:shadow-focus-ring disabled:cursor-default @md/case:grid-cols-[max(3rem,3.6em)_1.5rem_minmax(0,1fr)_auto]",
          selected && "bg-selected"
        )}
        data-attempt={event.attempt_id}
        data-nav={event.id}
        data-nav-group={group}
        disabled={!event.attempt_id}
        onClick={onToggle}
        type="button"
      >
        {event.at ? (
          <time
            className="hidden pt-0.5 text-xs text-subtle tabular-nums @md/case:block"
            dateTime={event.at}
          >
            {clock(event.at, locale)}
          </time>
        ) : (
          <span aria-hidden="true" className="hidden @md/case:block" />
        )}
        <span className="hidden @md/case:block">
          {step || event.outcome ? (
            <StepFace result={event.outcome} size={20} step={step ?? RESULT} />
          ) : null}
        </span>
        <EventHead data={data} event={event} />
        <ChevronRight
          aria-hidden="true"
          className={cn(
            "mt-1 size-3.5 text-subtle transition-transform duration-fast motion-reduce:transition-none",
            open && "rotate-90",
            !event.attempt_id && "invisible"
          )}
        />
      </button>
      {evidence === "recorded" || open ? null : (
        <div className="-mt-1.5 pb-2.5 pl-2 @md/case:pl-[calc(max(3rem,3.6em)+3.5rem)]">
          <EvidenceTag evidence={evidence} />
        </div>
      )}
      {open && row ? (
        <AttemptDetail
          attempt={row.attempt}
          className="px-2 pt-1 pb-5 @md/case:pl-26"
          data={data}
          owner={event.id}
        />
      ) : null}
    </li>
  );
}
