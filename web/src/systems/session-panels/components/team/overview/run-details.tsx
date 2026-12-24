import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_overview";

import { usageHint } from "../../../lib/team-run/hints";
import { taskMembers } from "../../../lib/team-run/identity";
import type { TeamRun } from "../../../lib/team-run/types";
import { isOver } from "../../../lib/team-run/work-state";

/** The goal and the few technical facts, below everything that needs a reader. */
export function RunDetails({ run }: { run: TeamRun }) {
  const locale = useLocale();
  const members = taskMembers(run);
  const live = members.filter(member => !isOver(member)).length;
  const facts = [
    {
      label: m.swarm_overview_members_now({}, { locale }),
      value:
        run.state === "finished" || members.length === 0 || run.memberLimit === undefined
          ? undefined
          : m.swarm_overview_members_allowed(
              { count: live.toLocaleString(locale), limit: run.memberLimit.toLocaleString(locale) },
              { locale }
            ),
    },
    { label: m.swarm_overview_tile_tokens({}, { locale }), value: usageHint(run, locale) },
  ].filter(fact => fact.value !== undefined);
  return (
    <div className="flex flex-col gap-4 p-4">
      {run.objective ? (
        <p className="m-0 text-small-body wrap-anywhere whitespace-pre-wrap text-fg">
          {run.objective}
        </p>
      ) : null}
      {facts.length > 0 ? (
        <dl className="m-0 grid grid-cols-[auto_minmax(0,1fr)] gap-x-5 gap-y-2 text-meta">
          {facts.map(fact => (
            <div className="contents" key={fact.label}>
              <dt className="text-subtle">{fact.label}</dt>
              <dd className="m-0 text-fg tabular-nums">{fact.value}</dd>
            </div>
          ))}
        </dl>
      ) : null}
    </div>
  );
}
