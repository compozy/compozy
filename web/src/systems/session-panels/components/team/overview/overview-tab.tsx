import { useLocale } from "@compozy/i18n/react";

import { useTeamAsks } from "../../../hooks/use-team-asks";
import { pendingNeeds } from "../../../lib/team-run/needs";
import type { TeamTabProps } from "../../../lib/team-run/types";
import { needEntries } from "./need-entries";
import { OverviewResult } from "./overview-result";
import { OverviewWorking } from "./overview-working";

const NO_SESSIONS: readonly string[] = [];

/** Overview while the swarm runs, with the requests of its sessions. */
function LiveOverview({ run, nav, now, focus }: TeamTabProps) {
  const locale = useLocale();
  const asks = useTeamAsks(run.overview?.askSessions ?? NO_SESSIONS);
  const entries = needEntries(run, nav, run.attention, asks, locale);
  const badge = run.tabs.find(tab => tab.id === "overview")?.badge ?? 0;
  // The program also counts the requests that did not load, or that this panel cannot read.
  const incomplete = asks.loading || asks.unavailable > 0;
  const needs = incomplete && badge > entries.length ? { count: badge } : pendingNeeds(entries);
  return (
    <OverviewWorking
      entries={entries}
      nav={nav}
      needs={needs}
      now={now}
      openNeed={focus?.tab === "overview" ? focus.need : undefined}
      run={run}
      unavailable={asks.unavailable}
    />
  );
}

/** Overview: the work while the swarm runs, and the result after the end. */
export function OverviewTab({ run, nav, now, focus }: TeamTabProps) {
  if (run.result) return <OverviewResult nav={nav} result={run.result} run={run} />;
  return <LiveOverview focus={focus} nav={nav} now={now} run={run} />;
}
