import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_activity";
import { Button, TraceFlame, type TraceTurn } from "@compozy/ui";
import { ChevronLeft, ChevronRight, X } from "@compozy/ui/icons";

import { useCallMoment, useShownTime, type ActivityModel } from "../../../hooks/use-activity-model";
import { marksDuring } from "../../../lib/team-run/activity-moment";
import { personById, type ActivityPerson } from "../../../lib/team-run/activity-people";
import {
  authorName,
  callCountText,
  failedCountText,
  readerNames,
  turnTexts,
} from "../../../lib/team-run/activity-texts";
import { laneTraceOf, traceTurn } from "../../../lib/team-run/activity-trace";
import { teamCauseText } from "../../../lib/team-run/cause";
import {
  formatTeamClock,
  formatTeamDuration,
  formatTeamTokens,
} from "../../../lib/team-run/format";
import type { TeamNav, TeamRun, TeamSpan } from "../../../lib/team-run/types";
import type { TeamActivityStore } from "../../../stores/team-activity-store";
import { MemberMark } from "../parts/member-mark";
import { memberOf } from "../../../lib/team-run/identity";

const KIND_LOOK = {
  wait: { ink: "text-muted-foreground", word: m.swarm_activity_turn_waited },
  needs_you: { ink: "text-attn", word: m.swarm_activity_turn_needs_you },
  failed: { ink: "text-destructive", word: m.swarm_activity_turn_stopped },
} as const;

/** The words of a stop, a question or a wait. These have no tool call. */
function stillText(
  span: TeamSpan,
  run: TeamRun,
  person: ActivityPerson | undefined,
  locale: Locale
): string {
  const open = span.to === null;
  if (span.kind === "needs_you") {
    return open
      ? m.swarm_activity_turn_asked_you({}, { locale })
      : m.swarm_activity_turn_asked_you_before({}, { locale });
  }
  if (span.kind === "failed") {
    const cause = memberOf(run, span.member)?.cause;
    const text = teamCauseText(cause ?? { code: "unknown" }, locale);
    return open && person?.state === "failed"
      ? `${text} ${m.swarm_activity_turn_does_nothing({}, { locale })}`
      : text;
  }
  return open && person?.waitingFor
    ? m.swarm_activity_turn_waits_for({ member: person.waitingFor }, { locale })
    : m.swarm_activity_turn_waits({}, { locale });
}

function TurnFacts({ span, at }: { span: TeamSpan; at: number }) {
  const locale = useLocale();
  const start = formatTeamClock(span.from, locale);
  const kind = span.failed ? "failed" : span.kind;
  const look = kind === "work" ? undefined : KIND_LOOK[kind];
  return (
    <>
      {" · "}
      {span.to === null
        ? m.swarm_activity_turn_time_open({ start }, { locale })
        : m.swarm_activity_turn_time({ start, end: formatTeamClock(span.to, locale) }, { locale })}
      {" · "}
      {formatTeamDuration((span.to ?? at) - span.from, locale)}
      {look ? (
        <>
          {" · "}
          <span className={look.ink}>{look.word({}, { locale })}</span>
        </>
      ) : null}
    </>
  );
}

interface TurnStepsProps {
  index: number;
  total: number;
  onStep: (by: number) => void;
  onClose: () => void;
}

function TurnSteps({ index, total, onStep, onClose }: TurnStepsProps) {
  const locale = useLocale();
  return (
    <div className="-mt-1 -mr-1.5 flex shrink-0 items-center @min-[56rem]/team-panel:-order-1 @min-[56rem]/team-panel:mx-0 @min-[56rem]/team-panel:w-full @min-[56rem]/team-panel:[&>button:first-child]:-ml-2 @min-[56rem]/team-panel:[&>button:last-child]:ml-auto">
      <Button
        aria-label={m.swarm_activity_turn_previous({}, { locale })}
        disabled={index <= 0}
        onClick={() => onStep(-1)}
        size="icon-sm"
        type="button"
        variant="quiet"
      >
        <ChevronLeft aria-hidden="true" />
      </Button>
      <span className="min-w-11 text-center text-meta text-subtle tabular-nums">
        {m.swarm_activity_turn_position(
          { index: (index + 1).toLocaleString(locale), total: total.toLocaleString(locale) },
          { locale }
        )}
      </span>
      <Button
        aria-label={m.swarm_activity_turn_next({}, { locale })}
        disabled={index >= total - 1}
        onClick={() => onStep(1)}
        size="icon-sm"
        type="button"
        variant="quiet"
      >
        <ChevronRight aria-hidden="true" />
      </Button>
      <Button
        aria-label={m.swarm_activity_turn_close({}, { locale })}
        onClick={onClose}
        size="icon-sm"
        type="button"
        variant="quiet"
      >
        <X aria-hidden="true" />
      </Button>
    </div>
  );
}

