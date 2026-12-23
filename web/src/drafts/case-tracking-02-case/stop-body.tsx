/** The text of one chapter: the signals, what an agent was asked and answered, or the result. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { ArrowUpRight } from "@compozy/ui/icons";

import { buttonVariants } from "@compozy/ui";

import { duration } from "../case-tracking-shared/format";
import { outcomeLabel, questionText, statedBy } from "../case-tracking-shared/labels";
import { CaseStateLabel } from "../case-tracking-shared/marks";
import type { Attempt, Case, Step } from "../case-tracking-shared/model";
import { resumeOf, type PathStop } from "../case-tracking-shared/selectors";
import { outcomeOf } from "../case-tracking-shared/statement";
import { GapNotes } from "./attempt-detail";

function Signals({ data }: { data: Case }) {
  const locale = useLocale();
  const { signals, accessible } = data.origin;
  if (!accessible) return null;
  const several = signals.length > 1;
  return (
    <ul className="m-0 flex list-none flex-col gap-1.5 p-0">
      {signals.map(signal => (
        <li
          className="flex min-w-0 flex-wrap items-baseline gap-x-3 gap-y-0.5 text-small-body"
          key={signal.key}
        >
          <span className="flex min-w-0 items-baseline gap-1.5">
            <span className="min-w-0 wrap-anywhere text-fg">{signal.title}</span>
            {signal.url && several ? (
              <a
                aria-label={m.cases_open_signal({ key: signal.key }, { locale })}
                className="shrink-0 rounded-xs text-subtle outline-none hover:text-fg focus-visible:shadow-focus-ring"
                href={signal.url}
                rel="noreferrer"
                target="_blank"
              >
                <ArrowUpRight aria-hidden="true" className="size-3.5" />
              </a>
            ) : null}
          </span>
          {several ? (
            <CaseStateLabel
              className="text-xs text-muted-foreground"
              state={signal.state ?? "unknown"}
            />
          ) : null}
        </li>
      ))}
    </ul>
  );
}

function Result({ data, step }: { data: Case; step: Step }) {
  const locale = useLocale();
  const outcome = outcomeOf(data, step);
  if (!outcome) return null;
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
      <span className="flex min-w-0 flex-col gap-0.5">
        <span className="wrap-anywhere text-body text-fg">{outcomeLabel(outcome, locale)}</span>
        <span className="text-xs text-muted-foreground">{statedBy(data, outcome, locale)}</span>
        {outcome.note ? (
          <span className="pt-1 text-small-body wrap-anywhere text-fg-2">{outcome.note}</span>
        ) : null}
      </span>
      {outcome.url ? (
        <a
          className={buttonVariants({ size: "sm", variant: "secondary" })}
          href={outcome.url}
          rel="noreferrer"
          target="_blank"
        >
          {outcome.kind === "pull_request"
            ? m.cases_open_pull_request({}, { locale })
            : m.cases_open_result({}, { locale })}
          <ArrowUpRight aria-hidden="true" />
        </a>
      ) : null}
    </div>
  );
}

/** A denied step keeps its place, its status and its times. It shows no name and no text. */
function Exchange({ data, attempt, last }: { data: Case; attempt: Attempt; last: boolean }) {
  const locale = useLocale();
  const resume = resumeOf(data, attempt);
  const paused = resume ? duration(resume.pausedMs, locale) : "";
  const question = questionText(attempt, locale);
  const delegated = data.links.some(link => link.kind === "delegated");
  return (
    <div className="flex flex-col gap-2.5">
      {resume ? (
        <p className="m-0 text-small-body wrap-anywhere text-fg-2">
          {resume.sender
            ? m.cases_resumed_by({ duration: paused, sender: resume.sender }, { locale })
            : m.cases_resumed({ duration: paused }, { locale })}
        </p>
      ) : null}
      <GapNotes attempt={attempt} data={data} />
      {attempt.asked ? (
        <p className="m-0 max-w-[68ch] text-small-body wrap-anywhere text-muted-foreground">
          <span className="sr-only">{m.cases_asked({}, { locale })}: </span>
          {attempt.asked}
        </p>
      ) : null}
      {attempt.returned ? (
        <p className="m-0 max-w-[68ch] text-body wrap-anywhere text-fg">
          <span className="sr-only">{m.cases_replied({}, { locale })}: </span>
          {attempt.returned}
        </p>
      ) : null}
      {question ? (
        <p className="m-0 max-w-[68ch] text-body wrap-anywhere text-fg">
          <span className="sr-only">{m.cases_asks_you({}, { locale })}: </span>
          {question}
        </p>
      ) : null}
      {last && !delegated ? (
        <p className="m-0 text-small-body text-muted-foreground">
          {m.cases_own_session({}, { locale })}
        </p>
      ) : null}
    </div>
  );
}

export function StopBody({ data, stop, last }: { data: Case; stop: PathStop; last: boolean }) {
  if (stop.step.kind === "origin") return <Signals data={data} />;
  if (stop.step.kind === "outcome") return <Result data={data} step={stop.step} />;
  return stop.attempt ? <Exchange attempt={stop.attempt} data={data} last={last} /> : null;
}
