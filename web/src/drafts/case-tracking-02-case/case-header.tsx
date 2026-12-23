/** The answer first: where the case came from, how it stands, and what went wrong on the way. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { ArrowUpRight, ChartBar, List, Lock, Network, Radar, Route } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Button, buttonVariants, cn, PillGroup } from "@compozy/ui";

import { clock, day, duration, plural, type CountMessage } from "../case-tracking-shared/format";
import { outcomeLabel, statedBy } from "../case-tracking-shared/labels";
import { CaseStateLabel, OutcomeMark } from "../case-tracking-shared/marks";
import type { AttemptStatus, Case } from "../case-tracking-shared/model";
import { BatchLink, CaseNotes, LastAgent, OtherResults } from "./case-header-facts";
import { CaseOptions } from "./case-options";
import { NeedsYou } from "./needs-you";
import type { CaseView } from "./scenarios";
import { StateResult } from "./state-result";
import type { CaseViewModel } from "./use-case-view";

interface CountLine {
  id: string;
  count: number;
  mark?: AttemptStatus;
  one: CountMessage;
  other: CountMessage;
}

function countLines(data: Case): CountLine[] {
  const { failures, stalls, retries, again, gaps } = data.counts;
  const lines: CountLine[] = [
    {
      id: "failures",
      count: failures,
      mark: "failed",
      one: m.cases_way_failures_one,
      other: m.cases_way_failures_other,
    },
    {
      id: "stalls",
      count: stalls,
      mark: "stalled",
      one: m.cases_way_stalls_one,
      other: m.cases_way_stalls_other,
    },
    {
      id: "retries",
      count: retries,
      one: m.cases_way_retries_one,
      other: m.cases_way_retries_other,
    },
    {
      id: "again",
      count: again,
      one: m.cases_way_again_one,
      other: m.cases_way_again_other,
    },
    {
      id: "gaps",
      count: gaps,
      mark: "unknown",
      one: m.cases_way_gaps_one,
      other: m.cases_way_gaps_other,
    },
  ];
  return lines.filter(line => line.count > 0);
}

/** What the clean path would otherwise hide. It is always on screen and opens every group. */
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
        {origin.label}
      </Fact>
      {origin.signals.length === 1 && signal?.url ? (
        <a
          aria-label={m.cases_open_signal({ key: signal.key }, { locale })}
          className={cn(
            buttonVariants({ size: "xs", variant: "quiet" }),
            "-ml-1 h-auto max-w-full shrink py-0.5 whitespace-normal wrap-anywhere"
          )}
          href={signal.url}
          rel="noreferrer"
          target="_blank"
        >
          {signal.key}
          <ArrowUpRight aria-hidden="true" />
        </a>
      ) : (
        <Fact>
          {plural(origin.signals.length, m.cases_signals_one, m.cases_signals_other, locale)}
        </Fact>
      )}
      <BatchLink data={data} />
    </>
  );
}

const VIEWS = [
  { value: "path", icon: Route, label: m.cases_view_path },
  { value: "lanes", icon: ChartBar, label: m.cases_view_lanes },
  { value: "graph", icon: Network, label: m.cases_view_graph },
  { value: "events", icon: List, label: m.cases_view_events },
] as const;

/** The form of the Lanes, Graph and Table switch of the Swarm panel. */
function ViewSwitch({ view, onChange }: { view: CaseView; onChange: (view: CaseView) => void }) {
  const locale = useLocale();
  return (
    <PillGroup
      aria-label={m.cases_view({}, { locale })}
      className="max-w-full flex-wrap"
      items={VIEWS.map(({ value, icon: Icon, label }) => ({
        value,
        label: (
          <>
            <Icon aria-hidden="true" className="hidden @min-[25rem]/case:block" />
            {label({}, { locale })}
          </>
        ),
      }))}
      onChange={onChange}
      size="sm"
      value={view}
    />
  );
}

/** A result of a later day says which one. */
function statedTime({ opened_at }: Case, at: string, locale: ReturnType<typeof useLocale>): string {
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
        <a
          className="inline-flex min-w-0 items-center gap-1 rounded-xs wrap-anywhere text-fg outline-none hover:underline focus-visible:shadow-focus-ring"
          href={outcome.url}
          rel="noreferrer"
          target="_blank"
        >
          {label}
          <ArrowUpRight aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
        </a>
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

export function CaseHeader({ model }: { model: CaseViewModel }) {
  const locale = useLocale();
  const { data } = model;
  const length = duration(Date.parse(data.updated_at) - Date.parse(data.opened_at), locale);
  return (
    <header className="flex flex-col gap-3.5">
      <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 text-small-body text-muted-foreground">
        <CaseSource data={data} />
      </div>
      <div className="flex flex-wrap items-start justify-between gap-x-6 gap-y-3">
        <h1 className="m-0 min-w-0 flex-[1_1_min(24rem,100%)] wrap-anywhere text-detail-h1 font-semibold text-fg-strong">
          {data.origin.accessible ? data.title : m.cases_origin_denied({}, { locale })}
        </h1>
        <div className="flex max-w-full items-center gap-1.5">
          <ViewSwitch onChange={model.setView} view={model.view} />
          <CaseOptions model={model} />
        </div>
      </div>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-small-body text-fg-2">
        <CaseStateLabel
          className="font-medium text-fg-strong"
          state={data.state}
          withResult={data.outcome !== undefined}
        />
        <LastAgent data={data} />
        <Outcome data={data} />
        <StateResult model={model} />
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
      <CaseNotes data={data} />
      <NeedsYou data={data} onShow={model.reveal} />
    </header>
  );
}