interface TurnMessagesProps extends Pick<TurnInspectorProps, "model" | "onReadMessage"> {
  span: TeamSpan;
}

/** What the member sent and got while the turn ran. */
function TurnMessages({ span, model, onReadMessage }: TurnMessagesProps) {
  const locale = useLocale();
  const { moment, people } = model;
  const marks = marksDuring(span, moment.marks, moment.at);
  if (marks.length === 0) return null;
  return (
    <ul
      aria-label={m.swarm_activity_turn_messages({}, { locale })}
      className="m-0 flex list-none flex-col p-0"
    >
      {marks.map(({ number, at, member, to, headline }) => (
        <li key={number}>
          <button
            className="-mx-1.5 flex w-[calc(100%+0.75rem)] items-baseline gap-2.5 rounded-sm px-1.5 py-1 text-left text-meta outline-none hover:bg-surface-2 focus-visible:shadow-focus-inset @min-[56rem]/team-panel:flex-wrap @min-[56rem]/team-panel:gap-y-0.5 @min-[56rem]/team-panel:py-2"
            onClick={() => onReadMessage(number)}
            type="button"
          >
            <span className="shrink-0 text-subtle tabular-nums">{formatTeamClock(at, locale)}</span>
            <span className="max-w-1/2 shrink-0 truncate text-muted-foreground">
              {member === span.member
                ? m.swarm_activity_message_to(
                    { readers: readerNames(to, people, locale) },
                    { locale }
                  )
                : m.swarm_activity_message_from(
                    { author: authorName(member, people, locale) },
                    { locale }
                  )}
            </span>
            <span className="min-w-0 truncate text-fg-2 @min-[56rem]/team-panel:w-full @min-[56rem]/team-panel:text-small-body @min-[56rem]/team-panel:whitespace-normal @min-[56rem]/team-panel:text-fg">
              {headline}
            </span>
          </button>
        </li>
      ))}
    </ul>
  );
}

/** Calls, failed calls and tokens of the turn. */
function TurnTotals({ span, turn }: { span: TeamSpan; turn: TraceTurn }) {
  const locale = useLocale();
  const failed = turn.calls.filter(call => call.state === "failed").length;
  const calls = turn.calls.length;
  const tokens =
    span.tokens === undefined
      ? undefined
      : m.swarm_activity_turn_tokens({ count: formatTeamTokens(span.tokens, locale) }, { locale });
  return (
    <p className="m-0 flex min-w-0 flex-1 flex-wrap gap-x-3 text-meta text-subtle tabular-nums">
      {calls > 0 ? <span>{callCountText(calls, locale)}</span> : null}
      {failed > 0 ? (
        <span className="text-destructive">{failedCountText(failed, locale)}</span>
      ) : null}
      {tokens ? <span>{tokens}</span> : null}
    </p>
  );
}

function TurnCalls({
  turn,
  person,
  at,
}: {
  turn: TraceTurn;
  person: ActivityPerson | undefined;
  at: number;
}) {
  const locale = useLocale();
  if ((turn.details ?? "ready") === "ready" && turn.calls.length === 0) {
    return (
      <p className="m-0 text-small-body text-muted-foreground">
        {m.swarm_activity_turn_no_calls({}, { locale })}
      </p>
    );
  }
  return (
    <TraceFlame
      color={person?.color ?? "var(--color-group-quiet)"}
      key={turn.id}
      mark={person ? <MemberMark name={person.id} size={14} /> : undefined}
      now={at}
      turn={turn}
    />
  );
}

