import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_overview";
import { WaitsMap } from "@compozy/ui";

import { formatTeamDuration } from "../../../lib/team-run/format";
import { memberOf } from "../../../lib/team-run/identity";
import type { TeamNav, TeamRun, TeamWait } from "../../../lib/team-run/types";
import { MemberMark } from "../parts/member-mark";

export interface WaitsChartProps {
  run: TeamRun;
  waits: readonly TeamWait[];
  nav: TeamNav;
  now: number;
}

/** Who waits for whom. A selected member opens its view. */
export function WaitsChart({ run, waits, nav, now }: WaitsChartProps) {
  const locale = useLocale();
  const names = [...new Set(waits.flatMap(wait => [wait.from, wait.to]))];
  return (
    <WaitsMap
      links={waits.map(wait => ({ from: wait.from, to: wait.to }))}
      nodes={names.map(name => {
        const since = waits.find(wait => wait.from === name)?.since;
        const member = memberOf(run, name);
        return {
          id: name,
          title: name,
          mark: <MemberMark name={name} provider={member?.provider} size={20} />,
          lead:
            since === undefined
              ? undefined
              : formatTeamDuration((run.endedAt ?? now) - since, locale),
          text:
            member?.headline ||
            member?.task ||
            (member ? "" : m.swarm_overview_lead({}, { locale })),
        };
      })}
      onSelect={name => {
        if (memberOf(run, name)?.part) nav.openMember(name);
      }}
    />
  );
}
