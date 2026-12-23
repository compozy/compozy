/** One chapter per stop on the path. What went wrong hangs from it as a counted group. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import type { Locale } from "@compozy/i18n";
import { ChevronRight } from "@compozy/ui/icons";

import { cn } from "@compozy/ui";

import { periodGroup, UNLINKED, type CaseViewModel } from "../hooks/use-case-view";
import { useRovingRegion } from "../hooks/use-roving-region";
import { EVIDENCE_DASH, EVIDENCE_STROKE } from "../lib/evidence-style";
import { clock, day, list, plural } from "../lib/format";
import {
  attemptDuration,
  attemptLabel,
  attemptsLabel,
  linkText,
  outcomeCount,
  pathTitle,
  stepLabel,
} from "../lib/labels";
import { outcomeOf } from "../lib/outcomes";
import {
  badOutcomes,
  findRow,
  markOf,
  outcomesOf,
  pathStops,
  periodSteps,
  repliesAskedAgain,
  stepOf,
  stopOutcomes,
  stopSteps,
  unlinkedSteps,
  type PathStop,
} from "../lib/selectors";
import { evidenceOf, type Case, type CaseLink, type Evidence, type Step } from "../types";
import { AttemptDetail, OpenSessionLink } from "./attempt-detail";
import { GapList } from "./case-gaps";
import { EvidenceTag } from "./evidence";
import { OutcomeGroup } from "./outcome-group";
import { OutcomeMark } from "./outcome-mark";
import { StepFace } from "./step-face";
import { StopBody } from "./stop-body";
import { UntrustedText } from "./untrusted-text";

/** The rail into a chapter is how that step was reached: solid, dashed or dotted. */
function Rail({ evidence }: { evidence: Evidence }) {
  return (
    <svg
      aria-hidden="true"
      className="absolute top-9 bottom-1 left-1/2 h-[calc(100%-2.5rem)] w-2 -translate-x-1/2"
      data-evidence={evidence}
      preserveAspectRatio="none"
    >
      <line
        stroke={EVIDENCE_STROKE[evidence]}
        strokeDasharray={EVIDENCE_DASH[evidence]}
        strokeLinecap="round"
        strokeWidth={evidence === "unknown" ? 2 : 1.5}
        x1="4"
        x2="4"
        y1="0"
        y2="100%"
      />
    </svg>
  );
}

function handOverText(data: Case, link: CaseLink, to: Step, locale: Locale) {
  const source = stepOf(data, link.from);
  const from = source ? stepLabel(data, source, locale) : link.from;
  if (to.kind !== "outcome") return linkText(link.kind, from, stepLabel(data, to, locale), locale);
  return outcomeOf(data, to)?.kind === "pull_request"
    ? m.cases_link_branch({ from }, { locale })
    : m.cases_link_result({ from }, { locale });
}

/** Who asked. The step above is often not the caller, so the sentence names it (BR-02). */
function HandOver({ data, stop }: { data: Case; stop: PathStop }) {
  const locale = useLocale();
  const { inbound, step } = stop;
  if (step.kind === "origin") return null;
  if (inbound?.kind === "collected" && !data.origin.accessible) return null;
  // A stated result already names its author.
  if (step.kind === "outcome" && (!inbound || outcomeOf(data, step)?.stated_by === "agent")) {
    return null;
  }
  const text = inbound
    ? handOverText(data, inbound, step, locale)
    : m.cases_link_unknown({ to: stepLabel(data, step, locale) }, { locale });
  return (
    <p className="m-0 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
      <UntrustedText className="min-w-0">{text}</UntrustedText>
      <EvidenceTag evidence={evidenceOf(inbound?.evidence)} />
    </p>
  );
}

function StopMeta({ stop }: { stop: PathStop }) {
  const locale = useLocale();
  const { attempt } = stop;
  if (!attempt) return null;
  const length = attemptDuration(attempt, locale);
  const status = attemptLabel(attempt, locale);
  return (
    <>
      <span className="inline-flex items-center gap-1.5 text-xs text-muted-foreground tabular-nums">
        <OutcomeMark className="size-3" status={markOf(attempt)} />
        {length ? m.cases_status_in({ status, duration: length }, { locale }) : status}
      </span>
      {stop.step.attempts_total > 1 ? (
        <span className="text-xs text-muted-foreground tabular-nums">
          {attemptsLabel(stop.step, locale)}
        </span>
      ) : null}
    </>
  );
}

