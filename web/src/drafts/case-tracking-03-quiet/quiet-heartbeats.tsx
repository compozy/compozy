/** Heartbeats that called no model, by agent and reason (S6). A failed source is never quiet. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { TriangleAlert } from "@compozy/ui/icons";
import { useState } from "react";

import { Alert, AlertDescription, AlertTitle, PillGroup } from "@compozy/ui";

import { AgentAvatar } from "../always-on-agents-shared/agent-avatar";
import { ActivitySwitch } from "../case-tracking-shared/activity-switch";
import { agentName } from "../case-tracking-shared/fixtures/agents";
import { readQuiet, type QuietPeriod } from "../case-tracking-shared/fixtures/quiet";
import { day, number, plural } from "../case-tracking-shared/format";
import type { QuietAgentState, QuietCheckGroup, QuietRead } from "../case-tracking-shared/model";
import { QuietGroupRow } from "./quiet-group";
import { QuietEmpty, QuietError, QuietLoading } from "./quiet-placeholders";
import { failedSources, standingText } from "./quiet-text";
import type { QuietScenario } from "./scenarios";

function summaryOf(read: QuietRead, locale: Locale): string {
  const { recorded_total: total, called_model_total: called } = read;
  if (called === 0) {
    return plural(total, m.cases_quiet_summary_one, m.cases_quiet_summary_other, locale);
  }
  return m.cases_quiet_summary_some(
    { count: number(total - called, locale), total: number(total, locale) },
    { locale }
  );
}

function failedCount(read: QuietRead): number {
  const names = read.groups.flatMap(group =>
    failedSources(group).map(source => `${group.agent_instance_id}:${source.source_id}`)
  );
  return new Set(names).size;
}

function FailedAlert({ count }: { count: number }) {
  const locale = useLocale();
  if (count === 0) return null;
  return (
    <Alert variant="warning">
      <TriangleAlert aria-hidden="true" />
      <AlertTitle>
        {plural(count, m.cases_quiet_failed_alert_one, m.cases_quiet_failed_alert_other, locale)}
      </AlertTitle>
      <AlertDescription>{m.cases_quiet_failed_help({}, { locale })}</AlertDescription>
    </Alert>
  );
}

function AgentBlock({
  agent,
  groups,
  period,
  scenario,
}: {
  agent: QuietAgentState;
  groups: readonly QuietCheckGroup[];
  period: QuietPeriod;
  scenario: QuietScenario;
}) {
  const locale = useLocale();
  const { open } = scenario;
  const heading = `quiet-${agent.agent_instance_id}`;
  const label = agentName(agent.agent_name);
  const notes = [
    standingText(agent, locale),
    groups.length === 0 ? m.cases_quiet_none({}, { locale }) : null,
  ].filter(note => note !== null);
  return (
    <section aria-labelledby={heading} className="flex flex-col">
      <h2
        className="m-0 flex items-center gap-2.5 px-3 pb-3 text-item-title font-medium text-fg-strong"
        id={heading}
      >
        <AgentAvatar
          appearance={{ avatar: "generated", seed: agent.agent_name }}
          label={label}
          quietIdle
          size={20}
          state="unknown"
        />
        {label}
      </h2>
      {notes.length > 0 ? (
        <p className="m-0 border-t border-line-soft px-3 py-3 text-small-body text-muted-foreground">
          {notes.join(" ")}
        </p>
      ) : null}
      {groups.length > 0 ? (
        <ul className="m-0 list-none p-0">
          {groups.map(group => (
            <li key={group.id}>
              <QuietGroupRow
                agent={agent}
                checkIns={scenario.checkIns}
                defaultOpen={open !== undefined && group.id.startsWith(open)}
                facts={scenario.facts}
                group={group}
                period={period}
              />
            </li>
          ))}
        </ul>
      ) : null}
    </section>
  );
}

function PeriodSwitch({
  period,
  onChange,
}: {
  period: QuietPeriod;
  onChange: (period: QuietPeriod) => void;
}) {
  const locale = useLocale();
  return (
    <PillGroup
      aria-label={m.cases_quiet_period({}, { locale })}
      className="max-w-full flex-wrap"
      items={[
        { value: "today", label: m.cases_quiet_today({}, { locale }) },
        { value: "24h", label: m.cases_quiet_24h({}, { locale }) },
        { value: "7d", label: m.cases_quiet_7d({}, { locale }) },
      ]}
      onChange={onChange}
      size="sm"
      value={period}
    />
  );
}

function Read({
  read,
  period,
  scenario,
}: {
  read: QuietRead;
  period: QuietPeriod;
  scenario: QuietScenario;
}) {
  const locale = useLocale();
  return (
    <>
      <div className="flex flex-col gap-1 px-3 text-small-body text-muted-foreground tabular-nums">
        <p className="m-0" role="status">
          {summaryOf(read, locale)}
        </p>
        {read.history_from ? (
          <p className="m-0">
            {m.cases_quiet_history({ date: day(read.history_from, locale) }, { locale })}
          </p>
        ) : null}
      </div>
      <FailedAlert count={failedCount(read)} />
      {read.agents.map(agent => (
        <AgentBlock
          agent={agent}
          groups={read.groups.filter(group => group.agent_instance_id === agent.agent_instance_id)}
          key={agent.agent_instance_id}
          period={period}
          scenario={scenario}
        />
      ))}
    </>
  );
}

export function QuietHeartbeats({ scenario }: { scenario: QuietScenario }) {
  const [chosen, setPeriod] = useState<QuietPeriod | null>(null);
  const [retried, setRetried] = useState(false);
  const period = chosen ?? scenario.period;
  const failed = scenario.read === "error" && !retried;
  const waiting = scenario.read === "loading";
  const empty = scenario.read === "empty";
  return (
    <div className="@container/case min-h-0 flex-1 overflow-y-auto">
      <div className="mx-auto flex w-full max-w-300 flex-col gap-8 px-3 pt-4 pb-12 @md/case:px-6">
        <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3">
          <ActivitySwitch view="quiet" />
          {empty ? null : <PeriodSwitch onChange={setPeriod} period={period} />}
        </div>
        {waiting ? <QuietLoading /> : null}
        {empty ? <QuietEmpty /> : null}
        {failed ? <QuietError onRetry={() => setRetried(true)} /> : null}
        {waiting || empty || failed ? null : (
          <Read
            key={period}
            period={period}
            read={readQuiet(period, scenario.facts)}
            scenario={scenario}
          />
        )}
      </div>
    </div>
  );
}
