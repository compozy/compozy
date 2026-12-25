/** The answer first: where the case came from, how it stands, and what went wrong on the way. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { Lock, Radar } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Button, cn } from "@compozy/ui";

import type { CaseViewModel } from "../hooks/use-case-view";
import { clock, day, plural, type CountMessage } from "../lib/format";
import { caseDuration, caseStateText, outcomeLabel, statedBy } from "../lib/labels";
import { caseStateOf, type AttemptStatus, type Case } from "../types";
import { BatchLink, CaseNotes, LastAgent, OtherResults } from "./case-header-facts";
import { ExternalLink } from "./external-link";
import { NeedsYou } from "./needs-you";
import { CaseStateLabel, OutcomeMark } from "./outcome-mark";
import { StateResult } from "./state-result";
import { UntrustedText } from "./untrusted-text";

interface CountLine {
  id: string;
  count: number;
  mark?: AttemptStatus;
  one: CountMessage;
  other: CountMessage;
}

function countLines({ counts }: Case): CountLine[] {
  const lines: CountLine[] = [
    {
      id: "failures",
      count: counts.failures,
      mark: "failed",
      one: m.cases_way_failures_one,
      other: m.cases_way_failures_other,
    },
    {
      id: "stalls",
      count: counts.stalls,
      mark: "stalled",
      one: m.cases_way_stalls_one,
      other: m.cases_way_stalls_other,
    },
    {
      id: "retries",
      count: counts.retries,
      one: m.cases_way_retries_one,
      other: m.cases_way_retries_other,
    },
    {
      id: "again",
      count: counts.again,
      one: m.cases_way_again_one,
      other: m.cases_way_again_other,
    },
    {
      id: "gaps",
      count: counts.gaps,
      mark: "unknown",
      one: m.cases_way_gaps_one,
      other: m.cases_way_gaps_other,
    },
  ];
  return lines.filter(line => line.count > 0);
}

/** What the clean path would otherwise hide. It opens every group, and it is absent at zero. */
function OnTheWay({ data, onShow }: { data: Case; onShow: () => void }) {
  const locale = useLocale();
  const lines = countLines(data);
  if (lines.length === 0) return null;
  return (
    <Button
      className="h-auto min-h-6.5 max-w-full flex-wrap justify-start gap-x-3 gap-y-1 px-3 py-1 text-left whitespace-normal"
      onClick={onShow}
      size="sm"
      type="button"
      variant="secondary"
    >
      <span className="text-muted-foreground">{m.cases_on_the_way({}, { locale })}</span>
      {lines.map(line => (
        <span className="inline-flex items-center gap-1.5" key={line.id}>
          {line.mark ? <OutcomeMark className="size-3" status={line.mark} /> : null}
          {plural(line.count, line.one, line.other, locale)}
        </span>
      ))}
    </Button>
  );
}

function Fact({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <span className={cn("inline-flex min-w-0 items-center gap-1.5 wrap-anywhere", className)}>
      {children}
    </span>
  );
}

function CaseSource({ data }: { data: Case }) {
  const locale = useLocale();
  const { origin } = data;
  const [signal] = origin.signals;
  if (!origin.accessible) {
    return (
      <Fact>
        <Lock aria-hidden="true" className="size-3.5 shrink-0" />
        {m.cases_origin_denied({}, { locale })}
      </Fact>
    );
  }
  return (
    <>
      <Fact>
        <Radar aria-hidden="true" className="size-3.5 shrink-0" />
        <UntrustedText>{origin.label}</UntrustedText>
      </Fact>
      {origin.signals.length === 1 && signal ? (
        signal.url ? (
          <ExternalLink
            className="max-w-full"
            label={m.cases_open_signal({ key: signal.key }, { locale })}
            url={signal.url}
          >
            <UntrustedText className="min-w-0">{signal.key}</UntrustedText>
          </ExternalLink>
        ) : (
          <Fact>
            <UntrustedText>{signal.key}</UntrustedText>
          </Fact>
        )
      ) : (
        <Fact>
          {plural(origin.signals.length, m.cases_signals_one, m.cases_signals_other, locale)}
        </Fact>
      )}
      <BatchLink data={data} />
    </>
  );
}

