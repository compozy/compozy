/** One chapter per stop on the path. What went wrong hangs from the rail as a counted group. */
import { ArrowUpRight } from "@compozy/ui/icons";

import { buttonVariants, cn } from "@compozy/ui";

import { OpenSessionButton } from "../case-tracking-shared/attempt-detail";
import { EVIDENCE_DASH, EVIDENCE_STROKE } from "../case-tracking-shared/evidence-style";
import {
  attemptDuration,
  attemptLabel,
  clock,
  duration,
  linkText,
  PATH_TITLE,
  STATED_BY,
} from "../case-tracking-shared/labels";
import { EvidenceTag, OutcomeMark, StepFace } from "../case-tracking-shared/marks";
import type { Case, Evidence, Link } from "../case-tracking-shared/model";
import { pathStops, resumeOf, type PathStop } from "../case-tracking-shared/selectors";
import type { CaseViewModel } from "../case-tracking-shared/use-case-view";
import { StoryGroup } from "./story-group";

/** The rail between two chapters is the link itself: solid, dashed or dotted. */
function Rail({ evidence }: { evidence: Evidence }) {
  return (
    <svg
      aria-hidden="true"
      className="absolute top-9 bottom-1 left-1/2 h-[calc(100%-2.5rem)] w-2 -translate-x-1/2"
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

function HandOver({ data, link }: { data: Case; link: Link }) {
  const to = data.steps.find(
    step => step.id === link.to || step.attempts.some(item => item.id === link.to)
  );
  const from = data.steps.find(
    step => step.id === link.from || step.attempts.some(item => item.id === link.from)
  );
  if (link.kind === "collected" && link.evidence === "recorded") return null;
  return (
    <p className="m-0 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
      <span>
        {to?.kind === "outcome"
          ? `From the branch of ${from?.label}`
          : linkText(link.kind, from?.label ?? "", to?.label ?? "")}
      </span>
      <EvidenceTag evidence={link.evidence} />
    </p>
  );
}

function StopBody({ data, stop }: { data: Case; stop: PathStop }) {
  const { attempt, step } = stop;
  if (step.kind === "origin") {
    const { signals } = data.origin;
    const shown = signals.slice(0, 6);
    return (
      <ul className="m-0 flex list-none flex-col gap-1 p-0">
        {shown.map(signal => (
          <li className="flex min-w-0 items-baseline gap-2 text-small-body" key={signal.key}>
            <span className="min-w-0 wrap-anywhere text-fg">{signal.title}</span>
            {signal.url && signals.length > 1 ? (
              <a
                aria-label={`Open ${signal.title} at the source`}
                className="shrink-0 rounded-xs text-subtle outline-none hover:text-fg focus-visible:shadow-focus-ring"
                href={signal.url}
                rel="noreferrer"
                target="_blank"
              >
                <ArrowUpRight aria-hidden="true" className="size-3.5" />
              </a>
            ) : null}
          </li>
        ))}
      </ul>
    );
  }
  if (step.kind === "outcome") {
    return (
      <div className="flex flex-wrap items-center gap-3">
        <span className="flex flex-col gap-0.5">
          <span className="text-body text-fg">{data.outcome?.label}</span>
          {data.outcome ? (
            <span className="text-xs text-muted-foreground">
              {STATED_BY[data.outcome.stated_by]}
            </span>
          ) : null}
        </span>
        {data.outcome?.url ? (
          <a
            className={buttonVariants({ size: "sm", variant: "secondary" })}
            href={data.outcome.url}
            rel="noreferrer"
            target="_blank"
          >
            Open pull request
            <ArrowUpRight aria-hidden="true" />
          </a>
        ) : null}
      </div>
    );
  }
  if (!attempt) return null;
  const resume = resumeOf(data, attempt.id);
  return (
    <div className="flex flex-col gap-2.5">
      {resume ? (
        <p className="m-0 text-small-body text-fg-2">
          Got stuck, then continued in the same session after {duration(resume.pausedMs)}
          {resume.by ? `, with a message from ${resume.by.label}` : null}.
        </p>
      ) : null}
      {attempt.asked ? (
        <p className="m-0 wrap-anywhere text-small-body text-muted-foreground">
          <span className="sr-only">Asked: </span>
          {attempt.asked}
        </p>
      ) : null}
      {attempt.returned ? (
        <p className="m-0 max-w-[68ch] wrap-anywhere text-body text-fg">
          <span className="sr-only">Replied: </span>
          {attempt.returned}
        </p>
      ) : null}
    </div>
  );
}

function StopMeta({ stop }: { stop: PathStop }) {
  const { attempt } = stop;
  if (!attempt) return null;
  const length = attemptDuration(attempt);
  return (
    <span className="inline-flex items-center gap-1.5 text-xs text-muted-foreground tabular-nums">
      <OutcomeMark className="size-3" status={attempt.status} />
      {attemptLabel(attempt)}
      {length ? ` in ${length}` : null}
    </span>
  );
}

function Chapter({
  data,
  stop,
  next,
  model,
}: {
  data: Case;
  stop: PathStop;
  next: PathStop | undefined;
  model: CaseViewModel;
}) {
  const { attempt, step, inbound, group } = stop;
  const started = attempt?.started_at ?? (step.kind === "outcome" ? data.outcome?.at : undefined);
  const time = started ?? data.origin.signals[0]?.first_seen_at;
  return (
    <li
      className="group/chapter scroll-mt-6 grid grid-cols-[1.75rem_minmax(0,1fr)] gap-x-4 @2xl/case:grid-cols-[3rem_1.75rem_minmax(0,1fr)]"
      id={`chapter-${step.id}`}
      tabIndex={-1}
    >
      <time
        className="hidden pt-1 text-right text-xs text-subtle tabular-nums @2xl/case:block"
        dateTime={time}
      >
        {time ? clock(time) : null}
      </time>
      <div className="relative">
        <StepFace step={step} />
        {next ? <Rail evidence={next.inbound?.evidence ?? "unknown"} /> : null}
      </div>
      <div className={cn("flex min-w-0 flex-col gap-2 pt-0.5", next && "pb-7")}>
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
          <h2 className="m-0 text-item-title font-medium text-fg-strong">{step.label}</h2>
          <StopMeta stop={stop} />
          {attempt ? (
            <span className="ml-auto opacity-0 transition-opacity duration-fast group-focus-within/chapter:opacity-100 group-hover/chapter:opacity-100 pointer-coarse:opacity-100 motion-reduce:transition-none">
              <OpenSessionButton attempt={attempt} />
            </span>
          ) : null}
        </div>
        {inbound ? <HandOver data={data} link={inbound} /> : null}
        <StopBody data={data} stop={stop} />
        {group.length > 0 ? <StoryGroup model={model} stop={stop} /> : null}
      </div>
    </li>
  );
}

export function CaseStory({ model }: { model: CaseViewModel }) {
  const { data } = model;
  const stops = pathStops(data);
  return (
    <ol aria-label={PATH_TITLE[data.path_kind]} className="m-0 flex list-none flex-col p-0">
      {stops.map((stop, index) => (
        <Chapter data={data} key={stop.step.id} model={model} next={stops[index + 1]} stop={stop} />
      ))}
    </ol>
  );
}