export interface TurnInspectorProps {
  run: TeamRun;
  model: ActivityModel;
  span: TeamSpan;
  nav: TeamNav;
  store: TeamActivityStore;
  onReadMessage: (number: number) => void;
}

/** One turn: its tool calls, its messages, and the way to the next turn. */
export function TurnInspector({ run, model, span, nav, store, onReadMessage }: TurnInspectorProps) {
  const locale = useLocale();
  const { people, traces } = model;
  const at = useShownTime(store, model);
  const person = personById(people, span.member);
  const name = person?.name ?? span.member;
  const trace = laneTraceOf(traces, person);
  const moment = useCallMoment(store, model, [trace]);
  const turn = traceTurn(span, trace, moment, turnTexts(locale));
  const index = moment.spans.findIndex(item => item.id === span.id);
  // Calls of this turn that are older than the loaded ones.
  const cut = trace?.hasOlder && !trace.loadingOlder && (turn.partial || !trace.calls.has(span.id));
  const step = (by: number) => {
    const next = moment.spans[index + by];
    if (next) store.trigger.turnPicked({ turn: next.id });
  };
  const close = () => store.trigger.turnPicked({ turn: null });
  return (
    <div className="sticky bottom-0 z-20 px-3 pb-3 @min-[56rem]/team-panel:static @min-[56rem]/team-panel:p-0">
      <section
        aria-label={m.swarm_activity_turn_of({ member: name }, { locale })}
        className="flex max-h-[26rem] flex-col gap-3 overflow-y-auto rounded-lg bg-card p-3.5 shadow-overlay @min-[56rem]/team-panel:max-h-none @min-[56rem]/team-panel:gap-5 @min-[56rem]/team-panel:overflow-visible @min-[56rem]/team-panel:bg-transparent @min-[56rem]/team-panel:p-0 @min-[56rem]/team-panel:shadow-none"
        data-testid="team-turn"
        onKeyDown={event => {
          if (event.key === "Escape") close();
          if (event.key === "ArrowLeft" && event.altKey) step(-1);
          if (event.key === "ArrowRight" && event.altKey) step(1);
        }}
      >
        <header className="flex items-start gap-3 @min-[56rem]/team-panel:flex-wrap">
          <MemberMark name={span.member} provider={person?.provider} size={32} />
          <div className="flex min-w-0 flex-1 flex-col gap-0.5">
            <h3 className="m-0 text-body font-medium break-words text-fg-strong">{turn.label}</h3>
            <p className="m-0 text-meta text-muted-foreground tabular-nums">
              <span className="font-medium text-fg-2">{name}</span>
              <TurnFacts at={at} span={span} />
            </p>
          </div>
          <TurnSteps index={index} onClose={close} onStep={step} total={moment.spans.length} />
        </header>
        {span.kind === "work" ? (
          <TurnCalls at={at} person={person} turn={turn} />
        ) : (
          <p className="m-0 text-small-body text-muted-foreground">
            {stillText(span, run, person, locale)}
          </p>
        )}
        {cut && span.kind === "work" ? (
          <Button
            className="self-start"
            onClick={() => store.trigger.earlierCallsRequested({ lanes: [span.member] })}
            size="sm"
            type="button"
            variant="secondary"
          >
            {m.swarm_activity_load_earlier_calls({}, { locale })}
          </Button>
        ) : null}
        <TurnMessages model={model} onReadMessage={onReadMessage} span={span} />
        <footer className="flex items-center gap-3">
          <TurnTotals span={span} turn={turn} />
          {person?.canOpen ? (
            <Button
              onClick={() => nav.openMember(person.id)}
              size="sm"
              type="button"
              variant="secondary"
            >
              {m.swarm_activity_open_member({ member: name }, { locale })}
            </Button>
          ) : null}
        </footer>
      </section>
    </div>
  );
}
