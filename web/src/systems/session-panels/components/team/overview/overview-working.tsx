import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_overview";
import { cn } from "@compozy/ui";
import { Target } from "@compozy/ui/icons";
import { useState } from "react";

import { memberLimitHint } from "../../../lib/team-run/hints";
import type { NeedEntry } from "../../../lib/team-run/needs";
import type { PendingNeeds } from "../../../lib/team-run/state-sentence";
import type { TeamTabProps, WorkState } from "../../../lib/team-run/types";
import { waitCycle } from "../../../lib/team-run/waits";
import { countWorkStates } from "../../../lib/team-run/work-state";
import { Fold } from "../parts/fold";
import { DeliveryNote } from "./delivery-note";
import { NeedsYou } from "./needs-you";
import { NowList } from "./now-list";
import { ProgressHero } from "./progress-hero";
import { RunDetails } from "./run-details";
import { ViewTiles } from "./view-tiles";
import { WaitsChart } from "./waits-chart";

export interface OverviewWorkingProps extends Omit<TeamTabProps, "focus"> {
  entries: readonly NeedEntry[];
  /** The count can be known before the entries load. */
  needs: PendingNeeds;
  /** Sessions that this panel cannot read. */
  unavailable?: number;
  /** The item that another surface asked to show. */
  openNeed?: string;
}

/**
 * Overview while the swarm runs: is it well, must I act, who works now. On a wide panel the short
 * looks move to a side column, so the progress and the live rows keep a comfortable length.
 */
export function OverviewWorking({
  run,
  nav,
  now,
  entries,
  needs,
  unavailable,
  openNeed,
}: OverviewWorkingProps) {
  const locale = useLocale();
  const [selected, setSelected] = useState<WorkState | null>(null);
  const counts = countWorkStates(run.members);
  const started = run.tasks.total > 0;
  // The last member can leave the selected state while the list is open.
  const filter = selected !== null && counts[selected] > 0 ? selected : null;
  const waits = run.overview?.waits ?? [];
  const blocked = waitCycle(waits).length > 1;
  return (
    <div
      className={cn(
        "flex flex-col gap-6 px-4 py-4 @min-[26rem]/team-panel:px-5 @min-[26rem]/team-panel:py-5",
        started &&
          "@min-[56rem]/team-panel:grid @min-[56rem]/team-panel:grid-cols-[minmax(0,1fr)_19rem] @min-[56rem]/team-panel:items-start @min-[56rem]/team-panel:gap-8 @min-[56rem]/team-panel:px-8 @min-[56rem]/team-panel:py-7 @min-[84rem]/team-panel:grid-cols-[minmax(0,1fr)_34rem]"
      )}
      data-testid="team-overview"
    >
      <div className="flex min-w-0 flex-col gap-6">
        <ProgressHero
          filter={filter}
          nav={nav}
          needs={needs}
          now={now}
          onFilter={setSelected}
          run={run}
        />
        <NeedsYou entries={entries} first={openNeed} key={openNeed} unavailable={unavailable} />
        <DeliveryNote delivery={run.delivery} nav={nav} />
        {blocked ? <WaitsChart nav={nav} now={now} run={run} waits={waits} /> : null}
        <NowList
          nav={nav}
          now={now}
          run={run}
          state={filter ?? (counts.working > 0 ? "working" : "idle")}
        />
      </div>
      <div className="flex min-w-0 flex-col gap-3">
        {started ? <ViewTiles hideWaits={blocked} nav={nav} run={run} /> : null}
        <Fold
          defaultOpen={!started}
          hint={started ? memberLimitHint(run, locale) : undefined}
          icon={Target}
          title={
            started
              ? m.swarm_overview_goal_and_limits({}, { locale })
              : m.swarm_overview_goal({}, { locale })
          }
        >
          <RunDetails run={run} />
        </Fold>
      </div>
    </div>
  );
}
