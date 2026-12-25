/** The text of one chapter: the signals, what an agent was asked and answered, or the result. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";

import { askedOf, resumeMessage } from "../lib/exchange";
import { duration } from "../lib/format";
import { GapNotes } from "../lib/gap-notes";
import { outcomeLabel, questionText, statedBy } from "../lib/labels";
import { outcomeOf } from "../lib/outcomes";
import { resumeOf, type PathStop } from "../lib/selectors";
import type { Attempt, Case, Step } from "../types";
import { ExternalLink } from "./external-link";
import { AskedText, ReplyText } from "./exchange-text";
import { CaseStateLabel } from "./outcome-mark";
import { UntrustedText } from "./untrusted-text";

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
          <UntrustedText className="min-w-0 text-fg">{signal.title || signal.key}</UntrustedText>
          {several ? (
            <ExternalLink
              className="shrink-0 text-xs"
              label={m.cases_open_signal({ key: signal.key }, { locale })}
              url={signal.url}
            />
          ) : null}
          {several && signal.state ? (
            <CaseStateLabel
              className="text-xs text-muted-foreground"
              data={{ state: signal.state, worked: true, outcome: signal.outcome }}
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
          <UntrustedText className="pt-1 text-small-body text-fg-2">{outcome.note}</UntrustedText>
        ) : null}
      </span>
      <ExternalLink
        className="text-small-body"
        label={
          outcome.kind === "pull_request"
            ? m.cases_open_pull_request({}, { locale })
            : m.cases_open_result({}, { locale })
        }
        url={outcome.url}
      />
    </div>
  );
}

/** A later run of the same session: the message that resumed it, or the stall that it left. */
function ResumeNote({ data, attempt }: { data: Case; attempt: Attempt }) {
  const locale = useLocale();
  const resume = resumeOf(data, attempt);
  if (!resume) return null;
  const message = resumeMessage(data, attempt, locale);
  const text = !message
    ? m.cases_resumed({ duration: duration(resume.pausedMs, locale) }, { locale })
    : message.from
      ? m.cases_resumed_message({ session: message.from }, { locale })
      : m.cases_resumed_message_unnamed({}, { locale });
  return (
    <p className="m-0 text-small-body wrap-anywhere text-fg-2">
      <UntrustedText>{text}</UntrustedText>
    </p>
  );
}

/** A denied step keeps its place, its status and its times. It shows no name and no text. */
function Exchange({ data, attempt, last }: { data: Case; attempt: Attempt; last: boolean }) {
  const locale = useLocale();
  const question = questionText(attempt, locale);
  const delegated = data.links.some(link => link.kind === "delegated");
  const denied = attempt.session?.accessible === false;
  return (
    <div className="flex flex-col gap-2.5">
      <ResumeNote attempt={attempt} data={data} />
      <GapNotes attempt={attempt} data={data} />
      {denied ? null : (
        <>
          <p className="m-0 max-w-[68ch] text-small-body text-muted-foreground">
            {askedOf(data, attempt) ? (
              <span className="sr-only">{m.cases_asked({}, { locale })}: </span>
            ) : null}
            <AskedText attempt={attempt} data={data} label={m.cases_asked({}, { locale })} />
          </p>
          <p className="m-0 max-w-[68ch] text-body text-fg">
            {attempt.returned ? (
              <span className="sr-only">{m.cases_replied({}, { locale })}: </span>
            ) : null}
            <ReplyText attempt={attempt} data={data} label={m.cases_replied({}, { locale })} />
          </p>
        </>
      )}
      {question ? (
        <p className="m-0 max-w-[68ch] text-body text-fg">
          <span className="sr-only">{m.cases_asks_you({}, { locale })}: </span>
          <UntrustedText>{question}</UntrustedText>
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
