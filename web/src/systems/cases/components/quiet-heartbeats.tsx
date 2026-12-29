/** Heartbeats that called no model, by agent and reason. A failed source is never quiet. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { humanizeAgentSlug } from "@compozy/client-core/identity";

import { Button } from "@compozy/ui";

import type { QuietScope } from "../adapters/quiet-api";
import { day, number, plural } from "../lib/format";
import { standingText } from "../lib/quiet-text";
import type { QuietAgent, QuietGroup, QuietRead } from "../types";
import { FailedSources } from "./failed-sources";
import { QuietGroupRow } from "./quiet-group-row";
import { QuietEmpty } from "./quiet-placeholders";
import { AgentFace } from "./step-face";

interface Window {
  since: string;
  scope: QuietScope;
  now: number;
}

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

/** A failed source first, then the largest group. */
const rank = (a: QuietGroup, b: QuietGroup) =>
  Number(b.reason === "source_failed") - Number(a.reason === "source_failed") || b.count - a.count;

function AgentBlock({
  agent,
  groups,
  empty,
  ...window
}: Window & { agent: QuietAgent; groups: readonly QuietGroup[]; empty: string }) {
  const locale = useLocale();
  const id = agent.agent_instance_id;
  const heading = `quiet-${id}`;
  const label = humanizeAgentSlug(agent.agent_name);
  const notes = [standingText(agent, label, locale), groups.length === 0 ? empty : null].filter(
    note => note !== null
  );
  return (
    <section aria-labelledby={heading} className="flex flex-col">
      <h2
        className="m-0 flex items-center gap-2.5 px-3 pb-3 text-item-title font-medium text-fg-strong"
        id={heading}
      >
        <AgentFace
          label={label}
          name={agent.agent_name}
          scope={{ workspace: agent.workspace_id, profile: agent.profile_name }}
          size={20}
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
              <QuietGroupRow agent={agent} group={group} {...window} />
            </li>
          ))}
        </ul>
      ) : null}
    </section>
  );
}

export function QuietHeartbeats({
  read,
  instance,
  filtered,
  onClear,
  ...window
}: Window & {
  read: QuietRead;
  /** The agent that the address narrows the screen to. */
  instance: string | undefined;
  filtered: boolean;
  onClear: () => void;
}) {
  const locale = useLocale();
  const agents = instance
    ? read.agents.filter(agent => agent.agent_instance_id === instance)
    : read.agents;
  // A pause or a turned-off Heartbeat is worth saying also when nothing was ever recorded.
  const standing = agents.some(agent => agent.state === "paused" || !agent.checks_enabled);
  if (!read.history_from && !standing) return <QuietEmpty />;
  // "No heartbeats" is only true when no model ran either and no filter hides a group.
  const empty =
    read.called_model_total === 0 && !filtered
      ? m.cases_quiet_none({}, { locale })
      : m.cases_quiet_none_quiet({}, { locale });
  const expired =
    read.history_from && Date.parse(window.since) < Date.parse(read.history_from)
      ? read.history_from
      : null;
  return (
    <>
      <div className="flex flex-col gap-1 px-3 text-small-body text-muted-foreground tabular-nums">
        {read.recorded_total > 0 ? (
          <p className="m-0" role="status">
            {summaryOf(read, locale)}
          </p>
        ) : null}
        {expired ? (
          <p className="m-0">{m.cases_quiet_history({ date: day(expired, locale) }, { locale })}</p>
        ) : null}
        {filtered ? (
          <Button className="self-start" onClick={onClear} size="sm" type="button" variant="quiet">
            {m.cases_clear_filters({}, { locale })}
          </Button>
        ) : null}
      </div>
      <FailedSources failures={read.source_failures} {...window} />
      {agents.map(agent => (
        <AgentBlock
          agent={agent}
          empty={empty}
          groups={read.groups
            .filter(group => group.agent_instance_id === agent.agent_instance_id)
            .sort(rank)}
          key={agent.agent_instance_id}
          {...window}
        />
      ))}
    </>
  );
}