/** The reply that made the caller ask again: a refusal is readable without a click. */
function ReplyPreview({ stop }: { stop: PathStop }) {
  const locale = useLocale();
  return repliesAskedAgain(stop).map(({ attempt }) => (
    <p
      className="m-0 ml-5.5 max-w-[68ch] border-l-2 border-line-strong pl-3 text-small-body text-fg-2"
      data-testid={`reply-preview-${attempt.id}`}
      key={attempt.id}
    >
      <span className="text-muted-foreground">
        {m.cases_replied({}, { locale })}
        {attempt.ended_at ? ` ${clock(attempt.ended_at, locale)}` : null}
      </span>
      <br />
      <UntrustedText>{attempt.returned}</UntrustedText>
    </p>
  ));
}

const groupText = (stop: PathStop, locale: Locale) =>
  plural(stop.total, m.cases_group_other_one, m.cases_group_other_other, locale);

function stepName(data: Case, stop: PathStop, position: number, total: number, locale: Locale) {
  const { attempt, step } = stop;
  const input = {
    position: String(position),
    total: String(total),
    agent: stepLabel(data, step, locale),
    status: attempt ? attemptLabel(attempt, locale) : "",
  };
  if (stop.total === 0) return m.cases_step_name(input, { locale });
  const bad = badOutcomes(stopOutcomes(data, stop)).map(item =>
    outcomeCount(item.status, item.count, locale)
  );
  const group = list([groupText(stop, locale), ...bad], locale);
  return m.cases_step_name_group({ ...input, group }, { locale });
}

function ChapterTitle({
  model,
  stop,
  name,
}: {
  model: CaseViewModel;
  stop: PathStop;
  name: string;
}) {
  const locale = useLocale();
  const { attempt, step } = stop;
  const label = stepLabel(model.data, step, locale);
  if (!attempt) {
    return <h2 className="m-0 text-item-title font-medium text-fg-strong">{label}</h2>;
  }
  const open = model.selectedId === attempt.id;
  return (
    <h2 className="m-0 min-w-0 text-item-title font-medium text-fg-strong">
      <button
        aria-expanded={open}
        aria-label={name}
        className="-mx-1.5 inline-flex min-w-0 items-center gap-1 rounded-sm px-1.5 text-left wrap-anywhere outline-none hover:bg-surface-2 focus-visible:shadow-focus-ring"
        data-attempt={attempt.id}
        data-nav={attempt.id}
        onClick={() => model.select(open ? null : attempt.id)}
        type="button"
      >
        {label}
        <ChevronRight
          aria-hidden="true"
          className={cn(
            "size-3.5 shrink-0 text-subtle transition-transform duration-fast motion-reduce:transition-none",
            open && "rotate-90"
          )}
        />
      </button>
    </h2>
  );
}

const timeOf = (data: Case, { attempt, step }: PathStop) =>
  attempt?.started_at ??
  outcomeOf(data, step)?.at ??
  (step.kind === "origin" ? data.origin.signals[0]?.first_seen_at : undefined);

/** A clock alone would put a result of the next morning before the work. */
function newDayOf(time: string | undefined, past: string | undefined, locale: Locale) {
  if (!time || !past) return null;
  const date = day(time, locale);
  return date === day(past, locale) ? null : date;
}

interface ChapterTimeProps {
  time: string | undefined;
  newDay: string | null;
}

/** The time column of a wide window. */
function ChapterClock({ time, newDay }: ChapterTimeProps) {
  const locale = useLocale();
  return (
    <time
      className="hidden pt-1 text-right text-xs text-subtle tabular-nums @2xl/case:block"
      dateTime={time}
    >
      {time ? clock(time, locale) : null}
      {newDay ? <span className="block">{newDay}</span> : null}
    </time>
  );
}

/** A narrow window has no time column, so the time sits above the title. */
function ChapterInlineTime({ time, newDay }: ChapterTimeProps) {
  const locale = useLocale();
  if (!time) return null;
  return (
    <time className="-mb-1.5 text-xs text-subtle tabular-nums @2xl/case:hidden" dateTime={time}>
      {newDay ? `${newDay}, ` : null}
      {clock(time, locale)}
    </time>
  );
}

/** The face of the step, and the rail into the next chapter. */
function ChapterRail({ data, step, next }: { data: Case; step: Step; next: PathStop | undefined }) {
  return (
    <div className="relative">
      <StepFace result={outcomeOf(data, step)} step={step} />
      {next && (next.inbound || next.step.kind !== "outcome") ? (
        <Rail evidence={evidenceOf(next.inbound?.evidence)} />
      ) : null}
    </div>
  );
}

function ChapterHead({
  model,
  stop,
  name,
  selected,
}: {
  model: CaseViewModel;
  stop: PathStop;
  name: string;
  selected: boolean;
}) {
  const { attempt } = stop;
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
      <ChapterTitle model={model} name={name} stop={stop} />
      <StopMeta stop={stop} />
      {attempt && !selected ? (
        <span className="ml-auto opacity-0 transition-opacity duration-fast group-focus-within/chapter:opacity-100 group-hover/chapter:opacity-100 @max-2xl/case:hidden pointer-coarse:opacity-100 motion-reduce:transition-none">
          <OpenSessionLink attempt={attempt} />
        </span>
      ) : null}
    </div>
  );
}