/** A result of a later day says which one. */
function statedTime({ opened_at }: Case, at: string, locale: Locale): string {
  const time = clock(at, locale);
  const date = day(at, locale);
  return date === day(opened_at, locale) ? time : `${date}, ${time}`;
}

function Outcome({ data }: { data: Case }) {
  const locale = useLocale();
  const { outcome } = data;
  if (!outcome) return null;
  const label = outcomeLabel(outcome, locale);
  const by = statedBy(data, outcome, locale);
  return (
    <>
      {outcome.kind === data.state ? null : outcome.url ? (
        <ExternalLink url={outcome.url}>{label}</ExternalLink>
      ) : (
        <Fact>{label}</Fact>
      )}
      {outcome.stated_by === "forge" ? null : (
        <Fact className="text-muted-foreground">
          {outcome.at
            ? m.cases_stated_at(
                { author: by, time: statedTime(data, outcome.at, locale) },
                { locale }
              )
            : by}
        </Fact>
      )}
      <OtherResults data={data} />
    </>
  );
}

/** "Unknown" says that records are missing, so it leads to them. */
function UnknownLink({ data, onShow }: { data: Case; onShow: () => void }) {
  const locale = useLocale();
  if (caseStateOf(data.state) !== "unknown" || data.gaps.length === 0) return null;
  return (
    <Button className="h-auto p-0" onClick={onShow} size="sm" type="button" variant="link">
      {m.cases_show_missing({}, { locale })}
    </Button>
  );
}

export function CaseHeader({
  model,
  now,
  controls,
  onShowGaps,
}: {
  model: CaseViewModel;
  now: number;
  /** The place of the view switch and the view options, at the right of the title. */
  controls?: ReactNode;
  onShowGaps: () => void;
}) {
  const locale = useLocale();
  const { data } = model;
  const length = caseDuration(data, now, locale);
  return (
    <header className="flex flex-col gap-3.5">
      <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 text-small-body text-muted-foreground">
        <CaseSource data={data} />
      </div>
      <div className="flex flex-wrap items-start justify-between gap-x-6 gap-y-3">
        {/* The window bar already holds the h1 of the page. */}
        <h2 className="m-0 min-w-0 flex-[1_1_min(24rem,100%)] text-detail-h1 font-semibold text-fg-strong">
          {data.origin.accessible ? (
            <UntrustedText>{data.title}</UntrustedText>
          ) : (
            m.cases_origin_denied({}, { locale })
          )}
        </h2>
        {controls ? <div className="flex max-w-full items-center gap-1.5">{controls}</div> : null}
      </div>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-small-body text-fg-2">
        <CaseStateLabel className="font-medium text-fg-strong" data={data} />
        <UnknownLink data={data} onShow={onShowGaps} />
        <LastAgent data={data} />
        <Outcome data={data} />
        <StateResult data={data} key={data.id} />
        <Fact>
          {data.closed_at
            ? m.cases_total_time({ duration: length }, { locale })
            : m.cases_open_for({ duration: length }, { locale })}
        </Fact>
        <Fact>
          {plural(data.counts.sessions, m.cases_sessions_one, m.cases_sessions_other, locale)}
        </Fact>
        <OnTheWay data={data} onShow={model.openAllGroups} />
      </div>
      {/* A live change of the state or the result is read out; focus never moves. */}
      <span className="sr-only" role="status">
        {[
          ...new Set([
            caseStateText(data, locale),
            ...(data.outcome ? [outcomeLabel(data.outcome, locale)] : []),
          ]),
        ].join(". ")}
      </span>
      <CaseNotes data={data} />
      <NeedsYou data={data} onShow={model.reveal} />
    </header>
  );
}