function Chapter({
  model,
  stop,
  before,
  next,
  name,
}: {
  model: CaseViewModel;
  stop: PathStop;
  before: PathStop | undefined;
  next: PathStop | undefined;
  name: string;
}) {
  const locale = useLocale();
  const { data } = model;
  const { attempt, step, total } = stop;
  const time = timeOf(data, stop);
  const newDay = newDayOf(time, before && timeOf(data, before), locale);
  const selected = attempt !== null && model.selectedId === attempt.id;
  return (
    <li
      aria-current={model.pickedSteps.has(step.id) ? "true" : undefined}
      className="group/chapter aria-[current]:bg-selected grid scroll-mt-6 grid-cols-[1.75rem_minmax(0,1fr)] gap-x-3 @2xl/case:grid-cols-[calc(3rem*var(--user-text-scale,1))_1.75rem_minmax(0,1fr)] @2xl/case:gap-x-4"
      data-chapter={step.id}
      tabIndex={-1}
    >
      <ChapterClock newDay={newDay} time={time} />
      <ChapterRail data={data} next={next} step={step} />
      <div className={cn("flex min-w-0 flex-col gap-2 pt-0.5", next && "pb-7")}>
        <ChapterInlineTime newDay={newDay} time={time} />
        <ChapterHead model={model} name={name} selected={selected} stop={stop} />
        <HandOver data={data} stop={stop} />
        <StopBody data={data} last={!next} stop={stop} />
        {attempt && selected ? (
          <AttemptDetail
            attempt={attempt}
            brief
            className="rounded-lg bg-sunken p-4"
            data={data}
            owner={attempt.id}
          />
        ) : null}
        {total > 0 ? (
          <OutcomeGroup
            id={step.id}
            label={groupText(stop, locale)}
            model={model}
            outcomes={stopOutcomes(data, stop)}
            preview={<ReplyPreview stop={stop} />}
            rows={stop.group}
            steps={stopSteps(data, step)}
          />
        ) : null}
      </div>
    </li>
  );
}

/** A group outside the path: an earlier period, or attempts that no record links to a step. */
function LooseGroup({
  model,
  id,
  steps,
  label,
  help,
}: {
  model: CaseViewModel;
  id: string;
  steps: readonly Step[];
  label: string;
  help?: string;
}) {
  if (steps.length === 0) return null;
  const rows = steps.flatMap(step => step.attempts.map(attempt => ({ step, attempt })));
  return (
    <section
      aria-label={label}
      className="rounded-lg border border-dashed border-line-strong px-3 py-2"
    >
      <OutcomeGroup
        id={id}
        label={label}
        model={model}
        outcomes={outcomesOf(steps, null)}
        preview={
          help ? <p className="m-0 pb-1 pl-5.5 text-xs text-muted-foreground">{help}</p> : null
        }
        rows={rows}
        steps={steps}
      />
    </section>
  );
}

export function CasePath({ model }: { model: CaseViewModel }) {
  const locale = useLocale();
  const { data } = model;
  const { ref, onKeyDown } = useRovingRegion<HTMLDivElement>(() => model.select(null));
  const stops = pathStops(data);
  // The origin is where the case comes from, not a step that somebody took.
  const counted = stops.filter(stop => stop.step.kind !== "origin");
  const earlier = (data.periods ?? []).filter(period => period.ended_at);
  return (
    <div className="flex flex-col gap-6" onKeyDown={onKeyDown} ref={ref}>
      {earlier.map(period => (
        <LooseGroup
          id={periodGroup(period.index)}
          key={period.index}
          label={m.cases_period_earlier(
            { from: day(period.started_at, locale), to: day(period.ended_at ?? "", locale) },
            { locale }
          )}
          model={model}
          steps={periodSteps(data, period.index)}
        />
      ))}
      <ol
        aria-label={pathTitle(data.path_kind, locale)}
        className="m-0 flex list-none flex-col p-0"
      >
        {stops.map((stop, index) => (
          <Chapter
            before={stops[index - 1]}
            key={stop.step.id}
            model={model}
            name={stepName(data, stop, counted.indexOf(stop) + 1, counted.length, locale)}
            next={stops[index + 1]}
            stop={stop}
          />
        ))}
      </ol>
      <GapList
        data={data}
        gaps={data.gaps.filter(gap => !gap.between?.[1] || !findRow(data, gap.between[1]))}
      />
      <LooseGroup
        help={m.cases_not_linked_help({}, { locale })}
        id={UNLINKED}
        label={m.cases_not_linked({}, { locale })}
        model={model}
        steps={unlinkedSteps(data)}
      />
    </div>
  );
}
